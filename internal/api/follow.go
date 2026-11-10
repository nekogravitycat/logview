package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/docker"
	"github.com/nekogravitycat/logview/internal/parse"
)

type followView struct {
	ID        string `json:"id"`
	Host      string `json:"host"`
	Container string `json:"container"`
	// Since, in the local clock, backfills lines after a reconnect.
	Since     *time.Time      `json:"since"`
	Pushdown  docker.Pushdown `json:"pushdown"`
	Parse     *parseOverride  `json:"parse"`
	Multiline *bool           `json:"multiline"`
}

type followRequest struct {
	Views []followView `json:"views"`
}

type followStatus struct {
	View  string        `json:"v"`
	State string        `json:"state"` // live | ended | error
	Error *apperr.Error `json:"error,omitempty"`
}

type followBatch struct {
	View    string       `json:"v"`
	Lines   []parse.Line `json:"lines"`
	Dropped int          `json:"dropped,omitempty"`
}

// handleFollow streams new lines for several views over one SSE connection.
// Browsers allow few concurrent HTTP/1.1 connections per origin, so views
// share a stream. When the client goes away every child process is stopped
// before the handler returns.
func (s *Server) handleFollow(w http.ResponseWriter, r *http.Request) {
	raw, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, apperr.BadRequest("q must be base64url-encoded JSON."))
		return
	}
	var req followRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeErr(w, apperr.BadRequest("Invalid follow request: "+err.Error()))
		return
	}
	if len(req.Views) == 0 || len(req.Views) > 64 {
		writeErr(w, apperr.BadRequest("Follow between 1 and 64 views."))
		return
	}
	for _, v := range req.Views {
		if v.ID == "" || len(v.ID) > 64 || !docker.ValidName(v.Container) {
			writeErr(w, apperr.BadRequest("Each view needs an id and a valid container name."))
			return
		}
		if err := v.Pushdown.Validate(); err != nil {
			writeErr(w, err)
			return
		}
		if _, err := s.settings(v.Parse, v.Multiline); err != nil {
			writeErr(w, err)
			return
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, apperr.New(500, "internal", "Streaming is not supported."))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	maxPending := s.Cfg.Limits.LiveBufferLines
	if maxPending <= 0 {
		maxPending = 50000
	}
	var (
		mu       sync.Mutex
		pending  = map[string][]parse.Line{}
		dropped  = map[string]int{}
		statuses []followStatus
		wake     = make(chan struct{}, 1)
	)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	setStatus := func(st followStatus) {
		mu.Lock()
		statuses = append(statuses, st)
		mu.Unlock()
		notify()
	}

	var wg sync.WaitGroup
	for _, v := range req.Views {
		wg.Add(1)
		go func(v followView) {
			defer wg.Done()
			h, err := s.lookupHost(v.Host)
			if err != nil {
				setStatus(followStatus{View: v.ID, State: "error", Error: apperr.Classify(err)})
				return
			}
			off := s.offset(ctx, h, false).Duration()
			q := docker.FollowQuery{Target: h.Target, HostKey: h.ID, Container: v.Container, Push: v.Pushdown, MaxLine: s.Cfg.Limits.MaxLineBytes}
			prev := time.Now().UnixMicro()
			if v.Since != nil {
				q.Since = v.Since.Add(off)
				prev = v.Since.UnixMicro()
			}
			ps, _ := s.settings(v.Parse, v.Multiline)
			ml := ps.ml
			ps.ml = nil // continuation lines are flagged, then merged by the browser
			var lastTS time.Time
			setStatus(followStatus{View: v.ID, State: "live"})
			err = s.Docker.Follow(ctx, q, func(rl docker.RawLine) {
				l := s.convert([]docker.RawLine{rl}, off, time.UnixMicro(prev), ps)[0]
				l.Cont = !lastTS.IsZero() && ml.Continues(lastTS, rl.TS, rl.HasTS, rl.Body)
				if rl.HasTS {
					lastTS = rl.TS
				}
				prev = l.T
				mu.Lock()
				p := append(pending[v.ID], l)
				if len(p) > maxPending {
					dropped[v.ID] += len(p) - maxPending
					p = p[len(p)-maxPending:]
				}
				pending[v.ID] = p
				mu.Unlock()
				notify()
			})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				setStatus(followStatus{View: v.ID, State: "error", Error: apperr.Classify(err)})
				return
			}
			setStatus(followStatus{View: v.ID, State: "ended"})
		}(v)
	}
	defer wg.Wait()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
			continue
		case <-wake:
		}
		// Coalesce bursts into fewer events.
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		batches := make([]followBatch, 0, len(pending))
		for id, lines := range pending {
			batches = append(batches, followBatch{View: id, Lines: lines, Dropped: dropped[id]})
		}
		pending = map[string][]parse.Line{}
		dropped = map[string]int{}
		sts := statuses
		statuses = nil
		mu.Unlock()
		for _, b := range batches {
			if err := writeEvent(w, "lines", b); err != nil {
				return
			}
		}
		for _, st := range sts {
			if err := writeEvent(w, "status", st); err != nil {
				return
			}
		}
		flusher.Flush()
	}
}

func writeEvent(w http.ResponseWriter, event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	return err
}
