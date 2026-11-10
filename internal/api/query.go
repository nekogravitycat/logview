package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/clock"
	"github.com/nekogravitycat/logview/internal/docker"
	"github.com/nekogravitycat/logview/internal/parse"
)

type queryRequest struct {
	Host      string          `json:"host"`
	Container string          `json:"container"`
	Since     time.Time       `json:"since"`
	Until     time.Time       `json:"until"`
	Limit     int             `json:"limit"`
	Pushdown  docker.Pushdown `json:"pushdown"`
	Parse     *parseOverride  `json:"parse"`
	Multiline *bool           `json:"multiline"`
}

type queryResponse struct {
	Lines     []parse.Line    `json:"lines"`
	Truncated bool            `json:"truncated"`
	Limit     int             `json:"limit"`
	Remote    bool            `json:"remoteFilter"`
	Notes     []string        `json:"notes"`
	Clock     clock.Offset    `json:"clock"`
	Container *docker.Inspect `json:"container,omitempty"`
	ElapsedMs int64           `json:"elapsedMs"`
}

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var req queryRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, apperr.BadRequest("Invalid query body: "+err.Error()))
		return
	}
	h, err := s.lookupHost(req.Host)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !docker.ValidName(req.Container) {
		writeErr(w, apperr.BadRequest("Invalid container name."))
		return
	}
	if req.Since.IsZero() || req.Until.IsZero() || !req.Until.After(req.Since) {
		writeErr(w, apperr.BadRequest("since and until are required and until must be after since."))
		return
	}
	max := s.Cfg.Limits.MaxLinesPerView
	if req.Limit <= 0 || req.Limit > max {
		req.Limit = max
	}
	if err := req.Pushdown.Validate(); err != nil {
		writeErr(w, err)
		return
	}
	ps, err := s.settings(req.Parse, req.Multiline)
	if err != nil {
		writeErr(w, err)
		return
	}

	ctx, cancel := s.timeout(r.Context())
	defer cancel()

	// Clock offset and container inspection run in parallel; the offset
	// is needed before the log query to convert the time range.
	var (
		wg      sync.WaitGroup
		insp    docker.Inspect
		inspErr error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		insp, inspErr = s.Docker.InspectContainer(ctx, h.Target, req.Container)
	}()
	off := s.offset(ctx, h, false)
	d := off.Duration()

	res, qerr := s.Docker.QueryLogs(ctx, docker.LogQuery{
		Target: h.Target, HostKey: h.ID, Container: req.Container,
		Since: req.Since.Add(d), Until: req.Until.Add(d),
		Limit: req.Limit, Push: req.Pushdown, MaxLine: s.Cfg.Limits.MaxLineBytes,
	})
	wg.Wait()
	if inspErr != nil {
		writeErr(w, inspErr)
		return
	}
	if err := docker.CheckLogDriver(insp.LogDriver); err != nil {
		writeErr(w, err)
		return
	}
	if qerr != nil {
		writeErr(w, qerr)
		return
	}
	out := queryResponse{
		Lines: s.convert(res.Lines, d, req.Since, ps), Truncated: res.Truncated, Limit: req.Limit,
		Remote: res.Remote, Notes: res.Notes, Clock: off, Container: &insp,
	}
	if out.Notes == nil {
		out.Notes = []string{}
	}
	switch insp.LogDriver {
	case "json-file", "local", "journald", "":
	default:
		out.Notes = append(out.Notes, "Logging driver \""+insp.LogDriver+"\" is read through Docker's dual-logging cache, which may hold only recent lines.")
	}
	out.ElapsedMs = time.Since(start).Milliseconds()
	writeJSON(w, 200, out)
}

// parseOverride replaces the configured field names for one view (F-3.6).
type parseOverride struct {
	LevelKeys   []string `json:"levelKeys,omitempty"`
	MessageKeys []string `json:"messageKeys,omitempty"`
	TimeKeys    []string `json:"timeKeys,omitempty"`
}

// parseSettings is the parser and multiline rule for one request.
type parseSettings struct {
	parser *parse.Parser
	ml     *parse.Multiline
}

const maxMerged = 1000

func (s *Server) settings(o *parseOverride, multiline *bool) (parseSettings, error) {
	ps := parseSettings{parser: s.parser, ml: s.multiline}
	if multiline != nil && !*multiline {
		ps.ml = nil
	}
	if o == nil || (len(o.LevelKeys) == 0 && len(o.MessageKeys) == 0 && len(o.TimeKeys) == 0) {
		return ps, nil
	}
	for _, list := range [][]string{o.LevelKeys, o.MessageKeys, o.TimeKeys} {
		if len(list) > 32 {
			return ps, apperr.BadRequest("Too many parse keys.")
		}
		for _, k := range list {
			if k == "" || len(k) > 128 {
				return ps, apperr.BadRequest("Parse keys must be 1-128 bytes.")
			}
		}
	}
	opt := s.parseOpts
	if len(o.LevelKeys) > 0 {
		opt.LevelKeys = o.LevelKeys
	}
	if len(o.MessageKeys) > 0 {
		opt.MessageKeys = o.MessageKeys
	}
	if len(o.TimeKeys) > 0 {
		opt.TimeKeys = o.TimeKeys
	}
	ps.parser = parse.New(opt)
	return ps, nil
}

// convert parses raw lines, merges continuation lines into the line before
// them, and maps engine timestamps onto the local clock. Lines without a
// timestamp inherit the previous line's time.
func (s *Server) convert(raw []docker.RawLine, offset time.Duration, fallback time.Time, ps parseSettings) []parse.Line {
	out := make([]parse.Line, 0, len(raw))
	prev := fallback.UnixMicro()
	for i := 0; i < len(raw); {
		rl := raw[i]
		body, cut := rl.Body, rl.Cut
		j, n := i+1, 0
		if ps.ml != nil {
			var buf []byte
			last := rl.TS
			for j < len(raw) && n < maxMerged && len(body)+len(buf) < s.Cfg.Limits.MaxLineBytes &&
				ps.ml.Continues(last, raw[j].TS, raw[j].HasTS, raw[j].Body) {
				if buf == nil {
					buf = append([]byte{}, body...)
				}
				buf = append(append(buf, '\n'), raw[j].Body...)
				cut = cut || raw[j].Cut
				if raw[j].HasTS {
					last = raw[j].TS
				}
				j++
				n++
			}
			if buf != nil {
				body = buf
			}
		}
		l := ps.parser.Parse(body)
		l.N = n
		if cut {
			l.Trunc = true
		}
		if rl.HasTS {
			l.RT = rl.TS.UTC().Format(time.RFC3339Nano)
			l.T = rl.TS.Add(-offset).UnixMicro()
			prev = l.T
		} else {
			l.NoTS = true
			l.T = prev
		}
		out = append(out, l)
		i = j
	}
	return out
}
