// Package api serves the REST and SSE endpoints and the embedded frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/clock"
	"github.com/nekogravitycat/logview/internal/config"
	"github.com/nekogravitycat/logview/internal/docker"
	"github.com/nekogravitycat/logview/internal/hosts"
	"github.com/nekogravitycat/logview/internal/parse"
	"github.com/nekogravitycat/logview/internal/store"
)

type Server struct {
	Cfg    config.Config
	Docker *docker.Client
	Clock  *clock.Clock
	// Hosts returns the current host list; called per request so edits to
	// ~/.ssh/config are picked up.
	Hosts func() []hosts.Host
	// Static is the built frontend; nil serves a placeholder.
	Static fs.FS
	// AllowedOrigins are extra Origin values accepted, e.g. the Vite dev server.
	AllowedOrigins []string
	// Port is the listening port, used for Host/Origin validation.
	Port int
	Log  *slog.Logger
	// Workspaces stores named workspaces.
	Workspaces *store.Store

	parser    *parse.Parser
	parseOpts parse.Options
	multiline *parse.Multiline

	mu      sync.Mutex
	ctCache map[string]containerCache
	ctTTL   time.Duration
}

type containerCache struct {
	list []docker.Container
	at   time.Time
}

func (s *Server) init() {
	s.ctCache = map[string]containerCache{}
	s.ctTTL = 30 * time.Second
	s.parseOpts = parse.Options{
		LevelKeys:     s.Cfg.Parse.LevelKeys,
		MessageKeys:   s.Cfg.Parse.MessageKeys,
		TimeKeys:      s.Cfg.Parse.TimeKeys,
		StripPrefixes: s.Cfg.Parse.StripPrefixes,
		Priority:      s.Cfg.Correlation.Keys,
		MaxBytes:      s.Cfg.Limits.MaxLineBytes,
	}
	s.parser = parse.New(s.parseOpts)
	if s.Cfg.Parse.Multiline {
		// The pattern was validated when the config was loaded.
		s.multiline, _ = parse.NewMultiline(s.Cfg.Parse.MultilineContinuation, s.Cfg.Parse.MultilineWindow.Duration)
	}
	if s.Workspaces == nil {
		s.Workspaces = &store.Store{}
	}
	if s.Log == nil {
		s.Log = slog.Default()
	}
}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.init()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/hosts", s.handleHosts)
	mux.HandleFunc("GET /api/hosts/{host}/containers", s.handleContainers)
	mux.HandleFunc("GET /api/hosts/{host}/clock", s.handleClock)
	mux.HandleFunc("PUT /api/hosts/{host}/clock", s.handleClockSet)
	mux.HandleFunc("DELETE /api/hosts/{host}/clock", s.handleClockClear)
	mux.HandleFunc("POST /api/query", s.handleQuery)
	mux.HandleFunc("GET /api/follow", s.handleFollow)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/workspaces", s.handleWorkspaceList)
	mux.HandleFunc("GET /api/workspaces/{name}", s.handleWorkspaceGet)
	mux.HandleFunc("PUT /api/workspaces/{name}", s.handleWorkspacePut)
	mux.HandleFunc("DELETE /api/workspaces/{name}", s.handleWorkspaceDelete)
	mux.HandleFunc("POST /api/workspaces/{name}/rename", s.handleWorkspaceRename)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, apperr.New(http.StatusNotFound, "not_found", "Unknown API endpoint."))
	})
	mux.Handle("/", s.static())
	return s.guard(mux)
}

// guard rejects requests that could come from another site: DNS rebinding
// (bad Host), cross-origin requests (bad Origin) and cross-site navigations
// or subresource loads (Sec-Fetch-Site).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if !s.hostAllowed(r.Host) {
			writeErr(w, apperr.New(http.StatusForbidden, "forbidden_host", "Requests must be addressed to localhost."))
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !s.originAllowed(o) {
			writeErr(w, apperr.New(http.StatusForbidden, "forbidden_origin", "Cross-origin requests are not allowed."))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.Header.Get("Sec-Fetch-Site") {
			case "", "same-origin", "none":
			case "same-site":
				// The Vite dev server on another port is same-site.
				if len(s.AllowedOrigins) == 0 {
					writeErr(w, apperr.New(http.StatusForbidden, "forbidden_origin", "Cross-site requests are not allowed."))
					return
				}
			default:
				writeErr(w, apperr.New(http.StatusForbidden, "forbidden_origin", "Cross-site requests are not allowed."))
				return
			}
			ct := r.Header.Get("Content-Type")
			if r.Method != http.MethodGet && !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/toml") && r.ContentLength != 0 {
				writeErr(w, apperr.New(http.StatusUnsupportedMediaType, "bad_content_type", "Expected application/json."))
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		// Never log query strings or bodies: they carry filter text.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.Log.Debug("request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) hostAllowed(h string) bool {
	host, port, err := net.SplitHostPort(h)
	if err != nil {
		host, port = h, ""
	}
	if port != "" && port != strconv.Itoa(s.Port) {
		return false
	}
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	for _, a := range s.Cfg.Server.AllowedHosts {
		if strings.EqualFold(a, host) || strings.EqualFold(a, h) {
			return true
		}
	}
	return false
}

