//go:build unix

package runner

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup keeps a script's "kill 0" from signalling the test binary
// and whatever started it.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
