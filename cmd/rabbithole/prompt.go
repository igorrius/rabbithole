package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/igorrius/rabbithole/internal/guide"
)

// prompt asks the user questions.
type prompt struct {
	in       *os.File
	out      io.Writer
	terminal bool
	readLine func() (string, error)
}

func newPrompt(in *os.File, out io.Writer) *prompt {
	p := &prompt{in: in, out: out, terminal: term.IsTerminal(int(in.Fd()))}
	p.readLine = func() (string, error) {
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
	}
	return p
}

// choose shows numbered options and returns the index of the chosen one; Enter means the first.
func (p *prompt) choose(title string, options []string) (int, error) {
	fmt.Fprintln(p.out, title)
	for i, o := range options {
		fmt.Fprintf(p.out, "  %d) %s\n", i+1, o)
	}
	for {
		fmt.Fprintf(p.out, "Choose 1-%d [1]: ", len(options))
		line, err := p.readLine()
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

// secret reads a line without showing it.
func (p *prompt) secret(text string) (string, error) {
	if !p.terminal {
		return "", errors.New("a terminal is needed to enter a secret")
	}
	fmt.Fprint(p.out, text)
	b, err := term.ReadPassword(int(p.in.Fd()))
	fmt.Fprintln(p.out)
	if err != nil {
		return "", guide.ErrCancelled
	}
	return string(b), nil
}
