//go:build !unix

package cli

import "os/exec"

// KillGroup does nothing here: cancelling stops the process itself.
func KillGroup(*exec.Cmd) {}
