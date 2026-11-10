// Package fake provides a scripted runner.Runner for tests.
package fake

import (
	"bytes"
	"context"
	"io"
	"sync"

	"github.com/nekogravitycat/logview/internal/runner"
)

// Response is what a matching call returns.
type Response struct {
	Out []byte
	Err error
}

// Runner returns responses by docker subcommand ("probe" for probes) and
// records every validated command.
type Runner struct {
	mu        sync.Mutex
	Responses map[string]Response
	Calls     []runner.Command
	// Handler, when set, overrides Responses.
	Handler func(runner.Target, runner.Command) Response
}

func (f *Runner) respond(t runner.Target, c runner.Command) (Response, error) {
	if err := c.Validate(t); err != nil {
		return Response{}, err
	}
	f.mu.Lock()
	f.Calls = append(f.Calls, c)
	h := f.Handler
	f.mu.Unlock()
	if h != nil {
		return h(t, c), nil
	}
	key := "probe"
	if !c.Probe {
		key = c.Docker[0]
	}
	return f.Responses[key], nil
}

func (f *Runner) Run(_ context.Context, t runner.Target, c runner.Command) ([]byte, error) {
	r, err := f.respond(t, c)
	if err != nil {
		return nil, err
	}
	return r.Out, r.Err
}

type proc struct {
	r   io.Reader
	err error
}

func (p *proc) Stdout() io.Reader { return p.r }
func (p *proc) Wait() error       { return p.err }

func (f *Runner) Start(_ context.Context, t runner.Target, c runner.Command) (runner.Process, error) {
	r, err := f.respond(t, c)
	if err != nil {
		return nil, err
	}
	return &proc{r: bytes.NewReader(r.Out), err: r.Err}, nil
}

// LastCall returns the most recent command.
func (f *Runner) LastCall() runner.Command {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Calls[len(f.Calls)-1]
}
