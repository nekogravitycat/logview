package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nekogravitycat/logview/internal/apperr"
)

func TestValidName(t *testing.T) {
	for _, ok := range []string{"prod", "My setup 2", "a.b_c-d", "con2"} {
		if !ValidName(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "../x", "a/b", `a\b`, ".hidden", "-x", "x.", "x ", "CON", "nul.txt", "com1", "LPT9", strings.Repeat("a", 65), "a:b", "a\x00"} {
		if ValidName(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "ws")}
	m, err := DecodeJSON([]byte(`{"version":1,"tz":"utc","range":{"kind":"relative","minutes":15},"views":[{"host":"h","container":"c","width":null,"filter":{"offsetMs":-2.5,"include":[{"text":"a\"b","regex":true}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("prod", m); err != nil {
		t.Fatal(err)
	}
	raw, _ := s.Raw("prod")
	if !strings.Contains(string(raw), "no log content") {
		t.Errorf("header missing:\n%s", raw)
	}
	got, err := s.Get("prod")
	if err != nil {
		t.Fatal(err)
	}
	v := got["views"].([]map[string]any)[0]
	if v["host"] != "h" || v["filter"].(map[string]any)["offsetMs"] != -2.5 {
		t.Errorf("got %v", v)
	}
	if _, ok := v["width"]; ok {
		t.Error("null should be dropped")
	}
	list, _ := s.List()
	if len(list) != 1 || list[0].Name != "prod" {
		t.Errorf("list = %v", list)
	}
	if err := s.Rename("prod", "staging"); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("other", m); err != nil {
		t.Fatal(err)
	}
	var ae *apperr.Error
	if err := s.Rename("other", "staging"); !errors.As(err, &ae) || ae.Code != "workspace_exists" {
		t.Errorf("rename onto existing: %v", err)
	}
	if err := s.Delete("staging"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("staging"); !errors.As(err, &ae) || ae.Code != "workspace_not_found" {
		t.Errorf("get deleted: %v", err)
	}
	if err := s.Put("../evil", m); err == nil {
		t.Error("path traversal accepted")
	}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".ws-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

func TestValidate(t *testing.T) {
	for _, b := range []string{`{"views":[]}`, `{"version":2,"views":[]}`, `{"version":1}`, `[]`} {
		if _, err := DecodeJSON([]byte(b)); err == nil {
			t.Errorf("%s accepted", b)
		}
	}
	if _, err := DecodeTOML([]byte("version = 1\n[[views]]\nhost = \"h\"\n")); err != nil {
		t.Errorf("toml: %v", err)
	}
}
