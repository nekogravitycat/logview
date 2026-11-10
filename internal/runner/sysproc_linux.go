package runner

import (
	"os/exec"
	"syscall"
)

// setSysProcAttr makes the kernel kill the child if logview dies.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
