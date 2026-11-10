// Package clock measures each Docker daemon's clock offset from the local
// clock and caches the result.
package clock

import (
	"context"
	"sync"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
)

// Source of an offset.
const (
	SourceAuto   = "auto"
	SourceManual = "manual"
	SourceFailed = "failed"
)

// Offset is remote clock minus local clock.
type Offset struct {
	Host string `json:"host"`
	// OffsetUs is the offset in microseconds: remote = local + offset.
	OffsetUs   int64         `json:"offsetUs"`
	RTTUs      int64         `json:"rttUs"`
	Source     string        `json:"source"`
	MeasuredAt time.Time     `json:"measuredAt"`
	Error      *apperr.Error `json:"error,omitempty"`
}

// Duration returns the offset as a time.Duration.
func (o Offset) Duration() time.Duration { return time.Duration(o.OffsetUs) * time.Microsecond }

// DaemonTimeFunc reads the daemon's current time for a host.
type DaemonTimeFunc func(ctx context.Context, host string) (time.Time, error)

type Clock struct {
	measure DaemonTimeFunc
	ttl     time.Duration
	now     func() time.Time
	samples int

	mu     sync.Mutex
	cache  map[string]Offset
	manual map[string]int64
	flight map[string]*call
}

type call struct {
	done chan struct{}
	res  Offset
}

func New(measure DaemonTimeFunc) *Clock {
	return &Clock{
		measure: measure, ttl: 5 * time.Minute, now: time.Now, samples: 3,
		cache: map[string]Offset{}, manual: map[string]int64{}, flight: map[string]*call{},
	}
}

// Get returns a cached or freshly measured offset. Measurement failure is
// reported in the result with a zero offset, never as an error.
func (c *Clock) Get(ctx context.Context, host string, remeasure bool) Offset {
	c.mu.Lock()
	if us, ok := c.manual[host]; ok && !remeasure {
		auto := c.cache[host]
		c.mu.Unlock()
		return Offset{Host: host, OffsetUs: us, RTTUs: auto.RTTUs, Source: SourceManual, MeasuredAt: auto.MeasuredAt}
	}
	if o, ok := c.cache[host]; ok && !remeasure && c.now().Sub(o.MeasuredAt) < c.ttl && o.Source != SourceFailed {
		c.mu.Unlock()
		return o
	}
	if f, ok := c.flight[host]; ok {
		c.mu.Unlock()
		select {
		case <-f.done:
			return f.res
		case <-ctx.Done():
			return Offset{Host: host, Source: SourceFailed, Error: apperr.Classify(ctx.Err())}
		}
	}
	f := &call{done: make(chan struct{})}
	c.flight[host] = f
	if remeasure {
		delete(c.manual, host)
	}
	c.mu.Unlock()

	f.res = c.doMeasure(ctx, host)
	c.mu.Lock()
	c.cache[host] = f.res
	delete(c.flight, host)
	c.mu.Unlock()
	close(f.done)
	return f.res
}

// Cached returns the offset without measuring; ok is false when unknown.
func (c *Clock) Cached(host string) (Offset, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if us, ok := c.manual[host]; ok {
		return Offset{Host: host, OffsetUs: us, Source: SourceManual}, true
	}
	o, ok := c.cache[host]
	return o, ok
}

// SetManual overrides a host's offset until cleared or remeasured.
func (c *Clock) SetManual(host string, us int64) Offset {
	c.mu.Lock()
	c.manual[host] = us
	auto := c.cache[host]
	c.mu.Unlock()
	return Offset{Host: host, OffsetUs: us, RTTUs: auto.RTTUs, Source: SourceManual, MeasuredAt: auto.MeasuredAt}
}

// ClearManual removes a manual override.
func (c *Clock) ClearManual(host string) {
	c.mu.Lock()
	delete(c.manual, host)
	c.mu.Unlock()
}

func (c *Clock) doMeasure(ctx context.Context, host string) Offset {
	best := Offset{Host: host, Source: SourceFailed}
	var lastErr error
	got := false
	for i := 0; i < c.samples; i++ {
		t0 := c.now()
		remote, err := c.measure(ctx, host)
		t1 := c.now()
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			// A connection-level failure will repeat; stop early.
			if ae := apperr.Classify(err); ae.Code != "command_failed" && ae.Code != "internal" {
				break
			}
			continue
		}
		rtt := t1.Sub(t0)
		mid := t0.Add(rtt / 2)
		o := Offset{Host: host, OffsetUs: remote.Sub(mid).Microseconds(), RTTUs: rtt.Microseconds(), Source: SourceAuto, MeasuredAt: t1}
		if !got || o.RTTUs < best.RTTUs {
			best, got = o, true
		}
	}
	if !got {
		best.MeasuredAt = c.now()
		best.Error = apperr.Classify(lastErr)
	}
	return best
}
