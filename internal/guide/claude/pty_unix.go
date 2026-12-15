//go:build unix

package claude

import (
	"bytes"
	"io"
	"os/exec"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/igorrius/rabbithole/internal/guide"
)

// runInTerminal runs an interactive command in a terminal of its own, passes
// keys and output through, and returns what it printed and how wide it was.
func runInTerminal(cmd *exec.Cmd, lio guide.LoginIO) ([]byte, int, error) {
	size := &pty.Winsize{Rows: 40, Cols: 120}
	if s, err := pty.GetsizeFull(lio.In); err == nil && s.Cols > 0 {
		size = s
	}
	ptmx, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = ptmx.Close() }()

	fd := int(lio.In.Fd())
	if old, err := term.MakeRaw(fd); err == nil { // Ctrl+C goes to the command
		defer func() { _ = term.Restore(fd, old) }()
	}
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		copyKeys(ptmx, fd, stop)
	}()

	var out bytes.Buffer
	_, _ = io.Copy(io.MultiWriter(&out, lio.Out), ptmx) // ends with an error when the command exits
	err = cmd.Wait()
	close(stop)
	<-stopped // later questions must get all the keys
	return out.Bytes(), int(size.Cols), err
}

// copyKeys forwards input until stop, without leaving a read behind.
func copyKeys(w io.Writer, fd int, stop <-chan struct{}) {
	buf := make([]byte, 256)
	for {
		select {
		case <-stop:
			return
		default:
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(fds, 100); err == unix.EINTR || (err == nil && n == 0) {
			continue
		} else if err != nil {
			return
		}
		n, err := unix.Read(fd, buf)
		if err == unix.EINTR || err == unix.EAGAIN {
			continue
		}
		if n <= 0 || err != nil {
			return
		}
		if _, err := w.Write(buf[:n]); err != nil {
			return
		}
	}
}
