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
}

// AuthMethod is a way to get access to a provider.
type AuthMethod struct {
	ID          string `json:"id"`
	Description string `json:"description"`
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
	Secret string // never log it
}

// LoginIO connects an interactive login with the user.
type LoginIO struct {
	In  *os.File
	Out io.Writer
	// ReadSecret asks for a secret without showing it.
	ReadSecret func(prompt string) (string, error)
}

// ErrCancelled means that the user gave up on a login.
var ErrCancelled = errors.New("cancelled")

// Provider is a source of AI answers.
type Provider interface {
	Runner
	ID() string
	Name() string
	Models() []Model
	// AuthMethods lists ways to sign in, the recommended one first.
	AuthMethods() []AuthMethod
	Status(ctx context.Context, a Access) Status
	// Login gets access interactively and returns the secret to keep, if the method has one.
	Login(ctx context.Context, method string, lio LoginIO) (secret string, err error)
}
