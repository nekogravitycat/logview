// Package runner is the only package allowed to start subprocesses. It
// enforces a hard-coded allowlist of read-only commands, quotes every argument
// for the remote shell, and ties each child's lifetime to a context.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Target is where a command runs: the local machine or an SSH destination.
type Target struct {
	// Local runs docker directly on this machine, without a shell.
	Local bool
	// Alias is an ~/.ssh/config Host alias. Ignored when SSHArgs is set.
	Alias string
	// SSHArgs is a full ssh argument list ending with the destination, for
	// hosts declared only in the logview config file.
	SSHArgs []string
	// DockerCmd is the docker invocation, e.g. ["sudo", "docker"]. Defaults to ["docker"].
	DockerCmd []string
}

// Stage is one filter stage of a remote pipeline. Only grep and tail with a
// fixed flag set are accepted.
type Stage struct {
	Name string
	Args []string
}

// Command describes a whitelisted docker invocation.
type Command struct {
	// Docker holds the docker subcommand and its arguments.
	Docker []string
	// Pipe stages run after docker on the remote host. Not allowed locally.
	Pipe []Stage
	// MergeStderr sends docker's stderr into stdout (2>&1), which docker
	// logs needs because container stderr is written there.
	MergeStderr bool
	// KillOnHangup wraps the remote script so that it is terminated when the
	// SSH connection drops, instead of lingering on the remote host.
	KillOnHangup bool
	// Probe replaces Docker with a check for the remote filter tools.
	Probe bool
}

// ExecError is a command that ran but exited unsuccessfully.
type ExecError struct {
	ExitCode int
	Stderr   string
	Remote   bool
}

func (e *ExecError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		return fmt.Sprintf("exit status %d", e.ExitCode)
	}
	return msg
}

var allowedDocker = map[string]bool{"ps": true, "logs": true, "info": true, "inspect": true}

var digits = regexp.MustCompile(`^[0-9]+$`)

// ProbeScript prints the path of each available filter tool, and whether
// grep supports --line-buffered (BusyBox grep does not).
const ProbeScript = "command -v grep; command -v tail; echo x | grep --line-buffered x >/dev/null 2>&1 && echo line-buffered; exit 0"

// Validate checks c against the allowlist.
func (c Command) Validate(t Target) error {
	if c.Probe {
		if t.Local {
			return errors.New("runner: probe is remote-only")
		}
		if len(c.Docker) > 0 || len(c.Pipe) > 0 {
			return errors.New("runner: probe takes no arguments")
		}
		return nil
	}
	if len(c.Docker) == 0 || !allowedDocker[c.Docker[0]] {
		return fmt.Errorf("runner: docker subcommand %q is not allowed", first(c.Docker))
	}
	for _, a := range c.Docker {
		if strings.ContainsAny(a, "\x00\n\r") {
			return errors.New("runner: argument contains a control character")
		}
	}
	if len(c.Pipe) > 0 && t.Local {
		return errors.New("runner: pipelines are remote-only")
	}
	for _, s := range c.Pipe {
		if err := validateStage(s); err != nil {
			return err
		}
	}
	return nil
}

