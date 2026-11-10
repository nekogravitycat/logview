package parse

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func newParser() *Parser {
	return New(Options{
		LevelKeys:     []string{"level", "severity", "severityText", "lvl"},
		MessageKeys:   []string{"msg", "message", "body"},
		TimeKeys:      []string{"time", "ts"},
		StripPrefixes: []string{"attributes."},
		Priority:      []string{"request_id"},
		MaxBytes:      4096,
	})
}

func TestSplitTimestamp(t *testing.T) {
	ts, body, ok := SplitTimestamp([]byte("2026-11-10T11:19:40.961234567Z hello world"))
	if !ok || string(body) != "hello world" {
		t.Fatalf("ok=%v body=%q", ok, body)
	}
	if ts.UnixNano() != time.Date(2026, 11, 10, 11, 19, 40, 961234567, time.UTC).UnixNano() {
		t.Errorf("ts = %v", ts)
	}
	if _, _, ok := SplitTimestamp([]byte("Error response from daemon: x")); ok {
		t.Error("non-timestamp accepted")
	}
}

func TestJSON(t *testing.T) {
	l := newParser().Parse([]byte(`{"level":"WARNING","msg":"slow","time":"x","n":3,"attributes":{"user_id":"u1"},"request_id":"r1"}`))
	if l.Format != FormatJSON || l.Level != "warn" || l.Msg != "slow" || l.ST != "x" {
		t.Fatalf("%+v", l)
	}
	want := [][2]string{{"request_id", "r1"}, {"user_id", "u1"}, {"n", "3"}}
	if !reflect.DeepEqual(l.Fields, want) {
		t.Errorf("fields = %v", l.Fields)
	}
}

func TestPinoNumericLevel(t *testing.T) {
	l := newParser().Parse([]byte(`{"level":50,"msg":"boom"}`))
	if l.Level != "error" {
		t.Errorf("level = %q", l.Level)
	}
}

func TestLogfmt(t *testing.T) {
	l := newParser().Parse([]byte(`time=2026 level=error msg="db \"down\"" request_id=abc`))
	if l.Format != FormatLogfmt || l.Level != "error" || l.Msg != `db "down"` || l.ST != "2026" {
		t.Fatalf("%+v", l)
	}
	if !reflect.DeepEqual(l.Fields, [][2]string{{"request_id", "abc"}}) {
		t.Errorf("fields = %v", l.Fields)
	}
}

func TestTextNotLogfmt(t *testing.T) {
	l := newParser().Parse([]byte(`GET /a?x=1 200 took 3ms`))
	if l.Format != FormatText {
		t.Errorf("format = %s", l.Format)
	}
}

func TestTextLevels(t *testing.T) {
	cases := map[string]string{
		"2026/11/10 ERROR something failed": "error",
		"[warn] disk":                       "warn",
		"Info: started":                     "info",
		"there was no error here":           "",
		"plain":                             "",
		"\x1b[31mFATAL\x1b[0m crashed":      "fatal",
	}
	p := newParser()
	for in, want := range cases {
		if got := p.Parse([]byte(in)).Level; got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestTruncateAndInvalidUTF8(t *testing.T) {
	p := New(Options{MaxBytes: 64})
	l := p.Parse([]byte(strings.Repeat("é", 40)))
	if !l.Trunc || len(l.Raw) > 64 || strings.ContainsRune(l.Raw, '�') {
		t.Errorf("trunc=%v len=%d raw=%q", l.Trunc, len(l.Raw), l.Raw)
	}
	l = p.Parse([]byte{'a', 0xff, 'b'})
	if l.Raw != "a�b" {
		t.Errorf("raw = %q", l.Raw)
	}
}

func TestBrokenJSONStaysRaw(t *testing.T) {
	l := newParser().Parse([]byte(`{"level":"error", oops}`))
	if l.Format == FormatJSON || l.Raw != `{"level":"error", oops}` {
		t.Errorf("%+v", l)
	}
}

func TestMultiline(t *testing.T) {
	m, err := NewMultiline("", 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(100, 0)
	cases := []struct {
		body string
		dt   time.Duration
		want bool
	}{
		{"\tat com.x.Foo.bar(Foo.java:10)", 0, true},
		{"    File \"x.py\", line 3", 5 * time.Millisecond, true},
		{"Caused by: java.io.IOException", 0, true},
		{"... 12 more", 0, true},
		{"\tat late", 2 * time.Second, false},
		{"new line", 0, false},
		{"", 0, false},
		{"   ", 0, false},
	}
	for _, c := range cases {
		if got := m.Continues(base, base.Add(c.dt), true, []byte(c.body)); got != c.want {
			t.Errorf("%q dt=%v: got %v", c.body, c.dt, got)
		}
	}
	if _, err := NewMultiline("(", 0); err == nil {
		t.Error("bad regexp accepted")
	}
}
