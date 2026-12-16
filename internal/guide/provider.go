// Package guide defines what rabbithole needs from an AI provider.
// Implementations live in subpackages.
package guide

import (
	"context"
	"errors"
	"io"
	"os"
)

// Model is a choice offered by a provider; other IDs may work as well.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Context is how many tokens the model can keep in mind; 0: unknown.
	Context int `json:"context,omitempty"`
	// Price is nil if it is unknown, changes from question to question, or if a
	// subscription covers it.
	Price *Price `json:"price,omitempty"`
	// Subscription means that a subscription covers the questions.
	Subscription bool `json:"subscription,omitempty"`
}

// Price in US dollars for a million tokens. Zero is free.
type Price struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

// AuthMethod is a way to get access to a provider.
type AuthMethod struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	// Terminal means that the login asks the person something in a terminal.
	Terminal bool `json:"-"`
}

// Problem says why a provider cannot be used.
type Problem string

const (
	ProblemNone         Problem = ""
	ProblemNotSetUp     Problem = "not-set-up" // `rabbithole init` was not run
	ProblemNotInstalled Problem = "not-installed"
	ProblemSignedOut    Problem = "signed-out"
	ProblemUnknown      Problem = "unknown"
)

// Status of a provider on this computer.
type Status struct {
	Program string  `json:"program"` // what is behind the provider, if it is a program, such as Claude Code
	Version string  `json:"version"`
	Problem Problem `json:"problem"`
	Detail  string  `json:"detail"` // for people, without secrets
	Fix     string  `json:"fix"`    // the command that helps, if there is one
}

// Ready reports whether the provider can be used.
func (s Status) Ready() bool { return s.Problem == ProblemNone }

// Access is how to reach a provider, as chosen in `rabbithole init`.
type Access struct {
	Method string
	URL    string // of a provider that needs an address, see ParseURL
	Secret string // never log it
	// AllowRetention lets the question go to services that keep it, see RetentionChoice.
	AllowRetention bool
}

// RetentionChoice is a Provider that passes questions on to different services.
// It uses only those that keep no data, unless Access.AllowRetention is set.
type RetentionChoice interface{ RetentionChoice() }

// Proven is a Provider a person has used with a real account. All others are experimental,
// and a person is told so.
type Proven interface{ Proven() }

// Experimental reports whether p is not Proven.
func Experimental(p Provider) bool {
	_, proven := p.(Proven)
	return !proven
}

// LoginIO connects an interactive login with the user.
type LoginIO struct {
	In  *os.File
	Out io.Writer
	// ReadSecret asks for a secret without showing it.
	ReadSecret func(prompt string) (string, error)
	// OpenURL opens a page in the browser of the user.
	OpenURL func(url string) error
}

// ErrCancelled means that the user gave up on a login.
var ErrCancelled = errors.New("cancelled")

// Provider is a source of AI answers.
type Provider interface {
	Runner
	ID() string
	Name() string
	// Models lists what can be chosen; other names may work as well. It may ask
	// the provider, so use a ModelCache.
	Models(ctx context.Context, a Access) ([]Model, error)
	// AuthMethods lists ways to sign in, the recommended one first.
	AuthMethods() []AuthMethod
	Status(ctx context.Context, a Access) Status
	// URLExample is an address to show when asking for one; empty: the provider needs none.
	URLExample() string
	// Login gets access with a.Method at a.URL and returns the secret to keep, if
	// the method has one. It fails if the access does not work.
	Login(ctx context.Context, a Access, lio LoginIO) (secret string, err error)
}

// Connections is a Provider that only stands for those a person makes of it:
// each has a name and an address. It answers nothing itself.
type Connections interface {
	Provider
	// Connection returns the provider with this ID, which begins with ID() and a dash.
	Connection(id, name string) Provider
	// SuggestName returns a name for a connection to url, see ParseURL.
	SuggestName(url string) string
}

// ToolTrier is a Provider that does not know which of its models can use tools.
// Without them a model sees no code, so one is tried as soon as it is chosen.
type ToolTrier interface {
	// TryTools asks the model to use a harmless tool. It fails with ErrNoTools
	// if the model does not; the answer has only Usage.
	TryTools(ctx context.Context, a Access, model string) (Answer, error)
}
