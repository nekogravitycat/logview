package docker

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/parse"
	"github.com/nekogravitycat/logview/internal/runner"
)

// Pattern is a fixed-string filter that may be pushed down to remote grep.
type Pattern struct {
	Text       string `json:"text"`
	IgnoreCase bool   `json:"ignoreCase"`
}

// Pushdown holds the conditions the browser asks to evaluate at the source.
// Excludes drop any matching line; Include keeps only matching lines.
type Pushdown struct {
	Exclude []Pattern `json:"exclude"`
	Include *Pattern  `json:"include"`
}

func (p Pattern) validate() error {
	if p.Text == "" || len(p.Text) > 1024 {
		return apperr.BadRequest("Filter strings must be 1-1024 bytes.")
	}
	for _, r := range p.Text {
		if r == '\n' || r == '\r' || r == 0 {
			return apperr.BadRequest("Filter strings pushed to the remote host cannot contain line breaks.")
		}
		if p.IgnoreCase && r > unicode.MaxASCII {
			return apperr.BadRequest("Case-insensitive remote filters must be ASCII.")
		}
	}
	return nil
}

func (p Pushdown) Validate() error {
	if len(p.Exclude) > 100 {
		return apperr.BadRequest("Too many exclude filters.")
	}
	for _, e := range p.Exclude {
		if err := e.validate(); err != nil {
			return err
		}
	}
	if p.Include != nil {
		return p.Include.validate()
	}
	return nil
}

func (p Pattern) match(line []byte) bool {
	if p.IgnoreCase {
		return bytes.Contains(bytes.ToLower(line), bytes.ToLower([]byte(p.Text)))
	}
	return bytes.Contains(line, []byte(p.Text))
}

// keep evaluates the pushdown in-process, for hosts without grep and for
// the local machine.
func (p Pushdown) keep(line []byte) bool {
	for _, e := range p.Exclude {
		if e.match(line) {
			return false
		}
	}
	return p.Include == nil || p.Include.match(line)
}

func (p Pushdown) stages(lineBuffered bool) []runner.Stage {
	var st []runner.Stage
	base := []string{"-a"}
	if lineBuffered {
		base = append(base, "--line-buffered")
	}
	for _, ic := range []bool{false, true} {
		args := append(append([]string{}, base...), "-v", "-F")
		if ic {
			args = append(args, "-i")
		}
		n := 0
		for _, e := range p.Exclude {
			if e.IgnoreCase == ic {
				args = append(args, "-e", e.Text)
				n++
			}
		}
		if n > 0 {
			st = append(st, runner.Stage{Name: "grep", Args: args})
		}
	}
	if p.Include != nil {
		args := append(append([]string{}, base...), "-F")
		if p.Include.IgnoreCase {
			args = append(args, "-i")
		}
		st = append(st, runner.Stage{Name: "grep", Args: append(args, "-e", p.Include.Text)})
	}
	return st
}

// RawLine is one line of docker logs output.
type RawLine struct {
	TS    time.Time
	HasTS bool
	Body  []byte
	// Cut is set when the line exceeded the read limit.
	Cut bool
}

// LogQuery is a time-range query in the source host's clock.
type LogQuery struct {
	Target    runner.Target
	HostKey   string
	Container string
	Since     time.Time
	Until     time.Time
	Limit     int
	Push      Pushdown
	MaxLine   int
}

