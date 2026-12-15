//go:build !unix

package claude

import "os/exec"

// killGroup does nothing here: cancelling stops the process itself.
func killGroup(*exec.Cmd) {}
