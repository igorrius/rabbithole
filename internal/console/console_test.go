package console

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPlainOutputIsOneLinePerFact(t *testing.T) {
	var b bytes.Buffer
	c := New(&b, false)
	s := c.Start("Downloading v1.2.0")
	s.Progress("1 of 4 MB")
	s.Progress("4 of 4 MB")
	s.Done("Downloaded v1.2.0")
	f := c.Start("Installing")
	f.Fail("Could not install")
	c.Print("bye")
	want := "Downloading v1.2.0…\n✓ Downloaded v1.2.0\nInstalling…\n✗ Could not install\nbye\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

// screen plays the terminal: \r\x1b[K starts the line over.
func screen(out string) string {
	var lines []string
	for l := range strings.SplitSeq(out, "\n") {
		lines = append(lines, l[strings.LastIndex(l, "\x1b[K")+len("\x1b[K"):])
	}
	return strings.Join(lines, "\n")
}

func TestTerminalRewritesTheLine(t *testing.T) {
	var b bytes.Buffer
	c := New(&b, true)
	c.width = func() int { return 40 }
	s := c.Start("Checking")
	s.Progress("3 of 9")
	mid := b.String()
	if last := mid[strings.LastIndex(mid, "\x1b[K"):]; !strings.Contains(last, "Checking") || !strings.Contains(last, "3 of 9") || strings.Contains(mid, "\n") {
		t.Errorf("progress line: %q", mid)
	}
	c.Print("a message meanwhile")
	s.Progress("%s", strings.Repeat("long ", 20))
	out := b.String()
	if last := out[strings.LastIndex(out, "\x1b[K")+3:]; len([]rune(last)) >= 40 {
		t.Errorf("a wrapped line cannot be rewritten: %q", last)
	}
	s.Done("Checked")
	if got := screen(b.String() + "\x1b[K"); got != "a message meanwhile\n✓ Checked\n" {
		t.Errorf("screen shows %q", got)
	}
}

func TestNothingIsDrawnAfterTheEnd(t *testing.T) {
	var b bytes.Buffer
	c := New(&b, true)
	s := c.Start("Working")
	s.Done("Done")
	s.Fail("late") // for example from a deferred cleanup
	s.Progress("late")
	n := b.Len()
	time.Sleep(3 * frameTime)
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.Len() != n || strings.Contains(b.String(), "late") {
		t.Errorf("drawn after the end: %q", b.String())
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{900: "1 KB", 340_000: "340 KB", 4_796_228: "4.8 MB"} {
		if got := Size(n); got != want {
			t.Errorf("Size(%d) = %q, want %q", n, got, want)
		}
	}
}