type QueryResult struct {
	Lines     []RawLine
	Truncated bool
	// Remote reports that pushdown filters ran on the remote host.
	Remote bool
	Notes  []string
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// QueryLogs runs docker logs for a time range and keeps the newest Limit lines.
func (c *Client) QueryLogs(ctx context.Context, q LogQuery) (QueryResult, error) {
	if !ValidName(q.Container) {
		return QueryResult{}, apperr.BadRequest("Invalid container name.")
	}
	if err := q.Push.Validate(); err != nil {
		return QueryResult{}, err
	}
	var res QueryResult
	tools := c.HostTools(ctx, q.HostKey, q.Target)
	cmd := runner.Command{
		Docker:       []string{"logs", "--timestamps", "--since", rfc(q.Since), "--until", rfc(q.Until), "--", q.Container},
		MergeStderr:  true,
		KillOnHangup: !q.Target.Local,
	}
	hasPush := len(q.Push.Exclude) > 0 || q.Push.Include != nil
	if !q.Target.Local {
		if tools.Grep {
			cmd.Pipe = q.Push.stages(false)
			res.Remote = hasPush
		} else if hasPush {
			res.Notes = append(res.Notes, "grep is not available on this host; all lines are transferred and filtered locally, which may be slower.")
		}
		if tools.Tail {
			cmd.Pipe = append(cmd.Pipe, runner.Stage{Name: "tail", Args: []string{"-n", strconv.Itoa(q.Limit + 1)}})
		}
	}
	localFilter := hasPush && !res.Remote

	p, err := c.R.Start(ctx, q.Target, cmd)
	if err != nil {
		return res, apperr.Classify(err)
	}
	ring := newRing(q.Limit + 1)
	rerr := readLines(p.Stdout(), q.MaxLine, func(l RawLine) error {
		if localFilter && !q.Push.keep(l.Body) {
			return nil
		}
		ring.push(l)
		return nil
	})
	werr := p.Wait()
	lines := ring.slice()
	if err := outputError(lines, werr, q.Target.Local); err != nil {
		return res, err
	}
	if rerr != nil && ctx.Err() == nil {
		return res, apperr.Classify(rerr)
	}
	if ctx.Err() != nil {
		return res, apperr.Classify(ctx.Err())
	}
	if len(lines) > q.Limit {
		res.Truncated = true
		lines = lines[len(lines)-q.Limit:]
	}
	res.Lines = lines
	return res, nil
}

// outputError turns a docker error printed in place of logs into an error.
func outputError(lines []RawLine, werr error, local bool) error {
	var ee *runner.ExecError
	if werr != nil && errors.As(werr, &ee) && ee.Remote && ee.ExitCode == 255 {
		return apperr.Classify(werr)
	}
	anyTS := false
	for _, l := range lines {
		if l.HasTS {
			anyTS = true
			break
		}
	}
	if !anyTS && len(lines) > 0 {
		if err := errFromDaemonLine(string(lines[0].Body)); err != nil {
			return err
		}
	}
	if werr != nil && local && !anyTS {
		if errors.As(werr, &ee) && len(lines) > 0 {
			ee.Stderr = string(lines[0].Body)
		}
		return apperr.Classify(werr)
	}
	if werr != nil && !local && !errors.As(werr, &ee) {
		return apperr.Classify(werr)
	}
	return nil
}

// FollowQuery tails a container.
type FollowQuery struct {
	Target    runner.Target
	HostKey   string
	Container string
	// Since, in the source clock, backfills lines after a reconnect. Zero
	// means start from now.
	Since   time.Time
	Push    Pushdown
	MaxLine int
}

// Follow streams new lines to fn until ctx ends or the container stops.
func (c *Client) Follow(ctx context.Context, q FollowQuery, fn func(RawLine)) error {
	if !ValidName(q.Container) {
		return apperr.BadRequest("Invalid container name.")
	}
	if err := q.Push.Validate(); err != nil {
		return err
	}
	tools := c.HostTools(ctx, q.HostKey, q.Target)
	args := []string{"logs", "--timestamps", "--follow"}
	if q.Since.IsZero() {
		args = append(args, "--tail", "0")
	} else {
		args = append(args, "--since", rfc(q.Since))
	}
	cmd := runner.Command{Docker: append(args, "--", q.Container), MergeStderr: true, KillOnHangup: !q.Target.Local}
	hasPush := len(q.Push.Exclude) > 0 || q.Push.Include != nil
	remote := !q.Target.Local && tools.Grep && tools.LineBuffered
	if remote {
		cmd.Pipe = q.Push.stages(true)
	}
	p, err := c.R.Start(ctx, q.Target, cmd)
	if err != nil {
		return apperr.Classify(err)
	}
	// Leading lines without a timestamp may be a daemon error rather than
	// log output; hold them until a timestamped line proves otherwise.
	var held []RawLine
	sawTS := false
	rerr := readLines(p.Stdout(), q.MaxLine, func(l RawLine) error {
		if hasPush && !remote && !q.Push.keep(l.Body) {
			return nil
		}
		if !sawTS {
			if !l.HasTS && len(held) < 16 {
				held = append(held, l)
				return nil
			}
			sawTS = true
			for _, h := range held {
				fn(h)
			}
			held = nil
		}
		fn(l)
		return nil
	})
	werr := p.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if !sawTS {
		if err := outputError(held, werr, q.Target.Local); err != nil {
			return err
		}
		for _, h := range held {
			fn(h)
		}
	}
	if rerr != nil {
		return apperr.Classify(rerr)
	}
	var ee *runner.ExecError
	if werr != nil && errors.As(werr, &ee) && ee.Remote && ee.ExitCode == 255 {
		return apperr.Classify(werr)
	}
	return nil
}

// readLines splits r into lines, cutting each at max bytes (plus room for
// the timestamp) and discarding the rest of an oversized line.
func readLines(r io.Reader, max int, fn func(RawLine) error) error {
	if max <= 0 {
		max = 64 << 10
	}
	limit := max + 64
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	cut := false
	emit := func() error {
		ts, body, ok := parse.SplitTimestamp(buf)
		b := make([]byte, len(body))
		copy(b, body)
		err := fn(RawLine{TS: ts, HasTS: ok, Body: bytes.TrimRight(b, "\r"), Cut: cut})
		buf, cut = buf[:0], false
		return err
	}
	for {
		chunk, err := br.ReadSlice('\n')
		if len(chunk) > 0 {
			data := chunk
			if data[len(data)-1] == '\n' {
				data = data[:len(data)-1]
			}
			if room := limit - len(buf); room > 0 {
				if len(data) > room {
					data, cut = data[:room], true
				}
				buf = append(buf, data...)
			} else if len(data) > 0 {
				cut = true
			}
			if chunk[len(chunk)-1] == '\n' {
				if ferr := emit(); ferr != nil {
					return ferr
				}
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if len(buf) > 0 {
				if ferr := emit(); ferr != nil {
					return ferr
				}
			}
			if err == io.EOF || errors.Is(err, io.ErrClosedPipe) || strings.Contains(err.Error(), "file already closed") {
				return nil
			}
			return err
		}
	}
}

// ring keeps the newest n lines.
type ring struct {
	buf  []RawLine
	n    int
	head int
	full bool
}

func newRing(n int) *ring { return &ring{buf: make([]RawLine, 0, min(n, 4096)), n: n} }

func (r *ring) push(l RawLine) {
	if len(r.buf) < r.n {
		r.buf = append(r.buf, l)
		return
	}
	r.buf[r.head] = l
	r.head = (r.head + 1) % r.n
	r.full = true
}

func (r *ring) slice() []RawLine {
	if !r.full {
		return r.buf
	}
	out := make([]RawLine, 0, r.n)
	out = append(out, r.buf[r.head:]...)
	return append(out, r.buf[:r.head]...)
}
