package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/igorrius/rabbithole/internal/console"
	"github.com/igorrius/rabbithole/internal/guide"
)

// prompt asks the user questions.
type prompt struct {
	in       *os.File
	out      io.Writer
	con      *console.Console // writes to out too
	terminal bool
	readLine func(ctx context.Context) (string, error)
	// readSecret shows a text and reads a line without showing it.
	readSecret func(ctx context.Context, text string) (string, error)
}

func newPrompt(in, out *os.File) *prompt {
	p := &prompt{in: in, out: out, con: console.ForFile(out), terminal: term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd()))}
	p.readSecret = p.secret
	p.readLine = interruptible(func() (string, error) {
		// Byte by byte: anything read too early would be missing for the next reader.
		var line []byte
		b := make([]byte, 1)
		for {
			n, err := in.Read(b)
			if n == 1 && b[0] == '\n' {
				return string(line), nil
			}
			if err != nil || n == 0 {
				return "", guide.ErrCancelled
			}
			line = append(line, b[0])
		}
	})
	return p
}

// interruptible makes a blocking read return when ctx ends. The read itself stays
// behind, which is fine because the program ends then.
func interruptible(read func() (string, error)) func(context.Context) (string, error) {
	type result struct {
		s   string
		err error
	}
	return func(ctx context.Context) (string, error) {
		c := make(chan result, 1)
		go func() {
			s, err := read()
			c <- result{s, err}
		}()
		select {
		case r := <-c:
			return r.s, r.err
		case <-ctx.Done():
			return "", guide.ErrCancelled
		}
	}
}

// choose shows numbered options and returns the index of the chosen one; Enter means the first.
func (p *prompt) choose(ctx context.Context, title string, options []string) (int, error) {
	fmt.Fprintln(p.out, title)
	for i, o := range options {
		fmt.Fprintf(p.out, "  %d) %s\n", i+1, o)
	}
	for {
		fmt.Fprintf(p.out, "Choose 1-%d [1]: ", len(options))
		line, err := p.readLine(ctx)
		if err != nil {
			fmt.Fprintln(p.out)
			return 0, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return 0, nil
		}
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
	}
}

// line asks for a line of text.
func (p *prompt) line(ctx context.Context, text string) (string, error) {
	fmt.Fprint(p.out, text)
	s, err := p.readLine(ctx)
	if err != nil {
		fmt.Fprintln(p.out)
	}
	return strings.TrimSpace(s), err
}

// secret reads a line without showing it.
func (p *prompt) secret(ctx context.Context, text string) (string, error) {
	if !p.terminal {
		return "", errors.New("a terminal is needed to enter a secret")
	}
	fmt.Fprint(p.out, text)
	fd := int(p.in.Fd())
	before, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("read the terminal: %w", err)
	}
	s, err := interruptible(func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})(ctx)
	fmt.Fprintln(p.out)
	if err != nil {
		_ = term.Restore(fd, before) // show what is typed again
		return "", guide.ErrCancelled
	}
	return s, nil
}