func validateStage(s Stage) error {
	switch s.Name {
	case "grep":
		for i := 0; i < len(s.Args); i++ {
			switch s.Args[i] {
			case "-a", "-v", "-F", "-i", "--line-buffered":
			case "-e":
				if i+1 >= len(s.Args) {
					return errors.New("runner: grep -e needs a pattern")
				}
				if strings.ContainsAny(s.Args[i+1], "\x00\n\r") {
					return errors.New("runner: grep pattern contains a control character")
				}
				i++
			default:
				return fmt.Errorf("runner: grep flag %q is not allowed", s.Args[i])
			}
		}
		return nil
	case "tail":
		if len(s.Args) != 2 || s.Args[0] != "-n" || !digits.MatchString(s.Args[1]) {
			return errors.New("runner: tail accepts only -n <count>")
		}
		return nil
	}
	return fmt.Errorf("runner: pipeline stage %q is not allowed", s.Name)
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// RemoteScript renders the POSIX sh script run on a remote host.
func RemoteScript(t Target, c Command) string {
	if c.Probe {
		return ProbeScript
	}
	var b strings.Builder
	b.WriteString(joinQuoted(dockerCmd(t)))
	b.WriteByte(' ')
	b.WriteString(joinQuoted(c.Docker))
	if c.MergeStderr {
		b.WriteString(" 2>&1")
	}
	for _, s := range c.Pipe {
		b.WriteString(" | ")
		b.WriteString(shellQuote(s.Name))
		if len(s.Args) > 0 {
			b.WriteByte(' ')
			b.WriteString(joinQuoted(s.Args))
		}
	}
	script := b.String()
	if c.KillOnHangup {
		// The pipeline runs in the background while the shell blocks on
		// stdin. When ssh disconnects, read hits EOF and kill 0 terminates
		// the whole process group. When the pipeline ends on its own it
		// signals the shell, whose trap exits 0: dying by signal would make
		// ssh report exit 255, indistinguishable from a connection error.
		script = "trap 'exit 0' TERM; (" + script + "; kill $$) & read x; kill 0"
	}
	return script
}

func dockerCmd(t Target) []string {
	if len(t.DockerCmd) == 0 {
		return []string{"docker"}
	}
	return t.DockerCmd
}

// Argv returns the program and argument vector for c on t.
func (r *Exec) Argv(t Target, c Command) ([]string, error) {
	if err := c.Validate(t); err != nil {
		return nil, err
	}
	if t.Local {
		return append(append([]string{}, dockerCmd(t)...), c.Docker...), nil
	}
	argv := []string{r.sshPath()}
	argv = append(argv, r.sshOptions()...)
	switch {
	case len(t.SSHArgs) > 0:
		argv = append(argv, t.SSHArgs...)
	case t.Alias != "" && !strings.HasPrefix(t.Alias, "-"):
		argv = append(argv, "--", t.Alias)
	default:
		return nil, fmt.Errorf("runner: invalid ssh destination %q", t.Alias)
	}
	return append(argv, "sh -c "+shellQuote(RemoteScript(t, c))), nil
}

// Runner starts whitelisted commands. Other packages depend on this
// interface so tests can substitute a fake.
type Runner interface {
	// Run executes c and returns its stdout.
	Run(ctx context.Context, t Target, c Command) ([]byte, error)
	// Start executes c and streams its stdout.
	Start(ctx context.Context, t Target, c Command) (Process, error)
}

// Process is a running command.
type Process interface {
	Stdout() io.Reader
	// Wait blocks until the process exits and returns an *ExecError on a
	// non-zero exit.
	Wait() error
}

// Exec is the real Runner backed by os/exec.
type Exec struct {
	SSH string // ssh binary; "ssh" when empty
	// ControlDir enables SSH connection multiplexing when non-empty.
	ControlDir string
	// MaxOutput caps buffered output of Run.
	MaxOutput int64
}

// NewExec returns a runner. On platforms with ControlMaster support it
// creates a private socket directory; call Close to remove it.
func NewExec() *Exec {
	e := &Exec{MaxOutput: 256 << 20}
	if runtime.GOOS != "windows" {
		e.ControlDir = makeControlDir(os.TempDir(), "/tmp")
	}
	return e
}

// maxControlDir is the longest directory that still leaves room for the
// socket path. sun_path holds 104 bytes including the NUL on macOS (108 on
// Linux), and ssh appends "/", the 40-character %C hash and, while binding,
// "." plus 16 random characters.
const maxControlDir = 103 - 1 - 40 - 17

// makeControlDir creates a private directory under the first base that yields
// a short enough path. macOS's per-user $TMPDIR is usually too long. It
// returns "" (multiplexing disabled) if no base works.
func makeControlDir(bases ...string) string {
	for _, base := range bases {
		dir, err := os.MkdirTemp(base, "lv")
		if err != nil {
			continue
		}
		if len(dir) <= maxControlDir {
			return dir
		}
		os.Remove(dir)
	}
	return ""
}

// Close removes the control socket directory.
func (r *Exec) Close() {
	if r.ControlDir != "" {
		os.RemoveAll(r.ControlDir)
	}
}

func (r *Exec) sshPath() string {
	if r.SSH != "" {
		return r.SSH
	}
	return "ssh"
}

func (r *Exec) sshOptions() []string {
	opts := []string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
	}
	if r.ControlDir != "" {
		opts = append(opts,
			"-o", "ControlMaster=auto",
			"-o", "ControlPath="+r.ControlDir+"/%C",
			"-o", "ControlPersist=60",
		)
	}
	return opts
}

