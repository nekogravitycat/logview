// Package docker builds docker commands and parses their output. All
// execution goes through runner.Runner.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/runner"
)

var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)

// ValidName reports whether s is a legal container name or ID.
func ValidName(s string) bool { return containerName.MatchString(s) }

type Container struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Image          string    `json:"image"`
	State          string    `json:"state"`
	Status         string    `json:"status"`
	Created        time.Time `json:"created"`
	ComposeProject string    `json:"composeProject,omitempty"`
	ComposeService string    `json:"composeService,omitempty"`
}

type Client struct {
	R runner.Runner

	mu     sync.Mutex
	probes map[string]Tools
}

func New(r runner.Runner) *Client { return &Client{R: r, probes: map[string]Tools{}} }

type psRow struct {
	ID        string `json:"ID"`
	Names     string `json:"Names"`
	Image     string `json:"Image"`
	State     string `json:"State"`
	Status    string `json:"Status"`
	CreatedAt string `json:"CreatedAt"`
	Labels    string `json:"Labels"`
}

// ListContainers returns all containers, running ones first.
func (c *Client) ListContainers(ctx context.Context, t runner.Target) ([]Container, error) {
	out, err := c.R.Run(ctx, t, runner.Command{Docker: []string{"ps", "--all", "--no-trunc", "--format", "{{json .}}"}})
	if err != nil {
		return nil, apperr.Classify(err)
	}
	return ParsePS(out)
}

// ParsePS parses `docker ps --format '{{json .}}'` output.
func ParsePS(out []byte) ([]Container, error) {
	var list []Container
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var r psRow
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, apperr.New(http.StatusBadGateway, "docker_output", "Unexpected docker ps output: "+trim(string(line), 200))
		}
		ct := Container{ID: r.ID, Name: strings.Split(r.Names, ",")[0], Image: r.Image, State: r.State, Status: r.Status}
		ct.Created, _ = time.Parse("2006-01-02 15:04:05 -0700 MST", r.CreatedAt)
		for _, kv := range strings.Split(r.Labels, ",") {
			k, v, _ := strings.Cut(kv, "=")
			switch k {
			case "com.docker.compose.project":
				ct.ComposeProject = v
			case "com.docker.compose.service":
				ct.ComposeService = v
			}
		}
		list = append(list, ct)
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := list[i].State == "running", list[j].State == "running"
		if ri != rj {
			return ri
		}
		if ri {
			return list[i].Name < list[j].Name
		}
		return list[i].Created.After(list[j].Created)
	})
	return list, nil
}

type Inspect struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	Created   time.Time `json:"created"`
	LogDriver string    `json:"logDriver"`
}

// InspectContainer checks that a container exists and reads its log driver.
func (c *Client) InspectContainer(ctx context.Context, t runner.Target, name string) (Inspect, error) {
	if !ValidName(name) {
		return Inspect{}, apperr.BadRequest("Invalid container name.")
	}
	out, err := c.R.Run(ctx, t, runner.Command{Docker: []string{"inspect", "--type", "container", "--format", "{{json .}}", "--", name}})
	if err != nil {
		return Inspect{}, apperr.Classify(err)
	}
	var raw struct {
		ID      string    `json:"Id"`
		Name    string    `json:"Name"`
		Created time.Time `json:"Created"`
		State   struct {
			Status string `json:"Status"`
		} `json:"State"`
		HostConfig struct {
			LogConfig struct {
				Type string `json:"Type"`
			} `json:"LogConfig"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &raw); err != nil {
		return Inspect{}, apperr.New(http.StatusBadGateway, "docker_output", "Unexpected docker inspect output.")
	}
	return Inspect{ID: raw.ID, Name: strings.TrimPrefix(raw.Name, "/"), State: raw.State.Status, Created: raw.Created, LogDriver: raw.HostConfig.LogConfig.Type}, nil
}

// CheckLogDriver rejects drivers that can never be read.
func CheckLogDriver(driver string) error {
	if driver == "none" {
		return apperr.New(http.StatusUnprocessableEntity, "log_driver", "This container uses the \"none\" logging driver, so it has no readable logs.")
	}
	return nil
}

// DaemonTime asks the Docker daemon for its current time.
func (c *Client) DaemonTime(ctx context.Context, t runner.Target) (time.Time, error) {
	out, err := c.R.Run(ctx, t, runner.Command{Docker: []string{"info", "--format", "{{json .SystemTime}}"}})
	if err != nil {
		return time.Time{}, apperr.Classify(err)
	}
	var s string
	if err := json.Unmarshal(bytes.TrimSpace(out), &s); err != nil {
		return time.Time{}, fmt.Errorf("unexpected docker info output %q", trim(string(out), 100))
	}
	return time.Parse(time.RFC3339Nano, s)
}

// Tools records which filter tools a remote host has.
type Tools struct {
	Grep bool
	Tail bool
	// LineBuffered reports grep --line-buffered support, needed to push
	// filters down on a live stream without delay.
	LineBuffered bool
}

// HostTools probes (and caches) grep/tail availability on a remote host.
func (c *Client) HostTools(ctx context.Context, key string, t runner.Target) Tools {
	if t.Local {
		return Tools{}
	}
	c.mu.Lock()
	tools, ok := c.probes[key]
	c.mu.Unlock()
	if ok {
		return tools
	}
	out, err := c.R.Run(ctx, t, runner.Command{Probe: true})
	if err != nil {
		return Tools{}
	}
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "line-buffered":
			tools.LineBuffered = true
		case strings.HasSuffix(l, "/grep") || l == "grep":
			tools.Grep = true
		case strings.HasSuffix(l, "/tail") || l == "tail":
			tools.Tail = true
		}
	}
	c.mu.Lock()
	c.probes[key] = tools
	c.mu.Unlock()
	return tools
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// errFromDaemonLine detects a docker error printed instead of log lines.
func errFromDaemonLine(line string) error {
	if strings.HasPrefix(line, "Error response from daemon:") || strings.HasPrefix(line, "Error: ") || strings.HasPrefix(line, "error from daemon") {
		return apperr.Classify(&runner.ExecError{ExitCode: 1, Stderr: line})
	}
	return nil
}
