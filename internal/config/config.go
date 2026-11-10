// Package config loads and merges logview.toml files.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"

	"github.com/BurntSushi/toml"
)

// Duration is a time.Duration written as a string like "60s" in TOML and JSON.
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

type Config struct {
	Server      Server          `toml:"server" json:"-"`
	Limits      Limits          `toml:"limits" json:"limits"`
	Timeline    Timeline        `toml:"timeline" json:"timeline"`
	Hosts       map[string]Host `toml:"hosts" json:"-"`
	Parse       Parse           `toml:"parse" json:"parse"`
	Correlation Correlation     `toml:"correlation" json:"correlation"`
	Noise       []Noise         `toml:"noise" json:"noise"`
	Alias       []Alias         `toml:"alias" json:"alias"`
}

type Server struct {
	Listen      string `toml:"listen"`
	Port        int    `toml:"port"`
	OpenBrowser bool   `toml:"open_browser"`
	// AllowedHosts lists extra Host header values accepted when listening
	// on a non-loopback address.
	AllowedHosts []string `toml:"allowed_hosts"`
}

type Limits struct {
	MaxLinesPerView int      `toml:"max_lines_per_view" json:"maxLinesPerView"`
	MaxLineBytes    int      `toml:"max_line_bytes" json:"maxLineBytes"`
	QueryTimeout    Duration `toml:"query_timeout" json:"queryTimeout"`
	LiveBufferLines int      `toml:"live_buffer_lines" json:"liveBufferLines"`
}

type Timeline struct {
	GapThreshold Duration `toml:"gap_threshold" json:"gapThreshold"`
	Timezone     string   `toml:"timezone" json:"timezone"`
}

type Host struct {
	Alias     string   `toml:"alias"`
	Group     string   `toml:"group"`
	Order     int      `toml:"order"`
	Hidden    bool     `toml:"hidden"`
	DockerCmd string   `toml:"docker_cmd"`
	SSH       []string `toml:"ssh"`
}

type Parse struct {
	LevelKeys     []string `toml:"level_keys" json:"levelKeys"`
	MessageKeys   []string `toml:"message_keys" json:"messageKeys"`
	TimeKeys      []string `toml:"time_keys" json:"timeKeys"`
	StripPrefixes []string `toml:"strip_prefixes" json:"stripPrefixes"`
	// Multiline merges continuation lines (stack traces) into the line
	// before them.
	Multiline bool `toml:"multiline" json:"multiline"`
	// MultilineContinuation is a Go regexp; a matching line is a
	// continuation. Empty uses the built-in rule.
	MultilineContinuation string `toml:"multiline_continuation" json:"multilineContinuation"`
	// MultilineWindow is the largest engine-time gap between a line and its continuation.
	MultilineWindow Duration `toml:"multiline_window" json:"multilineWindow"`
}

type Correlation struct {
	Keys []string `toml:"keys" json:"keys"`
}

type Noise struct {
	Label   string   `toml:"label" json:"label"`
	Exclude []string `toml:"exclude" json:"exclude"`
}

type Alias struct {
	Name  string            `toml:"name" json:"name"`
	Match map[string]string `toml:"match" json:"match"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Server: Server{Listen: "127.0.0.1", Port: 8765, OpenBrowser: true},
		Limits: Limits{
			MaxLinesPerView: 20000,
			MaxLineBytes:    64 << 10,
			QueryTimeout:    Duration{60 * time.Second},
			LiveBufferLines: 50000,
		},
		Timeline: Timeline{GapThreshold: Duration{time.Second}, Timezone: "local"},
		Parse: Parse{
			LevelKeys:       []string{"level", "severity", "severityText", "lvl"},
			MessageKeys:     []string{"msg", "message", "body"},
			TimeKeys:        []string{"time", "ts", "timestamp", "@timestamp", "t"},
			Multiline:       true,
			MultilineWindow: Duration{100 * time.Millisecond},
		},
	}
}

// Sources returns candidate config files from lowest to highest priority.
func Sources(flagPath string) []string {
	var paths []string
	if dir := userConfigDir(); dir != "" {
		paths = append(paths, filepath.Join(dir, "logview", "config.toml"))
	}
	paths = append(paths, "logview.toml")
	if p := os.Getenv("LOGVIEW_CONFIG"); p != "" {
		paths = append(paths, p)
	}
	if flagPath != "" {
		paths = append(paths, flagPath)
	}
	return paths
}

// UserDir is the per-user logview directory.
func UserDir() string {
	if dir := userConfigDir(); dir != "" {
		return filepath.Join(dir, "logview")
	}
	return ""
}

func userConfigDir() string {
	if runtime.GOOS == "windows" {
		return os.Getenv("APPDATA")
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return x
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".config")
	}
	return ""
}

// Load merges the existing files among paths key by key, later files
// overriding earlier ones. Missing files are skipped, except required ones.
func Load(paths []string, required map[string]bool) (Config, []string, error) {
	merged := map[string]any{}
	var used []string
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && !required[p] {
				continue
			}
			return Config{}, nil, fmt.Errorf("config %s: %w", p, err)
		}
		var m map[string]any
		if _, err := toml.Decode(string(b), &m); err != nil {
			return Config{}, nil, fmt.Errorf("config %s: %w", p, err)
		}
		deepMerge(merged, m)
		used = append(used, p)
	}
	cfg := Default()
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(merged); err != nil {
		return Config{}, nil, err
	}
	md, err := toml.Decode(buf.String(), &cfg)
	if err != nil {
		return Config{}, nil, err
	}
	if und := md.Undecoded(); len(und) > 0 {
		return Config{}, nil, fmt.Errorf("config: unknown key %q", und[0].String())
	}
	return cfg, used, cfg.validate()
}

func (c *Config) validate() error {
	if c.Limits.MaxLinesPerView <= 0 {
		return errors.New("config: limits.max_lines_per_view must be positive")
	}
	if c.Limits.MaxLineBytes < 256 {
		return errors.New("config: limits.max_line_bytes must be at least 256")
	}
	if c.Timeline.Timezone != "local" && c.Timeline.Timezone != "utc" {
		return errors.New(`config: timeline.timezone must be "local" or "utc"`)
	}
	if c.Parse.MultilineContinuation != "" {
		if _, err := regexp.Compile(c.Parse.MultilineContinuation); err != nil {
			return fmt.Errorf("config: parse.multiline_continuation: %w", err)
		}
	}
	if c.Server.Port < 0 || c.Server.Port > 65535 {
		return errors.New("config: server.port out of range")
	}
	return nil
}

// deepMerge copies src into dst; tables merge recursively, other values
// (including arrays) replace.
func deepMerge(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				deepMerge(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}
