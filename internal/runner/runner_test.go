package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var hostile = []string{
	`plain`,
	`it's`,
	`"double"`,
	`a;b`,
	`$(touch /tmp/pwned)`,
	"`id`",
	`$HOME`,
	`--help`,
	`-e`,
	`a | b`,
	`a && b`,
	`*`,
	`\`,
	`'\''`,
	`a b  c`,
	``,
	`!event`,
	`${IFS}`,
	`>out`,
	`#comment`,
	`~root`,
	"tab\there",
	"日本語",
}

func TestShellQuoteRoundTrip(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	for _, in := range hostile {
		// Two layers, as on a real host: the login shell parses
		// "sh -c <script>", then sh parses the script.
		script := "printf '[%s]' " + shellQuote(in)
		outer := "sh -c " + shellQuote(script)
		out, err := exec.Command(sh, "-c", outer).Output()
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got, want := string(out), "["+in+"]"; got != want {
			t.Errorf("quote(%q): got %q want %q", in, got, want)
		}
	}
}

func TestRemoteScriptArgsSurvive(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	for _, in := range hostile {
		tgt := Target{Alias: "h", DockerCmd: []string{"printf", "[%s]"}}
		c := Command{Docker: []string{"logs", "--since", in, in}, MergeStderr: true}
		r := &Exec{}
		argv, err := r.Argv(tgt, c)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		remote := argv[len(argv)-1]
		out, err := exec.Command(sh, "-c", remote).Output()
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		want := "[logs][--since][" + in + "][" + in + "]"
		if string(out) != want {
			t.Errorf("%q: got %q want %q", in, out, want)
		}
	}
}

func TestPipelinePatternsSurvive(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skip("grep not available")
	}
	// printf emits each hostile string on its own line; grep -v -F drops
	// exactly the line equal to the pattern's content.
	for _, in := range hostile {
		if in == "" {
			continue
		}
		tgt := Target{Alias: "h", DockerCmd: []string{"printf", `%s\n`}}
		c := Command{
			Docker: []string{"logs", "keep", in},
			Pipe:   []Stage{{Name: "grep", Args: []string{"-a", "-v", "-F", "-x", "-e", in}}},
		}
		// -x is not in the allowlist; build the script directly to test quoting.
		script := RemoteScript(tgt, c)
		out, err := exec.Command(sh, "-c", "sh -c "+shellQuote(script)).Output()
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		got := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		if len(got) != 2 || got[0] != "logs" || got[1] != "keep" {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestValidate(t *testing.T) {
	remote := Target{Alias: "h"}
	cases := []struct {
		name string
		t    Target
		c    Command
		ok   bool
	}{
		{"ps", remote, Command{Docker: []string{"ps", "-a"}}, true},
		{"run denied", remote, Command{Docker: []string{"run", "alpine"}}, false},
		{"exec denied", remote, Command{Docker: []string{"exec", "c", "sh"}}, false},
		{"rm denied", remote, Command{Docker: []string{"rm", "c"}}, false},
		{"empty", remote, Command{}, false},
		{"newline arg", remote, Command{Docker: []string{"logs", "a\nb"}}, false},
		{"grep ok", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"grep", []string{"-a", "-v", "-F", "-e", "x"}}}}, true},
		{"grep bad flag", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"grep", []string{"-f", "/etc/passwd"}}}}, false},
		{"grep newline pattern", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"grep", []string{"-e", "a\nb"}}}}, false},
		{"grep dangling -e", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"grep", []string{"-e"}}}}, false},
		{"tail ok", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"tail", []string{"-n", "100"}}}}, true},
		{"tail bad", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"tail", []string{"-n", "1;id"}}}}, false},
		{"other stage", remote, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"sh", nil}}}, false},
		{"local pipe", Target{Local: true}, Command{Docker: []string{"logs", "c"}, Pipe: []Stage{{"tail", []string{"-n", "1"}}}}, false},
		{"local probe", Target{Local: true}, Command{Probe: true}, false},
	}
	for _, tc := range cases {
		err := tc.c.Validate(tc.t)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestArgvDestination(t *testing.T) {
	r := &Exec{}
	c := Command{Docker: []string{"ps"}}
	if _, err := r.Argv(Target{Alias: "-oProxyCommand=id"}, c); err == nil {
		t.Error("alias starting with '-' must be rejected")
	}
	argv, err := r.Argv(Target{Alias: "web"}, c)
	if err != nil {
		t.Fatal(err)
	}
	if argv[len(argv)-3] != "--" || argv[len(argv)-2] != "web" {
		t.Errorf("destination must follow --: %q", argv)
	}
	if !contains(argv, "BatchMode=yes") {
		t.Error("BatchMode=yes missing")
	}
	local, err := r.Argv(Target{Local: true, DockerCmd: []string{"docker"}}, Command{Docker: []string{"logs", "$(id)"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(local, "|") != "docker|logs|$(id)" {
		t.Errorf("local argv must be passed verbatim without a shell: %q", local)
	}
}

func TestKillOnHangupScript(t *testing.T) {
	s := RemoteScript(Target{}, Command{Docker: []string{"logs", "-f", "c"}, KillOnHangup: true})
	if s != "trap 'exit 0' TERM; (docker logs -f c; kill $$) & read x; kill 0" {
		t.Errorf("unexpected wrapper: %s", s)
	}
}

// The wrapped script must exit 0 when its pipeline finishes, and stop
// promptly when stdin closes.
func TestKillOnHangupBehaviour(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	done := RemoteScript(Target{DockerCmd: []string{"echo"}}, Command{Docker: []string{"logs", "hi"}, KillOnHangup: true})
	cmd := exec.Command(sh, "-c", done)
	ownProcessGroup(cmd)
	stdin, _ := cmd.StdinPipe()
	out, err := cmd.Output()
	stdin.Close()
	if err != nil || strings.TrimSpace(string(out)) != "logs hi" {
		t.Fatalf("finished pipeline: out=%q err=%v", out, err)
	}

	// A never-ending pipeline must die when stdin reaches EOF.
	forever := "trap 'exit 0' TERM; (sleep 30; kill $$) & read x; kill 0"
	cmd = exec.Command(sh, "-c", forever)
	ownProcessGroup(cmd)
	cmd.Stdin = strings.NewReader("")
	start := time.Now()
	_ = cmd.Run()
	if time.Since(start) > 10*time.Second {
		t.Error("script did not stop on stdin EOF")
	}
}

func TestMakeControlDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no ControlMaster on windows")
	}
	long := filepath.Join(t.TempDir(), strings.Repeat("x", maxControlDir))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	if dir := makeControlDir(long); dir != "" {
		t.Errorf("too-long base must be rejected, got %q", dir)
	}
	if left, _ := os.ReadDir(long); len(left) != 0 {
		t.Errorf("rejected directory was not removed: %v", left)
	}
	dir := makeControlDir(long, "/tmp")
	if dir == "" {
		t.Fatal("expected fallback to /tmp")
	}
	defer os.RemoveAll(dir)
	if filepath.Dir(dir) != "/tmp" || len(dir) > maxControlDir {
		t.Errorf("unexpected control dir %q", dir)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
