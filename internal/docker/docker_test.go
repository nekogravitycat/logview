package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/runner"
	"github.com/nekogravitycat/logview/internal/runner/fake"
)

var remote = runner.Target{Alias: "h"}

func TestParsePS(t *testing.T) {
	out := `{"ID":"aaa","Names":"old","Image":"x","State":"exited","Status":"Exited (0)","CreatedAt":"2026-11-09 10:00:00 +0000 UTC","Labels":""}
{"ID":"bbb","Names":"api","Image":"y","State":"running","Status":"Up 2 hours","CreatedAt":"2026-11-10 10:00:00 +0800 CST","Labels":"com.docker.compose.project=shop,com.docker.compose.service=api"}
{"ID":"ccc","Names":"newer","Image":"x","State":"exited","Status":"Exited (1)","CreatedAt":"2026-11-10 09:00:00 +0000 UTC","Labels":""}
`
	list, err := ParsePS([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "api,newer,old" {
		t.Errorf("order = %v", names)
	}
	if list[0].ComposeProject != "shop" || list[0].ComposeService != "api" || list[0].Created.IsZero() {
		t.Errorf("api = %+v", list[0])
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"api", "app_api-1", "a.b", "0abc"} {
		if !ValidName(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "-rm", "a b", "a;b", "$(id)", "a/b", ".hidden", "x\n", "`id`"} {
		if ValidName(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestQueryPushdownAndTruncation(t *testing.T) {
	f := &fake.Runner{Responses: map[string]fake.Response{
		"probe": {Out: []byte("/usr/bin/grep\n/usr/bin/tail\n")},
		"logs": {Out: []byte(
			"2026-11-10T00:00:01.000000000Z one\n" +
				"2026-11-10T00:00:02.000000000Z two\n" +
				"continuation\n" +
				"2026-11-10T00:00:03.000000000Z three\n")},
	}}
	c := New(f)
	res, err := c.QueryLogs(context.Background(), LogQuery{
		Target: remote, HostKey: "h", Container: "api",
		Since: time.Unix(0, 0), Until: time.Unix(10, 0), Limit: 3,
		Push: Pushdown{Exclude: []Pattern{{Text: "GET /healthz"}, {Text: "ping", IgnoreCase: true}}, Include: &Pattern{Text: "x"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || len(res.Lines) != 3 || string(res.Lines[0].Body) != "two" || res.Lines[1].HasTS {
		t.Fatalf("res = %+v", res)
	}
	if !res.Remote {
		t.Error("expected remote filtering")
	}
	cmd := f.LastCall()
	if len(cmd.Pipe) != 4 {
		t.Fatalf("pipe = %+v", cmd.Pipe)
	}
	if !slices.Equal(cmd.Pipe[0].Args, []string{"-a", "-v", "-F", "-e", "GET /healthz"}) ||
		!slices.Equal(cmd.Pipe[1].Args, []string{"-a", "-v", "-F", "-i", "-e", "ping"}) ||
		!slices.Equal(cmd.Pipe[2].Args, []string{"-a", "-F", "-e", "x"}) ||
		!slices.Equal(cmd.Pipe[3].Args, []string{"-n", "4"}) {
		t.Errorf("pipe = %+v", cmd.Pipe)
	}
	if !cmd.KillOnHangup || !cmd.MergeStderr {
		t.Error("logs must merge stderr and stop on hangup")
	}
	if cmd.Docker[len(cmd.Docker)-2] != "--" {
		t.Error("container must follow --")
	}
}

func TestQueryLocalFilters(t *testing.T) {
	f := &fake.Runner{Responses: map[string]fake.Response{
		"logs": {Out: []byte(
			"2026-11-10T00:00:01Z GET /healthz 200\n" +
				"2026-11-10T00:00:02Z PING\n" +
				"2026-11-10T00:00:03Z real work\n")},
	}}
	res, err := New(f).QueryLogs(context.Background(), LogQuery{
		Target: runner.Target{Local: true}, Container: "api", Limit: 10,
		Push: Pushdown{Exclude: []Pattern{{Text: "GET /healthz"}, {Text: "ping", IgnoreCase: true}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 1 || string(res.Lines[0].Body) != "real work" || res.Remote {
		t.Errorf("res = %+v", res)
	}
	if len(f.LastCall().Pipe) != 0 {
		t.Error("local queries must not use a shell pipeline")
	}
}

func TestQueryNoGrep(t *testing.T) {
	f := &fake.Runner{Responses: map[string]fake.Response{
		"probe": {Out: []byte("/usr/bin/tail\n")},
		"logs":  {Out: []byte("2026-11-10T00:00:01Z keep\n2026-11-10T00:00:02Z drop me\n")},
	}}
	res, err := New(f).QueryLogs(context.Background(), LogQuery{
		Target: remote, HostKey: "h", Container: "api", Limit: 10,
		Push: Pushdown{Exclude: []Pattern{{Text: "drop"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 1 || res.Remote || len(res.Notes) == 0 {
		t.Errorf("res = %+v", res)
	}
}

func TestQueryDaemonError(t *testing.T) {
	f := &fake.Runner{Responses: map[string]fake.Response{
		"logs": {Out: []byte("Error response from daemon: No such container: api\n")},
	}}
	_, err := New(f).QueryLogs(context.Background(), LogQuery{Target: remote, HostKey: "h", Container: "api", Limit: 10})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "container_not_found" {
		t.Errorf("err = %v", err)
	}
}

func TestQuerySSHFailure(t *testing.T) {
	f := &fake.Runner{Responses: map[string]fake.Response{
		"logs": {Err: &runner.ExecError{ExitCode: 255, Remote: true, Stderr: "user@h: Permission denied (publickey)."}},
	}}
	_, err := New(f).QueryLogs(context.Background(), LogQuery{Target: remote, HostKey: "h", Container: "api", Limit: 10})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "ssh_auth" {
		t.Errorf("err = %v", err)
	}
}

func TestPushdownValidation(t *testing.T) {
	bad := []Pushdown{
		{Exclude: []Pattern{{Text: ""}}},
		{Exclude: []Pattern{{Text: "a\nb"}}},
		{Include: &Pattern{Text: "café", IgnoreCase: true}},
	}
	for _, p := range bad {
		if p.Validate() == nil {
			t.Errorf("%+v should be rejected", p)
		}
	}
	if (Pushdown{Include: &Pattern{Text: "café"}}).Validate() != nil {
		t.Error("case-sensitive non-ASCII is fine")
	}
}

func TestReadLinesCut(t *testing.T) {
	long := "2026-11-10T00:00:01Z " + strings.Repeat("x", 200000) + "\nnext\n"
	var got []RawLine
	err := readLines(strings.NewReader(long), 1000, func(l RawLine) error { got = append(got, l); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Cut || len(got[0].Body) > 1100 || string(got[1].Body) != "next" {
		t.Errorf("got %d lines, cut=%v len=%d", len(got), got[0].Cut, len(got[0].Body))
	}
}

func TestClassifyDockerErrors(t *testing.T) {
	cases := map[string]string{
		"permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock": "docker_permission",
		"sh: 1: docker: not found":                         "docker_not_found",
		"Cannot connect to the Docker daemon at unix:///x": "docker_daemon",
		"sudo: a password is required":                     "docker_sudo",
	}
	for in, want := range cases {
		got := apperr.Classify(&runner.ExecError{ExitCode: 1, Remote: true, Stderr: in})
		if got.Code != want {
			t.Errorf("%q: got %s want %s", in, got.Code, want)
		}
	}
}
