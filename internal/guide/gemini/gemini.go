// Package gemini gives access to the models of Google through the Gemini API.
//
// Questions go to the part of it that looks like the API of OpenAI. Antigravity, the
// program of Google for a subscription, is not used: it has no documented way to run
// without its own tools and the settings of the user.
package gemini

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/chatapi"
)

// MethodKey is the way to sign in. The other providers with keys have other names for
// it, so that `rabbithole init --auth gemini-key` is clear.
const MethodKey = "gemini-key"

const (
	statusTimeout = 10 * time.Second
	keysPage      = "https://aistudio.google.com/api-keys"
)

// Gemini implements guide.Provider.
type Gemini struct {
	site string // another one only in tests
}

var (
	_ guide.Provider  = (*Gemini)(nil)
	_ guide.ToolTrier = (*Gemini)(nil)
)

// New returns the provider.
func New() *Gemini { return &Gemini{site: "https://generativelanguage.googleapis.com"} }

func (*Gemini) ID() string   { return "gemini" }
func (*Gemini) Name() string { return "Gemini" }

// URLExample is empty: there is one address.
func (*Gemini) URLExample() string { return "" }

// AuthMethods implements guide.Provider.
func (*Gemini) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{{ID: MethodKey, Description: "With a key of the Gemini API, from Google AI Studio", Terminal: true}}
}

var errNoKey = fmt.Errorf("%w: there is no saved key", guide.ErrSignedOut)

// chat asks models. Google documents a bearer token for this part of the API only.
func (g *Gemini) chat(secret string) *chatapi.Client {
	return &chatapi.Client{URL: g.site + "/v1beta/openai", Key: secret, Body: func(r guide.Request) map[string]any {
		b := map[string]any{"stream_options": map[string]any{"include_usage": true}}
		if r.Quick {
			b["reasoning_effort"] = "low" // the least that every model takes
		}
		return b
	}}
}

type model struct {
	Name    string   `json:"name"` // models/…
	Title   string   `json:"displayName"`
	Context int      `json:"inputTokenLimit"`
	Methods []string `json:"supportedGenerationMethods"`
}

// list asks the API of Google itself: the part like that of OpenAI tells only names.
func (g *Gemini) list(ctx context.Context, secret string, limit int) ([]model, error) {
	if secret == "" {
		return nil, errNoKey
	}
	c := &chatapi.Client{URL: g.site + "/v1beta", Headers: map[string]string{"x-goog-api-key": secret}}
	var reply struct {
		Models []model `json:"models"`
	}
	err := c.Call(ctx, http.MethodGet, fmt.Sprintf("/models?pageSize=%d", limit), nil, &reply)
	return reply.Models, err
}

// other finds models that paint, speak or do something else. The list does not tell
// what a model is for.
var other = regexp.MustCompile(`image|tts|audio|live|embedding|robotics|computer-use|transcribe|video`)

// Models implements guide.Provider. Google does not tell prices.
func (g *Gemini) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	all, err := g.list(ctx, a.Secret, 1000) // the most there can be at once
	if err != nil {
		return nil, fmt.Errorf("load the models: %w", err)
	}
	models := []guide.Model{}
	for _, m := range all {
		id := strings.TrimPrefix(m.Name, "models/")
		if !strings.HasPrefix(id, "gemini-") || other.MatchString(id) || !slices.Contains(m.Methods, "generateContent") || !guide.ValidModel(id) {
			continue
		}
		models = append(models, guide.Model{ID: id, Name: cmp.Or(m.Title, id), Context: m.Context})
	}
	slices.SortFunc(models, func(a, b guide.Model) int { return strings.Compare(b.ID, a.ID) }) // the newest first
	return models, nil
}

// Status checks the key, which costs nothing.
func (g *Gemini) Status(ctx context.Context, a guide.Access) guide.Status {
	const fix = "rabbithole init --provider gemini"
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	switch _, err := g.list(ctx, a.Secret, 1); {
	case a.Secret == "":
		return guide.Status{Problem: guide.ProblemSignedOut, Detail: "There is no saved key", Fix: fix}
	case errors.Is(err, guide.ErrSignedOut):
		return guide.Status{Problem: guide.ProblemSignedOut, Detail: "The key does not work any more", Fix: fix}
	case err != nil:
		return guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
	}
	return guide.Status{}
}

// Login implements guide.Provider.
func (g *Gemini) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	if a.Method != MethodKey {
		return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
	}
	fmt.Fprintln(lio.Out, "Note: if the project of the key has no billing, Google may use what you send, your code included,\nto improve its products, and people may read it. With billing it does not.")
	secret, err := lio.ReadSecret(fmt.Sprintf("Paste a key from %s (it stays hidden), or press Enter to cancel: ", keysPage))
	if err != nil {
		return "", err
	}
	if secret = strings.TrimSpace(secret); secret == "" {
		return "", guide.ErrCancelled
	}
	fmt.Fprintln(lio.Out, "Checking the key…")
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	_, err = g.list(ctx, secret, 1)
	if errors.Is(err, guide.ErrSignedOut) {
		return "", errors.New("this key does not work; was it copied whole? A new one needs about a minute")
	}
	if err != nil {
		return "", fmt.Errorf("check the key: %w", err)
	}
	return secret, nil
}

// Run implements guide.Runner.
func (g *Gemini) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	if a.Secret == "" {
		return guide.Answer{}, errNoKey
	}
	return g.chat(a.Secret).Run(ctx, r, on)
}

// TryTools implements guide.ToolTrier.
func (g *Gemini) TryTools(ctx context.Context, a guide.Access, model string) (guide.Answer, error) {
	if a.Secret == "" {
		return guide.Answer{}, errNoKey
	}
	return g.chat(a.Secret).TryTools(ctx, model)
}
