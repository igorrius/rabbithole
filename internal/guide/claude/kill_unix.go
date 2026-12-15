//go:build unix

package claude

import (
	"os/exec"
	"syscall"
)

// killGroup makes cancelling cmd also stop the processes it has started.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
