package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nekogravitycat/logview/internal/clock"
	"github.com/nekogravitycat/logview/internal/config"
	"github.com/nekogravitycat/logview/internal/docker"
	"github.com/nekogravitycat/logview/internal/hosts"
	"github.com/nekogravitycat/logview/internal/runner"
	"github.com/nekogravitycat/logview/internal/runner/fake"
	"github.com/nekogravitycat/logview/internal/store"
)

const skew = 5 * time.Second

func newTestServer(f *fake.Runner) http.Handler {
	dc := docker.New(f)
	list := hosts.Build([]string{"web"}, nil)
	s := &Server{
		Cfg:    config.Default(),
		Docker: dc,
		Clock: clock.New(func(context.Context, string) (time.Time, error) {
			return time.Now().Add(skew), nil
		}),
		Hosts: func() []hosts.Host { return list },
		Port:  8765,
	}
	return s.Handler()
}

func do(h http.Handler, method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "127.0.0.1:8765"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGuard(t *testing.T) {
	h := newTestServer(&fake.Runner{})
	cases := []struct {
		hdr  map[string]string
		code int
	}{
		{nil, 200},
		{map[string]string{"Host": "localhost:8765"}, 200},
		{map[string]string{"Host": "evil.example:8765"}, 403},
		{map[string]string{"Host": "127.0.0.1:9999"}, 403},
		{map[string]string{"Origin": "http://127.0.0.1:8765"}, 200},
		{map[string]string{"Origin": "http://evil.example"}, 403},
		{map[string]string{"Origin": "null"}, 403},
		{map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{map[string]string{"Sec-Fetch-Site": "same-origin"}, 200},
	}
	for _, c := range cases {
		if w := do(h, "GET", "/api/hosts", "", c.hdr); w.Code != c.code {
			t.Errorf("%v: got %d want %d", c.hdr, w.Code, c.code)
		}
	}
	// Form posts cannot reach JSON endpoints.
	r := httptest.NewRequest("POST", "/api/query", strings.NewReader("a=b"))
	r.Host = "127.0.0.1:8765"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: %d", w.Code)
	}
}

func TestQueryAppliesClockOffset(t *testing.T) {
	var logsArgs []string
	f := &fake.Runner{Handler: func(_ runner.Target, c runner.Command) fake.Response {
		if c.Probe {
			return fake.Response{Out: []byte("/bin/grep\n/bin/tail\nline-buffered\n")}
		}
		switch c.Docker[0] {
		case "inspect":
			return fake.Response{Out: []byte(`{"Id":"x","Name":"/api","State":{"Status":"running"},"HostConfig":{"LogConfig":{"Type":"json-file"}}}`)}
		case "logs":
			logsArgs = c.Docker
			return fake.Response{Out: []byte("2026-11-10T00:00:10Z {\"level\":\"error\",\"msg\":\"x\"}\ncontinued\n")}
		}
		return fake.Response{}
	}}
	h := newTestServer(f)
	body := `{"host":"web","container":"api","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z"}`
	w := do(h, "POST", "/api/query", body, nil)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var res queryResponse
	json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Lines) != 2 || res.Lines[0].Level != "error" || !res.Lines[1].NoTS || res.Lines[1].T != res.Lines[0].T {
		t.Fatalf("lines = %+v", res.Lines)
	}
	want := time.Date(2026, 11, 10, 0, 0, 10, 0, time.UTC).Add(-skew).UnixMicro()
	if d := res.Lines[0].T - want; d < -200000 || d > 200000 {
		t.Errorf("corrected time off by %dus", d)
	}
	since, _ := time.Parse(time.RFC3339Nano, logsArgs[3])
	if d := since.Sub(time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)); d < skew-200*time.Millisecond || d > skew+200*time.Millisecond {
		t.Errorf("since not shifted into remote clock: %v", logsArgs)
	}
}

func TestQueryValidation(t *testing.T) {
	h := newTestServer(&fake.Runner{})
	bad := []string{
		`{"host":"web","container":"$(id)","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z"}`,
		`{"host":"nope","container":"api","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z"}`,
		`{"host":"web","container":"api","since":"2026-11-10T00:01:00Z","until":"2026-11-10T00:00:00Z"}`,
		`{"host":"web","container":"api","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z","pushdown":{"exclude":[{"text":"a\nb"}]}}`,
		`{"host":"web","container":"api","unknown":1}`,
	}
	for _, b := range bad {
		if w := do(h, "POST", "/api/query", b, nil); w.Code < 400 || w.Code >= 500 {
			t.Errorf("%s: status %d", b, w.Code)
		}
	}
}

