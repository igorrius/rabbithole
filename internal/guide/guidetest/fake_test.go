package guidetest

import (
	"errors"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
)

func TestFake(t *testing.T) {
	Run(t, func(_ *testing.T, s Scenario) Subject {
		return Subject{&Fake{Scenario: s}, guide.Access{Method: "key", URL: FakeURL, Secret: "fake-secret"}}
	})
}

func TestFakeLogin(t *testing.T) {
	p := &Fake{}
	typed := ""
	lio := guide.LoginIO{ReadSecret: func(string) (string, error) { return typed, nil }}
	if _, err := p.Login(t.Context(), guide.Access{Method: "key", URL: FakeURL}, lio); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("no key: %v", err)
	}
	typed = "k"
	if s, err := p.Login(t.Context(), guide.Access{Method: "key", URL: FakeURL}, lio); s != "k" || err != nil {
		t.Errorf("%q, %v", s, err)
	}
	if s, err := p.Login(t.Context(), guide.Access{Method: "none", URL: FakeURL}, guide.LoginIO{}); s != "" || err != nil {
		t.Errorf("without a key: %q, %v", s, err)
	}
	if _, err := p.Login(t.Context(), guide.Access{Method: "none"}, guide.LoginIO{}); err == nil {
		t.Error("no address, but signed in")
	}
}
