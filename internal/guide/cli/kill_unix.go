//go:build unix

package cli

import (
	"os/exec"
	"syscall"
)

// KillGroup makes cancelling cmd also stop the processes it has started.
func KillGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
