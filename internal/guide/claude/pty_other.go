//go:build !unix

package claude

import (
	"os"
	"os/exec"

	"github.com/igorrius/rabbithole/internal/guide"
)

// runInTerminal runs an interactive command in the current terminal. Its output
// cannot be read here, so the user is asked for the token.
func runInTerminal(cmd *exec.Cmd, lio guide.LoginIO) ([]byte, int, error) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = lio.In, os.Stdout, os.Stderr
	return nil, 0, cmd.Run()
}
