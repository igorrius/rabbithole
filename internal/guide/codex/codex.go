// Package codex gives access to models of OpenAI through the Codex CLI.
package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

// Ways to sign in.
const (
	MethodSignedIn = "signed-in"
	MethodKey      = "key"
)

const (
	program = "Codex"
	getIt   = "Get Codex from https://developers.openai.com/codex/cli"
	setUp   = "rabbithole init --provider codex"
)

// Codex implements guide.Provider.
type Codex struct {
	binary  string
	timeout time.Duration // for everything but a question
	environ func() []string

	// Only for Probe.
	config  string       // more of config.toml, before the tables
	foreign func(string) // told what is not ours, instead of stopping the CLI
}

var _ guide.Provider = (*Codex)(nil)

// New returns the provider; an empty binary means codex from PATH.
func New(binary string) *Codex {
	if binary == "" {
		binary = "codex"
	}
	return &Codex{binary: binary, timeout: 20 * time.Second, environ: os.Environ}
}

func (*Codex) ID() string   { return "codex" }
func (*Codex) Name() string { return program }

// URLExample is empty: the CLI knows where to go.
func (*Codex) URLExample() string { return "" }

func (*Codex) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodSignedIn, Description: "The account codex is signed in to now, such as a ChatGPT subscription"},
		{ID: MethodKey, Description: "A key of the OpenAI API, paid for by use", Terminal: true},
	}
}

// Models implements guide.Provider.
func (c *Codex) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	s, err := c.start(ctx, a, nil)
	if err != nil {
		return nil, fmt.Errorf("list the models of Codex: %w", err)
	}
	defer s.close()
	kind, err := s.account()
	if err != nil {
		return nil, fmt.Errorf("list the models of Codex: %w", err)
	}
	if kind == "" {
		return nil, guide.ErrSignedOut
	}
	var models []guide.Model
	for cursor, page := any(nil), 0; page < 20; page++ {
		var r struct {
			Data []struct {
				Model       string `json:"model"`
				DisplayName string `json:"displayName"`
				Hidden      bool   `json:"hidden"`
			} `json:"data"`
			NextCursor string `json:"nextCursor"`
		}
		if err := s.call("model/list", map[string]any{"cursor": cursor}, &r); err != nil {
			return nil, fmt.Errorf("list the models of Codex: %w", err)
		}
		for _, m := range r.Data {
			if m.Hidden || !guide.ValidModel(m.Model) {
				continue
			}
			name := m.DisplayName
			if name == "" {
				name = m.Model
			}
			models = append(models, guide.Model{ID: m.Model, Name: name, Subscription: kind == "chatgpt"})
		}
		if r.NextCursor == "" {
			break
		}
		cursor = r.NextCursor
	}
	if len(models) == 0 {
		return nil, errors.New("Codex lists no models") //nolint:staticcheck // begins with a name
	}
	return models, nil
}

// account is the kind of account the CLI is signed in to; empty: none.
func (s *server) account() (string, error) {
	var r struct {
		Account *struct {
			Type string `json:"type"`
		} `json:"account"`
	}
	if err := s.call("account/read", nil, &r); err != nil {
		return "", err
	}
	if r.Account == nil {
		return "", nil
	}
	return r.Account.Type, nil
}

var version = regexp.MustCompile(`\d+(\.\d+)+\S*`)

// Status checks the CLI and the sign-in, without spending anything on a model.
func (c *Codex) Status(ctx context.Context, a guide.Access) guide.Status {
	st := guide.Status{Program: program}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	unknown := func(err error) guide.Status {
		st.Problem, st.Detail = guide.ProblemUnknown, "Could not ask Codex: "+err.Error()
		return st
	}
	b, err := c.newBox(guide.Access{Method: MethodKey}, nil)
	if err != nil {
		return unknown(err)
	}
	defer b.remove()
	out, err := b.command(ctx, c.binary, "--version").Output()
	if notInstalled(err) {
		st.Problem, st.Detail, st.Fix = guide.ProblemNotInstalled, program+" is not installed. "+getIt, setUp
		return st
	}
	if err != nil {
		return unknown(err)
	}
	st.Version = version.FindString(string(out))
	if a.Method == MethodKey {
		if a.Secret == "" {
			st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "There is no saved key", setUp
		}
		return st
	}
	s, err := c.start(ctx, a, nil)
	if err != nil {
		return unknown(err)
	}
	defer s.close()
	kind, err := s.account()
	if err != nil {
		return unknown(err)
	}
	if kind == "" {
		st.Problem, st.Fix = guide.ProblemSignedOut, "codex login"
		st.Detail = program + " is signed out, or keeps its sign-in in the keyring, where rabbithole cannot use it"
	}
	return st
}

// Login implements guide.Provider.
func (c *Codex) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	switch a.Method {
	case MethodSignedIn:
		st := c.Status(ctx, guide.Access{Method: a.Method})
		if st.Problem == guide.ProblemSignedOut {
			return "", errors.New(st.Detail + "; run `codex login` first")
		}
		if !st.Ready() {
			return "", errors.New(st.Detail)
		}
		return "", nil
	case MethodKey:
		key, err := lio.ReadSecret("Paste a key from https://platform.openai.com/api-keys (it stays hidden), or press Enter to cancel: ")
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

func notInstalled(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}
