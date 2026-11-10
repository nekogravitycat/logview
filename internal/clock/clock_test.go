package clock

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nekogravitycat/logview/internal/runner"
)

func TestPicksLowestRTT(t *testing.T) {
	base := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	now := base
	rtts := []time.Duration{400 * time.Millisecond, 20 * time.Millisecond, 200 * time.Millisecond}
	call := 0
	const skew = 5 * time.Second
	// The remote reads its clock at the midpoint of each exchange, except
	// the slow samples which are asymmetric (remote reads late).
	measure := func(ctx context.Context, host string) (time.Time, error) {
		rtt := rtts[call]
		read := now.Add(rtt / 2)
		if rtt > 100*time.Millisecond {
			read = now.Add(rtt * 9 / 10)
		}
		now = now.Add(rtt)
		call++
		return read.Add(skew), nil
	}
	c := New(measure)
	c.now = func() time.Time { return now }
	o := c.Get(context.Background(), "h", false)
	if o.Source != SourceAuto || o.RTTUs != 20000 || o.OffsetUs != skew.Microseconds() {
		t.Errorf("offset = %+v", o)
	}
}

func TestCacheAndManual(t *testing.T) {
	var n atomic.Int32
	c := New(func(context.Context, string) (time.Time, error) {
		n.Add(1)
		return time.Now().Add(time.Second), nil
	})
	c.Get(context.Background(), "h", false)
	c.Get(context.Background(), "h", false)
	if n.Load() != 3 {
		t.Errorf("measured %d times, want 3 (one round, cached)", n.Load())
	}
	c.SetManual("h", 1234)
	if o := c.Get(context.Background(), "h", false); o.Source != SourceManual || o.OffsetUs != 1234 {
		t.Errorf("manual = %+v", o)
	}
	if o := c.Get(context.Background(), "h", true); o.Source != SourceAuto {
		t.Errorf("remeasure should clear manual: %+v", o)
	}
}

func TestFailure(t *testing.T) {
	var n atomic.Int32
	c := New(func(context.Context, string) (time.Time, error) {
		n.Add(1)
		return time.Time{}, &runner.ExecError{ExitCode: 255, Remote: true, Stderr: "Connection timed out"}
	})
	o := c.Get(context.Background(), "h", false)
	if o.Source != SourceFailed || o.OffsetUs != 0 || o.Error == nil || o.Error.Code != "ssh_timeout" {
		t.Errorf("o = %+v", o)
	}
	if n.Load() != 1 {
		t.Errorf("ssh failure should not be retried: %d", n.Load())
	}
	// Failures are not cached.
	c.Get(context.Background(), "h", false)
	if n.Load() != 2 {
		t.Error("failed result should be remeasured")
	}
}
