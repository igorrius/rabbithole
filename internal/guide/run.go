package guide

import (
	"context"
	"errors"
)

// Errors that a person can do something about.
var (
	ErrNotInstalled = errors.New("the provider is not installed")
	ErrSignedOut    = errors.New("the provider is signed out")
	ErrRateLimited  = errors.New("the usage limit is reached")
	ErrUnknownModel = errors.New("the model is not available")
	ErrNoTools      = errors.New("the model cannot use tools")
)

// ToolServer is the MCP server a provider may use to read the code.
type ToolServer struct {
	URL   string
	Token string   // never log it
	Names []string // tools the model may call
}

// Request is one question to a model.
type Request struct {
	System string
	Prompt string
	Model  string
	Quick  bool        // answer soon rather than think long
	Tools  *ToolServer // nil: answer without reading the code
}

// EventKind of an Event.
type EventKind string

const (
	EventText EventKind = "text" // more of the answer
	EventTool EventKind = "tool" // the model looks something up
	// EventAlive says only that the provider is at work, for example thinking.
	EventAlive EventKind = "alive"
	// EventCost says what the answer has cost. Package guidance sends it, not a provider.
	EventCost EventKind = "cost"
)

// Event is a piece of an answer on its way.
type Event struct {
	Kind EventKind `json:"kind"`
	Text string    `json:"text,omitempty"`
	Tool string    `json:"tool,omitempty"`
	Cost float64   `json:"cost,omitempty"` // US dollars
}

// Answer is a finished answer.
type Answer struct {
	Text  string
	Usage Usage
}

// Usage tells what an answer took.
type Usage struct {
	InputTokens  int `json:"inputTokens"` // cached ones included
	OutputTokens int `json:"outputTokens"`
	Turns        int `json:"turns"`
	// Cost in US dollars, if the provider tells it.
	Cost float64 `json:"cost,omitempty"`
}

// Runner answers questions. Every Provider is one.
type Runner interface {
	// Run asks the model and calls on for every event, in order, before it returns.
	// An answer that comes with an error has only Usage: what was spent in vain.
	Run(ctx context.Context, a Access, r Request, on func(Event)) (Answer, error)
}