func TestQueryMergesStackTraces(t *testing.T) {
	out := "2026-11-10T00:00:10.000Z Exception in thread main\n" +
		"2026-11-10T00:00:10.001Z \tat a.B.c(B.java:1)\n" +
		"2026-11-10T00:00:10.002Z Caused by: x\n" +
		"2026-11-10T00:00:10.003Z \t... 3 more\n" +
		"2026-11-10T00:00:12.000Z \tindented but late\n" +
		"2026-11-10T00:00:12.001Z next\n"
	f := &fake.Runner{Handler: func(_ runner.Target, c runner.Command) fake.Response {
		if c.Probe {
			return fake.Response{Out: []byte("/bin/grep\n/bin/tail\n")}
		}
		switch c.Docker[0] {
		case "inspect":
			return fake.Response{Out: []byte(`{"Id":"x","Name":"/api","State":{"Status":"running"},"HostConfig":{"LogConfig":{"Type":"json-file"}}}`)}
		case "logs":
			return fake.Response{Out: []byte(out)}
		}
		return fake.Response{}
	}}
	h := newTestServer(f)
	for _, tc := range []struct {
		extra string
		want  []int
	}{
		{"", []int{3, 0, 0}},
		{`,"multiline":false`, []int{0, 0, 0, 0, 0, 0}},
	} {
		body := `{"host":"web","container":"api","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z"` + tc.extra + `}`
		w := do(h, "POST", "/api/query", body, nil)
		var res queryResponse
		json.Unmarshal(w.Body.Bytes(), &res)
		var got []int
		for _, l := range res.Lines {
			got = append(got, l.N)
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%q: merged counts %v want %v", tc.extra, got, tc.want)
		}
	}
}

func TestQueryParseOverride(t *testing.T) {
	f := &fake.Runner{Handler: func(_ runner.Target, c runner.Command) fake.Response {
		if c.Probe {
			return fake.Response{}
		}
		switch c.Docker[0] {
		case "inspect":
			return fake.Response{Out: []byte(`{"Id":"x","Name":"/api","State":{"Status":"running"},"HostConfig":{"LogConfig":{"Type":"json-file"}}}`)}
		case "logs":
			return fake.Response{Out: []byte("2026-11-10T00:00:10Z {\"sev\":\"ERROR\",\"text\":\"boom\"}\n")}
		}
		return fake.Response{}
	}}
	h := newTestServer(f)
	body := `{"host":"web","container":"api","since":"2026-11-10T00:00:00Z","until":"2026-11-10T00:01:00Z","parse":{"levelKeys":["sev"],"messageKeys":["text"]}}`
	var res queryResponse
	json.Unmarshal(do(h, "POST", "/api/query", body, nil).Body.Bytes(), &res)
	if len(res.Lines) != 1 || res.Lines[0].Level != "error" || res.Lines[0].Msg != "boom" {
		t.Errorf("lines = %+v", res.Lines)
	}
}

func TestWorkspaceEndpoints(t *testing.T) {
	f := &fake.Runner{}
	dc := docker.New(f)
	list := hosts.Build(nil, nil)
	s := &Server{
		Cfg: config.Default(), Docker: dc, Port: 8765,
		Clock:      clock.New(func(context.Context, string) (time.Time, error) { return time.Now(), nil }),
		Hosts:      func() []hosts.Host { return list },
		Workspaces: &store.Store{Dir: t.TempDir()},
	}
	h := s.Handler()
	ws := `{"version":1,"views":[{"host":"local","container":"api"}]}`
	if w := do(h, "PUT", "/api/workspaces/prod", ws, nil); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	w := do(h, "GET", "/api/workspaces/prod?format=toml", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `container = "api"`) || !strings.Contains(w.Header().Get("Content-Disposition"), "prod.toml") {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	// Import the exported TOML under a new name.
	r := httptest.NewRequest("PUT", "/api/workspaces/copy", strings.NewReader(w.Body.String()))
	r.Host = "127.0.0.1:8765"
	r.Header.Set("Content-Type", "application/toml")
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, r)
	if w2.Code != 200 {
		t.Fatalf("import: %d %s", w2.Code, w2.Body)
	}
	if w := do(h, "POST", "/api/workspaces/copy/rename", `{"to":"prod"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("rename onto existing: %d", w.Code)
	}
	if w := do(h, "GET", "/api/workspaces", "", nil); !strings.Contains(w.Body.String(), `"copy"`) {
		t.Errorf("list: %s", w.Body)
	}
	if w := do(h, "PUT", "/api/workspaces/..%2Fx", ws, nil); w.Code != 400 {
		t.Errorf("traversal: %d", w.Code)
	}
	if w := do(h, "DELETE", "/api/workspaces/copy", "", nil); w.Code != 200 {
		t.Errorf("delete: %d", w.Code)
	}
}
