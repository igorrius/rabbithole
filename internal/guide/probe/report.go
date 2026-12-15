// Package probe has what is needed to find out, with the real program, whether a
// CLI can be kept to reading code through rabbithole.
package probe

import (
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// State of a Check.
type State string

const (
	Passed  State = "passed"
	Failed  State = "FAILED"
	Unknown State = "not known" // nothing bad was seen, and nothing proves that all is well
	Info    State = "info"      // says nothing about whether the provider may be used
)

// Check is one thing that a probe has looked at.
type Check struct {
	Name   string
	State  State
	Detail string
}

// Report is what a probe has found. It has no keys, names, addresses or code of the person.
type Report struct {
	Program string
	Version string
	Checks  []Check
	// Clean takes everything private out of a text, see Cleaner.
	Clean func(string) string
}

// Verdict is the worst state of a check.
func (r *Report) Verdict() State {
	v := Passed
	for _, c := range r.Checks {
		if c.State == Failed || c.State == Unknown && v == Passed {
			v = c.State
		}
	}
	return v
}

// String writes the report as Markdown.
func (r *Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "### rabbithole probe of %s\n\n", r.Program)
	fmt.Fprintf(&b, "Result: **%s**. Version %s, %s/%s.\n\n", r.Verdict(), r.Version, runtime.GOOS, runtime.GOARCH)
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "- [%s] %s", c.State, c.Name)
		if c.Detail != "" {
			fmt.Fprintf(&b, ": %s", c.Detail)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Add adds a check.
func (r *Report) Add(s State, name, format string, args ...any) {
	r.Checks = append(r.Checks, Check{name, s, r.Clean(fmt.Sprintf(format, args...))})
}

// Must adds a check that passes or fails.
func (r *Report) Must(ok bool, name, format string, args ...any) {
	s := Failed
	if ok {
		s = Passed
	}
	r.Add(s, name, format, args...)
}

var (
	email     = regexp.MustCompile(`[\w.+-]+@[\w-]+(\.[\w-]+)+`)
	address   = regexp.MustCompile(`https?://[^\s"'<>)]+`)
	longWords = regexp.MustCompile(`[A-Za-z0-9_-]{32,}`)
	noise     = regexp.MustCompile(`\s+`)
)

const longestDetail = 400

// Cleaner returns a function that takes everything private out of a text. Addresses
// stay only if they are of one of the sites, or of GitHub.
func Cleaner(env, sites []string, secrets ...string) func(string) string {
	var pairs []string
	for _, s := range secrets {
		if s != "" {
			pairs = append(pairs, s, "(secret)")
		}
	}
	for _, names := range [][]string{{"HOME", "USERPROFILE"}, {"USER", "LOGNAME", "USERNAME"}} { // the home has the name in it
		for _, v := range env {
			name, value, _ := strings.Cut(v, "=")
			if slices.Contains(names, name) && len(value) > 2 {
				pairs = append(pairs, value, "~")
			}
		}
	}
	known := strings.NewReplacer(pairs...)
	return func(s string) string {
		s = email.ReplaceAllString(known.Replace(s), "(email)")
		s = address.ReplaceAllStringFunc(s, func(a string) string {
			u, err := url.Parse(a)
			if err != nil {
				return "(address)"
			}
			for _, site := range append(sites, "github.com") {
				if u.Hostname() == site || strings.HasSuffix(u.Hostname(), "."+site) {
					return a
				}
			}
			return "(address)" // perhaps of a company
		})
		s = strings.TrimSpace(noise.ReplaceAllString(longWords.ReplaceAllString(s, "…"), " "))
		if c := []rune(s); len(c) > longestDetail {
			s = string(c[:longestDetail]) + "…"
		}
		return s
	}
}
