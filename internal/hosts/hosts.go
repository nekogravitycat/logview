// Package hosts builds the machine list from ~/.ssh/config and the logview
// configuration.
package hosts

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nekogravitycat/logview/internal/config"
	"github.com/nekogravitycat/logview/internal/runner"
)

// LocalID is the reserved identifier of this machine.
const LocalID = "local"

type Host struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Group  string `json:"group,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	Local  bool   `json:"local,omitempty"`
	// Source is "local", "ssh_config" or "config".
	Source string `json:"source"`

	order  int
	index  int
	Target runner.Target `json:"-"`
}

// ParseSSHConfig returns concrete Host aliases in file order. Patterns
// containing *, ? or ! are skipped. Include directives are followed,
// resolving relative paths against sshDir.
func ParseSSHConfig(r io.Reader, sshDir string) []string {
	seen := map[string]bool{}
	var out []string
	parseInto(r, sshDir, seen, &out, 0)
	return out
}

func parseInto(r io.Reader, sshDir string, seen map[string]bool, out *[]string, depth int) {
	if depth > 8 {
		return
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		key, args := splitDirective(sc.Text())
		switch strings.ToLower(key) {
		case "host":
			for _, a := range args {
				if a == "" || strings.ContainsAny(a, "*?!") || seen[a] {
					continue
				}
				seen[a] = true
				*out = append(*out, a)
			}
		case "include":
			for _, pat := range args {
				pat = expandHome(pat)
				if !filepath.IsAbs(pat) {
					pat = filepath.Join(sshDir, pat)
				}
				matches, _ := filepath.Glob(pat)
				sort.Strings(matches)
				for _, m := range matches {
					if f, err := os.Open(m); err == nil {
						parseInto(f, sshDir, seen, out, depth+1)
						f.Close()
					}
				}
			}
		}
	}
}

// splitDirective splits "Key value value" or "Key=value", honouring
// double-quoted arguments and # comments.
func splitDirective(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return line, nil
	}
	key := line[:i]
	rest := strings.TrimLeft(line[i:], " \t")
	rest = strings.TrimPrefix(rest, "=")
	var args []string
	var cur strings.Builder
	inQuote, have := false, false
	for _, r := range rest {
		switch {
		case r == '"':
			inQuote = !inQuote
			have = true
		case (r == ' ' || r == '\t') && !inQuote:
			if have {
				args = append(args, cur.String())
				cur.Reset()
				have = false
			}
		case r == '#' && !inQuote && !have:
			return key, args
		default:
			cur.WriteRune(r)
			have = true
		}
	}
	if have {
		args = append(args, cur.String())
	}
	return key, args
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

// Build merges ssh config aliases with config overrides. Hidden hosts are
// included and flagged; callers decide whether to show them.
func Build(aliases []string, cfg map[string]config.Host) []Host {
	var list []Host
	lc := cfg[LocalID]
	list = append(list, Host{
		ID: LocalID, Label: orDefault(lc.Alias, "local"), Group: lc.Group, Local: true,
		Source: "local", order: lc.Order, index: -1,
		Target: runner.Target{Local: true, DockerCmd: strings.Fields(lc.DockerCmd)},
	})
	known := map[string]bool{LocalID: true}
	for i, a := range aliases {
		if known[a] {
			continue
		}
		known[a] = true
		hc := cfg[a]
		list = append(list, Host{
			ID: a, Label: orDefault(hc.Alias, a), Group: hc.Group, Hidden: hc.Hidden,
			Source: "ssh_config", order: hc.Order, index: i,
			Target: runner.Target{Alias: a, SSHArgs: hc.SSH, DockerCmd: strings.Fields(hc.DockerCmd)},
		})
	}
	var extra []string
	for id, hc := range cfg {
		if !known[id] && len(hc.SSH) > 0 {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for i, id := range extra {
		hc := cfg[id]
		list = append(list, Host{
			ID: id, Label: orDefault(hc.Alias, id), Group: hc.Group, Hidden: hc.Hidden,
			Source: "config", order: hc.Order, index: len(aliases) + i,
			Target: runner.Target{SSHArgs: hc.SSH, DockerCmd: strings.Fields(hc.DockerCmd)},
		})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return list[i].index < list[j].index
	})
	return list
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Load reads ~/.ssh/config (if present) and builds the host list.
func Load(cfg map[string]config.Host) []Host {
	home, err := os.UserHomeDir()
	if err != nil {
		return Build(nil, cfg)
	}
	sshDir := filepath.Join(home, ".ssh")
	f, err := os.Open(filepath.Join(sshDir, "config"))
	if err != nil {
		return Build(nil, cfg)
	}
	defer f.Close()
	return Build(ParseSSHConfig(f, sshDir), cfg)
}
