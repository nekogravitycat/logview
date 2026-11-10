// Package apperr defines user-facing errors with stable codes.
package apperr

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/nekogravitycat/logview/internal/runner"
)

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	// Detail is the raw stderr excerpt, when useful for diagnosis.
	Detail string `json:"detail,omitempty"`
	Status int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func New(status int, code, msg string) *Error {
	return &Error{Code: code, Message: msg, Status: status}
}

func BadRequest(msg string) *Error { return New(http.StatusBadRequest, "invalid_argument", msg) }

// Classify converts runner and context errors into a user-facing error.
func Classify(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return New(http.StatusGatewayTimeout, "timeout", "The command timed out.")
	}
	if errors.Is(err, context.Canceled) {
		return New(499, "canceled", "The request was canceled.")
	}
	var ee *runner.ExecError
	if !errors.As(err, &ee) {
		return New(http.StatusInternalServerError, "internal", err.Error())
	}
	text := ee.Stderr
	detail := excerpt(text)
	lower := strings.ToLower(text)
	mk := func(code, msg, hint string) *Error {
		return &Error{Code: code, Message: msg, Hint: hint, Detail: detail, Status: http.StatusBadGateway}
	}
	if ee.Remote && ee.ExitCode == 255 {
		switch {
		case strings.Contains(lower, "host key verification failed"), strings.Contains(lower, "remote host identification has changed"):
			return mk("ssh_hostkey", "SSH host key verification failed.", "Connect once with plain `ssh` to accept or fix the host key in known_hosts.")
		case strings.Contains(lower, "permission denied"), strings.Contains(lower, "too many authentication failures"):
			return mk("ssh_auth", "SSH authentication failed.", "logview runs ssh with BatchMode=yes and never prompts. Load your key into ssh-agent or configure IdentityFile.")
		case strings.Contains(lower, "could not resolve hostname"):
			return mk("ssh_resolve", "Could not resolve the host name.", "Check HostName in ~/.ssh/config.")
		case strings.Contains(lower, "timed out"):
			return mk("ssh_timeout", "SSH connection timed out.", "")
		case strings.Contains(lower, "connection refused"):
			return mk("ssh_refused", "SSH connection refused.", "Is sshd running on that port?")
		case strings.Contains(lower, "no route to host"), strings.Contains(lower, "network is unreachable"):
			return mk("ssh_unreachable", "Host is unreachable.", "")
		}
		return mk("ssh_error", "SSH failed.", "")
	}
	switch {
	case strings.Contains(lower, "a password is required"), strings.Contains(lower, "a terminal is required"):
		return mk("docker_sudo", "sudo requires a password.", "Allow passwordless sudo for docker, or add the user to the docker group and set docker_cmd = \"docker\".")
	case strings.Contains(lower, "permission denied") && strings.Contains(lower, "docker"):
		return mk("docker_permission", "Permission denied while connecting to the Docker daemon.", "Add the user to the docker group, or set docker_cmd = \"sudo docker\" for this host in logview.toml.")
	case strings.Contains(lower, "cannot connect to the docker daemon"), strings.Contains(lower, "is the docker daemon running"), strings.Contains(lower, "error during connect"):
		return mk("docker_daemon", "The Docker daemon is not reachable.", "Make sure Docker is running on that machine.")
	case strings.Contains(lower, "no such container"), strings.Contains(lower, "no such object"):
		return &Error{Code: "container_not_found", Message: "The container no longer exists.", Detail: detail, Status: http.StatusNotFound}
	case strings.Contains(lower, "does not support reading"):
		return mk("log_driver", "This container's logging driver does not support reading logs.", "")
	case ee.ExitCode == 127, strings.Contains(lower, "command not found"), strings.Contains(lower, "docker: not found"), strings.Contains(lower, "executable file not found"):
		return mk("docker_not_found", "The docker command was not found.", "Install the Docker CLI there, or set docker_cmd for this host in logview.toml.")
	}
	return mk("command_failed", "The command failed.", "")
}

func excerpt(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 1000 {
		s = s[:1000] + "…"
	}
	return s
}