func (r *Exec) command(ctx context.Context, t Target, c Command) (*exec.Cmd, error) {
	argv, err := r.Argv(t, c)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = 2 * time.Second
	setSysProcAttr(cmd)
	return cmd, nil
}

// stderrCapture reads a child's stderr through an *os.File so that Wait does
// not block on it: a backgrounded ssh ControlPersist master inherits stderr
// and would otherwise keep the pipe open for its whole lifetime.
type stderrCapture struct {
	r, w *os.File
	mu   sync.Mutex
	buf  bytes.Buffer
	done chan struct{}
}

func newStderrCapture() (*stderrCapture, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	s := &stderrCapture{r: r, w: w, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		chunk := make([]byte, 4096)
		for {
			n, err := r.Read(chunk)
			if n > 0 {
				s.mu.Lock()
				if s.buf.Len() < 64<<10 {
					s.buf.Write(chunk[:n])
				}
				s.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return s, nil
}

// afterStart closes the parent's copy of the write end.
func (s *stderrCapture) afterStart() { s.w.Close() }

// finish waits briefly for remaining output, then closes the read end.
func (s *stderrCapture) finish() string {
	select {
	case <-s.done:
	case <-time.After(200 * time.Millisecond):
	}
	s.r.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (r *Exec) Run(ctx context.Context, t Target, c Command) ([]byte, error) {
	cmd, err := r.command(ctx, t, c)
	if err != nil {
		return nil, err
	}
	stderr, err := newStderrCapture()
	if err != nil {
		return nil, err
	}
	var out limitedBuffer
	out.max = r.MaxOutput
	cmd.Stdout = &out
	cmd.Stderr = stderr.w
	if c.MergeStderr && t.Local {
		cmd.Stderr = cmd.Stdout
	}
	if err := cmd.Start(); err != nil {
		stderr.w.Close()
		stderr.r.Close()
		return nil, startError(err)
	}
	stderr.afterStart()
	werr := cmd.Wait()
	errText := stderr.finish()
	return out.Bytes(), waitError(ctx, werr, errText, !t.Local)
}

type proc struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	stderr *stderrCapture
	ctx    context.Context
	remote bool
}

func (p *proc) Stdout() io.Reader { return p.stdout }

func (p *proc) Wait() error {
	werr := p.cmd.Wait()
	return waitError(p.ctx, werr, p.stderr.finish(), p.remote)
}

func (r *Exec) Start(ctx context.Context, t Target, c Command) (Process, error) {
	cmd, err := r.command(ctx, t, c)
	if err != nil {
		return nil, err
	}
	stderr, err := newStderrCapture()
	if err != nil {
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		stderr.w.Close()
		stderr.r.Close()
		return nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = stderr.w
	if c.MergeStderr && t.Local {
		cmd.Stderr = pw
	}
	if !t.Local && c.KillOnHangup {
		// Keep ssh's stdin open; its EOF tells the remote script to stop.
		// exec closes the pipe after Wait.
		if _, err := cmd.StdinPipe(); err != nil {
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		stderr.w.Close()
		stderr.r.Close()
		return nil, startError(err)
	}
	pw.Close()
	stderr.afterStart()
	go func() {
		<-ctx.Done()
		pr.Close()
	}()
	return &proc{cmd: cmd, stdout: pr, stderr: stderr, ctx: ctx, remote: !t.Local}, nil
}

func startError(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return &ExecError{ExitCode: 127, Stderr: err.Error()}
	}
	return err
}

func waitError(ctx context.Context, werr error, stderr string, remote bool) error {
	if werr == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		return &ExecError{ExitCode: ee.ExitCode(), Stderr: stderr, Remote: remote}
	}
	if errors.Is(werr, exec.ErrWaitDelay) {
		return nil
	}
	return werr
}

// limitedBuffer stops accepting data after max bytes but reports success so
// the child is not killed by a write error.
type limitedBuffer struct {
	bytes.Buffer
	max       int64
	Truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.max > 0 && int64(b.Len()+len(p)) > b.max {
		b.Truncated = true
		room := int(b.max) - b.Len()
		if room > 0 {
			b.Buffer.Write(p[:room])
		}
		return len(p), nil
	}
	return b.Buffer.Write(p)
}
