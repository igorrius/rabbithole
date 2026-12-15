//go:build !unix

package claude

import (
	"os"
	"os/exec"

	"github.com/igorrius/rabbithole/internal/guide"
)

// terminalRun is what is known after an interactive command has ended.
type terminalRun struct {
	out         []byte
	width       int
	interrupted bool
}

// runInTerminal runs an interactive command in the current terminal. Its output
// cannot be read here, so the user is asked for the token.
func runInTerminal(cmd *exec.Cmd, lio guide.LoginIO) (terminalRun, error) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = lio.In, os.Stdout, os.Stderr
	return terminalRun{}, cmd.Run()
}
