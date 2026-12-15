package guidetest

import (
	"context"
	"errors"
	"fmt"

	"github.com/igorrius/rabbithole/internal/guide"
)

// FakeURL is an address to use with Fake.
const FakeURL = "http://localhost:1234/v1"

// Fake is a provider without another side. It differs from Claude wherever
// providers can: it needs an address and has other models and ways to sign in.
type Fake struct {
	Scenario  Scenario       // empty: Answers
	ModelsErr error          // what asking for models fails with
	Logins    []guide.Access // asked for so far
	Asked     []guide.Request
}

var (
	_ guide.Provider        = (*Fake)(nil)
	_ guide.RetentionChoice = (*Fake)(nil)
)

// RetentionChoice implements guide.RetentionChoice.
func (*Fake) RetentionChoice() {}

func (*Fake) ID() string         { return "fake" }
func (*Fake) Name() string       { return "Fake AI" }
func (*Fake) URLExample() string { return FakeURL }

func (*Fake) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: "key", Description: "An API key", Terminal: true},
		{ID: "none", Description: "No key, for a server on this computer"},
	}
}

func (f *Fake) Models(context.Context, guide.Access) ([]guide.Model, error) {
	if f.ModelsErr != nil {
		return nil, f.ModelsErr
	}
	return []guide.Model{{ID: "~fake/large", Name: "Large"}, {ID: "fake/small", Name: "Small"}}, nil
}

func (f *Fake) Status(_ context.Context, a guide.Access) guide.Status {
	if f.Scenario == SignedOut || (a.Method == "key" && a.Secret == "") {
		return guide.Status{Problem: guide.ProblemSignedOut, Detail: "There is no key for this address", Fix: "rabbithole init"}
	}
	return guide.Status{}
}

func (f *Fake) Login(_ context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	f.Logins = append(f.Logins, a)
	if a.URL == "" {
		return "", errors.New("the address is missing")
	}
	switch a.Method {
	case "none":
		return "", nil
	case "key":
		key, err := lio.ReadSecret("Key (hidden): ")
		if err == nil && key == "" {
			err = guide.ErrCancelled
		}
		return key, err
	}
	return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
}

func (f *Fake) Run(ctx context.Context, _ guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	f.Asked = append(f.Asked, r)
	switch f.Scenario {
	case Hangs:
		<-ctx.Done()
		return guide.Answer{}, ctx.Err()
	case RateLimited:
		return guide.Answer{}, guide.ErrRateLimited
	case SignedOut:
		return guide.Answer{}, guide.ErrSignedOut
	case UnknownModel:
		return guide.Answer{}, guide.ErrUnknownModel
	}
	on(guide.Event{Kind: guide.EventTool, Tool: Tool})
	on(guide.Event{Kind: guide.EventText, Text: Answer[:len(Answer)/2]})
	on(guide.Event{Kind: guide.EventText, Text: Answer[len(Answer)/2:]})
	return guide.Answer{Text: Answer, Usage: guide.Usage{InputTokens: 1, OutputTokens: 1, Turns: 1, Cost: 0.002}}, nil
}
