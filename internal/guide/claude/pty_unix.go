//go:build unix

package claude

import (
	"bytes"
	"io"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/igorrius/rabbithole/internal/guide"
)

// tokenWidth is a terminal width at which a token fits on one line.
const tokenWidth = 130

// terminalRun is what is known after an interactive command has ended.
type terminalRun struct {
	out         []byte
	width       int
	interrupted bool // the user pressed Ctrl+C
}

// runInTerminal runs an interactive command in a terminal of its own and passes
// keys and output through.
func runInTerminal(cmd *exec.Cmd, lio guide.LoginIO) (terminalRun, error) {
	size := &pty.Winsize{Rows: 40, Cols: tokenWidth}
	if s, err := pty.GetsizeFull(lio.In); err == nil && s.Cols > 0 {
		size = s
		size.Cols = max(size.Cols, tokenWidth)
	}
	run := terminalRun{width: int(size.Cols)}
	ptmx, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return run, err
	}
	defer func() { _ = ptmx.Close() }()

	fd := int(lio.In.Fd())
	if old, err := term.MakeRaw(fd); err == nil { // Ctrl+C goes to the command
		defer func() { _ = term.Restore(fd, old) }()
	}
	stop := make(chan struct{})
	keys := make(chan bool, 1)
	go func() { keys <- copyKeys(ptmx, fd, stop) }()

	screen := &screen{w: lio.Out}
	drawn := make(chan struct{})
	go func() {
		defer close(drawn)
		_, _ = io.Copy(screen, ptmx) // ends with an error when the terminal closes
	}()

	// Wait for the command, not for the terminal: a browser it has started may
	// keep the terminal open for hours.
	err = cmd.Wait()
	select {
	case <-drawn:
	case <-time.After(300 * time.Millisecond):
	}
	run.out = screen.finish()
	close(stop)
	run.interrupted = <-keys // later questions must get all the keys
	return run, err
}

// screen passes output on and remembers it, until finish.
type screen struct {
	mu   sync.Mutex
	w    io.Writer
	buf  bytes.Buffer
	done bool
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return 0, io.ErrClosedPipe
	}
	s.buf.Write(p)
	return s.w.Write(p)
}

func (s *screen) finish() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	return s.buf.Bytes()
}

// copyKeys forwards input until stop, without leaving a read behind. It reports
// whether Ctrl+C was among the keys.
func copyKeys(w io.Writer, fd int, stop <-chan struct{}) (interrupted bool) {
	buf := make([]byte, 256)
	for {
		select {
		case <-stop:
			return interrupted
		default:
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(fds, 100); err == unix.EINTR || (err == nil && n == 0) {
			continue
		} else if err != nil {
			return interrupted
		}
		n, err := unix.Read(fd, buf)
		if err == unix.EINTR || err == unix.EAGAIN {
			continue
		}
		if n <= 0 || err != nil {
			return interrupted
		}
		interrupted = interrupted || slices.Contains(buf[:n], 3)
		if _, err := w.Write(buf[:n]); err != nil {
			return interrupted
		}
	}
}
