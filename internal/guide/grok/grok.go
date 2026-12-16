// Package grok gives access to models through the Grok Build CLI, once Cursor's.
package grok

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

// Ways to sign in.
const (
	MethodAccount = "account" // not "current": that is how scripts ask for Claude
	MethodKey     = "key"
)

const (
	program = "Grok Build"
	getIt   = "Get Grok Build from https://x.ai/cli"
	setUp   = "rabbithole init --provider grok"
)

// Grok implements guide.Provider.
type Grok struct {
	binary  string
	timeout time.Duration // for status commands
	environ func() []string

	// Only for Probe.
	config  string       // more of config.toml
	foreign func(string) // told what is not ours, instead of stopping the CLI
}

var (
	_ guide.Provider = (*Grok)(nil)
	_ guide.Proven   = (*Grok)(nil)
)

// New returns the provider; an empty binary means grok from PATH.
func New(binary string) *Grok {
	if binary == "" {
		binary = "grok"
	}
	return &Grok{binary: binary, timeout: 10 * time.Second, environ: os.Environ}
}

// Proven implements guide.Proven.
func (*Grok) Proven() {}

func (*Grok) ID() string   { return "grok" }
func (*Grok) Name() string { return program }

// URLExample is empty: the CLI knows where to go.
func (*Grok) URLExample() string { return "" }

func (*Grok) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodAccount, Description: "The account grok is signed in to now"},
		{ID: MethodKey, Description: "A key of the xAI API, paid for by use", Terminal: true},
	}
}

var modelLine = regexp.MustCompile(`^\s+[*-] (\S+)(?: \(default\))?\s*$`)

// Models asks the CLI. It has no output for programs, only a list for people.
func (g *Grok) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	out, err := g.short(ctx, a, "models")
	if saysSignedOut(out) {
		return nil, guide.ErrSignedOut
	}
	if err != nil {
		return nil, fmt.Errorf("grok models: %w", err)
	}
	var models []guide.Model
	for s := bufio.NewScanner(strings.NewReader(out)); s.Scan(); {
		if m := modelLine.FindStringSubmatch(s.Text()); m != nil && guide.ValidModel(m[1]) {
			models = append(models, guide.Model{ID: m[1], Name: m[1]})
		}
	}
	if len(models) == 0 {
		return nil, errors.New("grok models lists no models")
	}
	return models, nil
}

func saysSignedOut(models string) bool { return strings.Contains(models, "You are not authenticated") }

// signInText are the beginnings of what `grok models` says about a sign-in.
var signInText = regexp.MustCompile(`You are (logged in|using|authenticated)|is using its own API key`)

var version = regexp.MustCompile(`\d+(\.\d+)+\S*`)

// Status checks the CLI and the sign-in, without spending anything on a model.
func (g *Grok) Status(ctx context.Context, a guide.Access) guide.Status {
	st := guide.Status{Program: program}
	out, err := g.short(ctx, a, "--version")
	if notInstalled(err) {
		st.Problem, st.Detail, st.Fix = guide.ProblemNotInstalled, program+" is not installed. "+getIt, setUp
		return st
	}
	if err != nil {
		st.Problem, st.Detail = guide.ProblemUnknown, fmt.Sprintf("grok --version failed: %v", err)
		return st
	}
	st.Version = version.FindString(out)
	switch a.Method {
	case MethodKey:
		if a.Secret == "" {
			st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "There is no saved key", setUp
		}
	case MethodAccount:
		out, err = g.short(ctx, a, "models")
		switch {
		case saysSignedOut(out):
			st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, program+" is signed out", "grok login"
		case !signInText.MatchString(out):
			st.Problem, st.Detail = guide.ProblemUnknown, "Could not read the sign-in status of "+program
			if err != nil {
				st.Detail += ": " + err.Error()
			}
		}
	}
	return st
}

// Login implements guide.Provider. Whether a key works shows only when it is
// used: the documentation does not promise that listing models needs a good one.
func (g *Grok) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	switch a.Method {
	case MethodAccount:
		st := g.Status(ctx, guide.Access{Method: a.Method})
		if st.Problem == guide.ProblemSignedOut {
			return "", errors.New(program + " is signed out; run `grok login` first")
		}
		if !st.Ready() {
			return "", errors.New(st.Detail)
		}
		return "", nil
	case MethodKey:
		key, err := lio.ReadSecret("Paste a key from https://console.x.ai (it stays hidden), or press Enter to cancel: ")
		if err != nil {
			return "", err
		}
		if key = strings.TrimSpace(key); key == "" {
			return "", guide.ErrCancelled
		}
		return key, nil
	}
	return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
}

// short runs a command of the CLI that asks no model and returns its standard output.
func (g *Grok) short(ctx context.Context, a guide.Access, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	b, err := g.newBox(a, nil)
	if err != nil {
		return "", err
	}
	defer b.remove()
	out, err := b.command(ctx, g.binary, args...).Output()
	if ctx.Err() != nil {
		return string(out), ctx.Err()
	}
	return string(out), err
}

func notInstalled(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}

// authFile is where the CLI keeps the sign-in of the user.
func authFile(env map[string]string) string {
	if p := env["GROK_AUTH_PATH"]; p != "" {
		return p
	}
	home := env["GROK_HOME"]
	if home == "" {
		user := env["HOME"]
		if user == "" {
			user = env["USERPROFILE"]
		}
		home = filepath.Join(user, ".grok")
	}
	return filepath.Join(home, "auth.json")
}