func (s *Server) originAllowed(o string) bool {
	for _, a := range s.AllowedOrigins {
		if o == a {
			return true
		}
	}
	rest, ok := strings.CutPrefix(o, "http://")
	if !ok {
		return false
	}
	return s.hostAllowed(rest) && strings.Contains(rest, ":")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	ae := apperr.Classify(err)
	status := ae.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{"error": ae})
}

func (s *Server) lookupHost(id string) (hosts.Host, error) {
	for _, h := range s.Hosts() {
		if h.ID == id {
			return h, nil
		}
	}
	return hosts.Host{}, apperr.New(http.StatusNotFound, "host_not_found", "Unknown host "+strconv.Quote(id)+".")
}

func (s *Server) timeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.Cfg.Limits.QueryTimeout.Duration)
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	list := s.Hosts()
	all := r.URL.Query().Get("all") == "1"
	out := make([]hosts.Host, 0, len(list))
	for _, h := range list {
		if all || !h.Hidden {
			out = append(out, h)
		}
	}
	writeJSON(w, 200, map[string]any{"hosts": out})
}

func (s *Server) handleContainers(w http.ResponseWriter, r *http.Request) {
	h, err := s.lookupHost(r.PathValue("host"))
	if err != nil {
		writeErr(w, err)
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	s.mu.Lock()
	c, ok := s.ctCache[h.ID]
	s.mu.Unlock()
	if ok && !refresh && time.Since(c.at) < s.ctTTL {
		writeJSON(w, 200, map[string]any{"containers": c.list, "fetchedAt": c.at, "cached": true})
		return
	}
	ctx, cancel := s.timeout(r.Context())
	defer cancel()
	list, err := s.Docker.ListContainers(ctx, h.Target)
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []docker.Container{}
	}
	now := time.Now()
	s.mu.Lock()
	s.ctCache[h.ID] = containerCache{list: list, at: now}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"containers": list, "fetchedAt": now, "cached": false})
}

func (s *Server) offset(ctx context.Context, h hosts.Host, remeasure bool) clock.Offset {
	return s.Clock.Get(ctx, h.ID, remeasure)
}

func (s *Server) handleClock(w http.ResponseWriter, r *http.Request) {
	h, err := s.lookupHost(r.PathValue("host"))
	if err != nil {
		writeErr(w, err)
		return
	}
	ctx, cancel := s.timeout(r.Context())
	defer cancel()
	writeJSON(w, 200, s.offset(ctx, h, r.URL.Query().Get("remeasure") == "1"))
}

func (s *Server) handleClockSet(w http.ResponseWriter, r *http.Request) {
	h, err := s.lookupHost(r.PathValue("host"))
	if err != nil {
		writeErr(w, err)
		return
	}
	var body struct {
		OffsetUs *int64 `json:"offsetUs"`
	}
	if err := decode(r, &body); err != nil || body.OffsetUs == nil {
		writeErr(w, apperr.BadRequest("Body must be {\"offsetUs\": <int>}."))
		return
	}
	writeJSON(w, 200, s.Clock.SetManual(h.ID, *body.OffsetUs))
}

func (s *Server) handleClockClear(w http.ResponseWriter, r *http.Request) {
	h, err := s.lookupHost(r.PathValue("host"))
	if err != nil {
		writeErr(w, err)
		return
	}
	s.Clock.ClearManual(h.ID)
	ctx, cancel := s.timeout(r.Context())
	defer cancel()
	writeJSON(w, 200, s.offset(ctx, h, false))
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg
	if cfg.Noise == nil {
		cfg.Noise = []config.Noise{}
	}
	if cfg.Alias == nil {
		cfg.Alias = []config.Alias{}
	}
	if cfg.Correlation.Keys == nil {
		cfg.Correlation.Keys = []string{}
	}
	writeJSON(w, 200, cfg)
}

func (s *Server) static() http.Handler {
	if s.Static == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write([]byte("logview: frontend not embedded. Build it with `pnpm -C web build` and rebuild without -tags noui, or run the Vite dev server.\n"))
		})
	}
	files := http.FileServerFS(s.Static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(s.Static, p); errors.Is(err, fs.ErrNotExist) {
			// SPA fallback.
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r2)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
