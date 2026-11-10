package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMerge(t *testing.T) {
	dir := t.TempDir()
	low := write(t, dir, "low.toml", `
[limits]
max_lines_per_view = 100
query_timeout = "5s"
[hosts.a]
alias = "A"
group = "g1"
[correlation]
keys = ["x"]
`)
	high := write(t, dir, "high.toml", `
[limits]
max_lines_per_view = 200
[hosts.a]
group = "g2"
[hosts.b]
hidden = true
`)
	cfg, used, err := Load([]string{low, filepath.Join(dir, "missing.toml"), high}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(used) != 2 {
		t.Errorf("used = %v", used)
	}
	if cfg.Limits.MaxLinesPerView != 200 || cfg.Limits.QueryTimeout.Duration != 5*time.Second {
		t.Errorf("limits = %+v", cfg.Limits)
	}
	if cfg.Hosts["a"].Alias != "A" || cfg.Hosts["a"].Group != "g2" || !cfg.Hosts["b"].Hidden {
		t.Errorf("hosts = %+v", cfg.Hosts)
	}
	if cfg.Limits.MaxLineBytes != 64<<10 {
		t.Errorf("default lost: %d", cfg.Limits.MaxLineBytes)
	}
	if len(cfg.Correlation.Keys) != 1 {
		t.Errorf("correlation = %v", cfg.Correlation.Keys)
	}
}

func TestLoadUnknownKey(t *testing.T) {
	p := write(t, t.TempDir(), "c.toml", "[limits]\nmax_lines = 3\n")
	if _, _, err := Load([]string{p}, nil); err == nil {
		t.Error("unknown key should be rejected")
	}
}

func TestLoadRequiredMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope.toml")
	if _, _, err := Load([]string{p}, map[string]bool{p: true}); err == nil {
		t.Error("missing required file should fail")
	}
}

func TestSpecExample(t *testing.T) {
	p := write(t, t.TempDir(), "c.toml", `
[server]
port = 8765
open_browser = true
[limits]
max_lines_per_view = 20000
max_line_bytes = 65536
query_timeout = "60s"
[timeline]
gap_threshold = "1s"
timezone = "local"
[hosts."build-01"]
alias = "build"
group = "internal"
docker_cmd = "sudo docker"
[hosts."old-box"]
hidden = true
[hosts."adhoc"]
ssh = ["-p", "2222", "user@203.0.113.10"]
group = "temporary"
[parse]
level_keys   = ["level", "severity", "severityText", "lvl"]
message_keys = ["msg", "message", "body"]
strip_prefixes = ["attributes."]
[correlation]
keys = ["request_id", "trace_id", "user_id", "order_id"]
[[noise]]
label = "health check"
exclude = ["GET /healthz", "GET /ping"]
[[noise]]
label = "access log"
exclude = ["\"GET /static/"]
[[alias]]
name = "api"
match = { host = "*", container = "^(app-api|api-server)(-\\d+)?$" }
`)
	cfg, _, err := Load([]string{p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Noise) != 2 || cfg.Noise[1].Exclude[0] != `"GET /static/` {
		t.Errorf("noise = %+v", cfg.Noise)
	}
	if cfg.Hosts["adhoc"].SSH[1] != "2222" || cfg.Hosts["build-01"].DockerCmd != "sudo docker" {
		t.Errorf("hosts = %+v", cfg.Hosts)
	}
	if cfg.Alias[0].Match["container"] != `^(app-api|api-server)(-\d+)?$` {
		t.Errorf("alias = %+v", cfg.Alias)
	}
}
