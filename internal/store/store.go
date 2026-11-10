// Package store keeps named workspaces as TOML files, one per workspace.
// Workspaces hold references and conditions only, never log content.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/nekogravitycat/logview/internal/apperr"
)

const (
	ext     = ".toml"
	maxSize = 1 << 20
)

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.\-]{0,63}$`)

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

// ValidName reports whether name is safe to use as a file name on every
// platform: no separators, no leading dot, no Windows device names.
func ValidName(name string) bool {
	if !nameRE.MatchString(name) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	base := strings.ToLower(strings.SplitN(name, ".", 2)[0])
	if reserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '0' && base[3] <= '9') {
		return false
	}
	return true
}

type Store struct {
	Dir string
}

type Meta struct {
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"`
}

func errName() error {
	return apperr.BadRequest("Workspace names use letters, digits, space, '.', '_' or '-' (max 64) and start with a letter or digit.")
}

func errNotFound(name string) error {
	return apperr.New(http.StatusNotFound, "workspace_not_found", fmt.Sprintf("Workspace %q does not exist.", name))
}

func (s *Store) path(name string) (string, error) {
	if s.Dir == "" {
		return "", apperr.New(http.StatusServiceUnavailable, "no_config_dir", "No user configuration directory is available for workspaces.")
	}
	if !ValidName(name) {
		return "", errName()
	}
	return filepath.Join(s.Dir, name+ext), nil
}

// List returns workspaces sorted by name.
func (s *Store) List() ([]Meta, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Meta{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Meta{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ext)
		if !ok || e.IsDir() || !ValidName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Meta{Name: name, Updated: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Raw returns the TOML file content.
func (s *Store) Raw(name string) ([]byte, error) {
	p, err := s.path(name)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotFound(name)
	}
	return b, err
}

// Get decodes a workspace.
func (s *Store) Get(name string) (map[string]any, error) {
	b, err := s.Raw(name)
	if err != nil {
		return nil, err
	}
	return DecodeTOML(b)
}

// DecodeTOML parses and validates workspace TOML.
func DecodeTOML(b []byte) (map[string]any, error) {
	if len(b) > maxSize {
		return nil, apperr.BadRequest("Workspace file is too large.")
	}
	var m map[string]any
	if _, err := toml.Decode(string(b), &m); err != nil {
		return nil, apperr.BadRequest("Invalid workspace TOML: " + err.Error())
	}
	return m, validate(m)
}

// DecodeJSON parses and validates a workspace sent as JSON.
func DecodeJSON(b []byte) (map[string]any, error) {
	if len(b) > maxSize {
		return nil, apperr.BadRequest("Workspace is too large.")
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, apperr.BadRequest("Invalid workspace JSON: " + err.Error())
	}
	m = normalize(m).(map[string]any)
	return m, validate(m)
}

func validate(m map[string]any) error {
	if m == nil {
		return apperr.BadRequest("Workspace must be an object.")
	}
	if v, ok := m["version"]; !ok || fmt.Sprint(v) != "1" {
		return apperr.BadRequest("Unsupported workspace version; expected version = 1.")
	}
	views, ok := m["views"].([]any)
	if !ok {
		if _, isMaps := m["views"].([]map[string]any); !isMaps {
			return apperr.BadRequest("Workspace needs a views list.")
		}
	} else if len(views) > 200 {
		return apperr.BadRequest("Too many views.")
	}
	return nil
}

// normalize drops JSON nulls (TOML has none) and converts json.Number.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if e == nil {
				delete(x, k)
				continue
			}
			x[k] = normalize(e)
		}
		return x
	case []any:
		out := x[:0]
		for _, e := range x {
			if e != nil {
				out = append(out, normalize(e))
			}
		}
		return out
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return f
	}
	return v
}

// Put writes a workspace atomically.
func (s *Store) Put(name string, m map[string]any) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if err := validate(m); err != nil {
		return err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# logview workspace %q\n# References and filter conditions only; no log content.\n\n", name)
	if err := toml.NewEncoder(&buf).Encode(m); err != nil {
		return apperr.BadRequest("Workspace cannot be stored as TOML: " + err.Error())
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".ws-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (s *Store) Delete(name string) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); errors.Is(err, fs.ErrNotExist) {
		return errNotFound(name)
	} else {
		return err
	}
}

// Rename moves a workspace; it fails if the target exists.
func (s *Store) Rename(from, to string) error {
	src, err := s.path(from)
	if err != nil {
		return err
	}
	dst, err := s.path(to)
	if err != nil {
		return err
	}
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return errNotFound(from)
	}
	if !strings.EqualFold(from, to) {
		if _, err := os.Stat(dst); err == nil {
			return apperr.New(http.StatusConflict, "workspace_exists", fmt.Sprintf("Workspace %q already exists.", to))
		}
	}
	return os.Rename(src, dst)
}
