// Package copilot gives access to models of GitHub Copilot through its CLI.
package copilot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

// Ways to sign in. Their names differ from those of other providers, so that
// `rabbithole init --auth` finds the provider.
const (
	MethodCurrent = "github"
	MethodToken   = "github-token"
)

const (
	program = "GitHub Copilot"
	getIt   = "Get its CLI from https://github.com/github/copilot-cli"
	setUp   = "rabbithole init --provider copilot"
)

// Copilot implements guide.Provider.
type Copilot struct {
	binary  string
	timeout time.Duration // for everything but a question
	environ func() []string

	// Only for Probe.
	model   map[string]any // the model to ask instead of one of the account
	foreign func(string)   // told what is not ours, instead of stopping the CLI
}

var _ guide.Provider = (*Copilot)(nil)

// New returns the provider; an empty binary means copilot from PATH.
func New(binary string) *Copilot {
	if binary == "" {
		binary = "copilot"
	}
	return &Copilot{binary: binary, timeout: 30 * time.Second, environ: os.Environ}
}

func (*Copilot) ID() string   { return "copilot" }
func (*Copilot) Name() string { return program }

// URLExample is empty: the CLI knows where to go.
func (*Copilot) URLExample() string { return "" }

func (*Copilot) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodCurrent, Description: "The account copilot is signed in to now"},
		{ID: MethodToken, Description: "A fine-grained token of GitHub with the permission Copilot Requests", Terminal: true},
	}
}

// model is what the CLI tells about a model.
type model struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Capabilities struct {
		Limits struct {
			Context int `json:"max_context_window_tokens"`
		} `json:"limits"`
	} `json:"capabilities"`
	Policy struct {
		State string `json:"state"`
	} `json:"policy"`
	Efforts []string `json:"supportedReasoningEfforts"`
}

// models asks for the models of the account. Asking costs nothing, and shows
// whether the account may use Copilot at all.
func (s *server) models() ([]model, error) {
	var r struct {
		Models []model `json:"models"`
	}
	if err := s.call("models.list", nil, &r); err != nil {
		return nil, explain(failure{Message: err.Error()})
	}
	return slices.DeleteFunc(r.Models, func(m model) bool { return m.Policy.State == "disabled" || !guide.ValidModel(m.ID) }), nil
}

// Models implements guide.Provider.
func (c *Copilot) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	s, err := c.start(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("list the models of Copilot: %w", err)
	}
	defer s.close()
	if err := s.signedIn(); err != nil {
		return nil, fmt.Errorf("list the models of Copilot: %w", err)
	}
	list, err := s.models()
	if err != nil {
		return nil, fmt.Errorf("list the models of Copilot: %w", err)
	}
	var models []guide.Model
	for _, m := range list {
		models = append(models, guide.Model{ID: m.ID, Name: cmp.Or(m.Name, m.ID), Context: m.Capabilities.Limits.Context, Subscription: true})
	}
	if len(models) == 0 {
		return nil, errors.New("Copilot lists no models") //nolint:staticcheck // begins with a name
	}
	return models, nil
}

// signedIn fails with guide.ErrSignedOut if the CLI has no account.
func (s *server) signedIn() error {
	var r struct {
		OK bool `json:"isAuthenticated"`
	}
	if err := s.call("auth.getStatus", nil, &r); err != nil {
		return err
	}
	if !r.OK {
		return guide.ErrSignedOut
	}
	return nil
}

var version = regexp.MustCompile(`\d+(\.\d+)+[\w-]*`)

// Status checks the CLI and the sign-in, without spending anything on a model.
func (c *Copilot) Status(ctx context.Context, a guide.Access) guide.Status {
	st := guide.Status{Program: program}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	unknown := func(err error) guide.Status {
		st.Problem, st.Detail = guide.ProblemUnknown, "Could not ask Copilot: "+err.Error()
		return st
	}
	b, err := c.newBox(guide.Access{Method: MethodToken})
	if err != nil {
		return unknown(err)
	}
	defer b.remove()
	out, err := b.command(ctx, c.binary, "--no-auto-update", "--version").Output()
	if notInstalled(err) {
		st.Problem, st.Detail, st.Fix = guide.ProblemNotInstalled, program+" CLI is not installed. "+getIt, setUp
		return st
	}
	if err != nil {
		return unknown(err)
	}
	st.Version = version.FindString(string(out))
	if a.Method == MethodToken && a.Secret == "" {
		st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "There is no saved token", setUp
		return st
	}
	s, err := c.start(ctx, a)
	if err != nil {
		return unknown(err)
	}
	defer s.close()
	if err = s.signedIn(); err == nil {
		_, err = s.models()
	}
	switch {
	case errors.Is(err, guide.ErrSignedOut) && a.Method == MethodToken:
		st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "GitHub does not accept the saved token", setUp
	case errors.Is(err, guide.ErrSignedOut):
		st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, program+" is signed out", "copilot login"
	case err != nil:
		return unknown(err)
	}
	return st
}

// Login implements guide.Provider.
func (c *Copilot) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	switch a.Method {
	case MethodCurrent:
		st := c.Status(ctx, guide.Access{Method: a.Method})
		if st.Problem == guide.ProblemSignedOut {
			return "", errors.New(st.Detail + "; run `copilot login` first")
		}
		if !st.Ready() {
			return "", errors.New(st.Detail)
		}
		return "", nil
	case MethodToken:
		token, err := lio.ReadSecret("Paste a token from https://github.com/settings/personal-access-tokens/new (it stays hidden), or press Enter to cancel: ")
		if err != nil {
			return "", err
		}
		if token = strings.TrimSpace(token); token == "" {
			return "", guide.ErrCancelled
		}
		if strings.HasPrefix(token, "ghp_") {
			return "", errors.New("Copilot does not accept classic tokens; make a fine-grained one with the permission Copilot Requests") //nolint:staticcheck // begins with a name
		}
		if st := c.Status(ctx, guide.Access{Method: a.Method, Secret: token}); !st.Ready() {
			return "", errors.New(st.Detail)
		}
		return token, nil
	}
	return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
}

func notInstalled(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}
