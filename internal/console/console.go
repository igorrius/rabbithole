// Package console tells the user what a command is doing right now.
package console

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const frameTime = 120 * time.Millisecond

var frames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

// Console writes to a terminal, or plain lines to anything else. One step can
// run at a time; messages printed meanwhile appear above it.
type Console struct {
	mu    sync.Mutex
	w     io.Writer
	live  bool
	width func() int
	step  *Step
}

// New returns a console; live means w is a terminal where a line can be redrawn.
func New(w io.Writer, live bool) *Console {
	return &Console{w: w, live: live, width: func() int { return 80 }}
}

// ForFile detects whether f is a terminal.
func ForFile(f *os.File) *Console {
	fi, err := f.Stat()
	return New(f, err == nil && fi.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb")
}

// Print writes a line.
func (c *Console) Print(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.line(fmt.Sprintf(format, args...))
}

// line writes s in place of the running step and draws the step again below it.
func (c *Console) line(s string) {
	if c.live {
		s = "\r\x1b[K" + s
	}
	fmt.Fprintln(c.w, s)
	if c.step != nil {
		c.step.draw()
	}
}

// Step is something that takes time.
type Step struct {
	c       *Console
	label   string
	detail  string
	started time.Time
	stop    chan struct{}
}

// Start announces a step, such as "Downloading v1.2.0". End it with Done or Fail.
func (c *Console) Start(label string) *Step {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &Step{c: c, label: label, started: time.Now(), stop: make(chan struct{})}
	if !c.live {
		c.line(label + "…")
		c.step = s
		return s
	}
	c.step = s
	s.draw()
	go func() {
		t := time.NewTicker(frameTime)
		defer t.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-t.C:
				c.mu.Lock()
				if c.step == s {
					s.draw()
				}
				c.mu.Unlock()
			}
		}
	}()
	return s
}

// Progress changes what is shown next to the label. Plain output leaves it out.
func (s *Step) Progress(format string, args ...any) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	s.detail = fmt.Sprintf(format, args...)
	if s.c.step == s {
		s.draw()
	}
}

func (s *Step) draw() {
	if !s.c.live {
		return
	}
	elapsed := time.Since(s.started)
	text := string(frames[int(elapsed/frameTime)%len(frames)]) + " " + s.label
	if s.detail != "" {
		text += ": " + s.detail
	}
	if elapsed >= time.Second {
		text += fmt.Sprintf(" · %ds", int(elapsed.Seconds()))
	}
	if r, max := []rune(text), s.c.width()-1; len(r) > max {
		text = string(r[:max-1]) + "…"
	}
	fmt.Fprint(s.c.w, "\r\x1b[K"+text)
}

// Done replaces the step with its result.
func (s *Step) Done(format string, args ...any) { s.end("✓ " + fmt.Sprintf(format, args...)) }

// Fail replaces the step with what went wrong. After Done it does nothing.
func (s *Step) Fail(format string, args ...any) { s.end("✗ " + fmt.Sprintf(format, args...)) }

func (s *Step) end(result string) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	if s.c.step != s {
		return
	}
	s.c.step = nil
	close(s.stop)
	s.c.line(result)
}

// Size formats a number of bytes.
func Size(n int64) string {
	if n < 1_000_000 {
		return fmt.Sprintf("%d KB", (n+999)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}
