// Package compatible gives access to any API that looks like that of OpenAI:
// OpenAI itself, Ollama, LM Studio or the gateway of a company.
package compatible

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/chatapi"
)

// Ways to sign in.
const (
	MethodKey  = "key"
	MethodNone = "none"
)

// ID of the provider that connections are made of; theirs begin with it and a dash.
const ID = "api"

const statusTimeout = 10 * time.Second

// aliveEvery is how often a silent server on this computer counts as alive.
var aliveEvery = 20 * time.Second

// api is what the provider and its connections have in common.
type api struct{ id, name string }

// Template implements guide.Connections.
type Template struct{ api }

type connection struct{ api }

var (
	_ guide.Connections = (*Template)(nil)
	_ guide.Provider    = (*connection)(nil)
	_ guide.ToolTrier   = (*connection)(nil)
)

// New returns the provider to make connections of.
func New() *Template { return &Template{api{ID, "Another API (OpenAI, Ollama, LM Studio…)"}} }

// Connection implements guide.Connections.
func (*Template) Connection(id, name string) guide.Provider { return &connection{api{id, name}} }

// SuggestName implements guide.Connections.
func (*Template) SuggestName(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	switch {
	case u.Host == "api.openai.com":
		return "OpenAI"
	case guide.OnThisComputer(address) && u.Port() == "11434":
		return "Ollama"
	case guide.OnThisComputer(address) && u.Port() == "1234":
		return "LM Studio"
	}
	return u.Host
}

func (a *api) ID() string   { return a.id }
func (a *api) Name() string { return a.name }

// URLExample implements guide.Provider.
func (*api) URLExample() string { return "https://api.openai.com/v1 or http://localhost:11434/v1" }

// AuthMethods implements guide.Provider.
func (*api) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodKey, Description: "With an API key", Terminal: true},
		{ID: MethodNone, Description: "Without a key, like Ollama or LM Studio on this computer"},
	}
}

func client(a guide.Access) *chatapi.Client {
	c := &chatapi.Client{URL: a.URL, Body: func(guide.Request) map[string]any {
		// Without it the API does not tell how many tokens it took.
		return map[string]any{"stream_options": map[string]any{"include_usage": true}}
	}}
	if a.Method == MethodKey {
		c.Key = a.Secret
	}
	return c
}

var (
	errNotSetUp = errors.New("there is no address; run `rabbithole init`")
	errNoKey    = fmt.Errorf("%w: there is no saved key", guide.ErrSignedOut)
	errNoList   = errors.New("the server has no list of models")
	errNoModels = errors.New("the server has no models yet")
	errNotAPI   = errors.New("what answers there is not an API")
)

// ready reports what is missing before anybody can be asked.
func ready(a guide.Access) error {
	switch {
	case a.URL == "":
		return errNotSetUp
	case a.Method == MethodKey && a.Secret == "":
		return errNoKey
	}
	return nil
}

// notForChat finds models that answer no questions. The list does not tell what
// a model is for; the name of one that is left out by mistake can be typed.
var notForChat = regexp.MustCompile(`(?i)embed|whisper|\btts\b|dall-e|moderation`)

// Models implements guide.Provider.
func (*api) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	if err := ready(a); err != nil {
		return nil, err
	}
	var reply map[string]json.RawMessage
	err := client(a).Call(ctx, http.MethodGet, "/models", nil, &reply)
	var syntax *json.SyntaxError
	var unreachable *url.Error
	switch {
	case errors.As(err, &syntax):
		return nil, errNotAPI
	case errors.Is(err, guide.ErrUnknownModel): // there is no such page
		return nil, errNoList
	case errors.As(err, &unreachable) && ctx.Err() == nil:
		return nil, fmt.Errorf("%s does not answer; is the server running? (%w)", a.URL, err)
	case err != nil:
		return nil, err
	}
	data, ok := reply["data"]
	if !ok {
		return nil, errNoList
	}
	var list []struct {
		ID string `json:"id"`
		// Some servers tell how much a model can keep in mind, each in its own way.
		Context    int `json:"context_length"`
		MaxContext int `json:"max_model_len"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, errNoList
	}
	if len(list) == 0 {
		return nil, errNoModels
	}
	models := []guide.Model{}
	for _, m := range list {
		if guide.ValidModel(m.ID) && !notForChat.MatchString(m.ID) {
			models = append(models, guide.Model{ID: m.ID, Name: m.ID, Context: cmp.Or(m.Context, m.MaxContext)})
		}
	}
	slices.SortFunc(models, func(a, b guide.Model) int { return strings.Compare(a.ID, b.ID) })
	return slices.CompactFunc(models, func(a, b guide.Model) bool { return a.ID == b.ID }), nil
}

// problem is an error of Models that keeps the API from being used. A server
// without a list of models may answer questions all the same.
func problem(err error) error {
	var unreachable *url.Error
	if errors.Is(err, guide.ErrSignedOut) || errors.Is(err, errNotAPI) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &unreachable) {
		return err
	}
	return nil
}

// Status implements guide.Provider.
func (p *api) Status(ctx context.Context, a guide.Access) guide.Status {
	if a.URL == "" {
		return guide.Status{Problem: guide.ProblemNotSetUp, Detail: "Not set up yet", Fix: "rabbithole init --provider " + p.id}
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	_, err := p.Models(ctx, a)
	switch err = problem(err); {
	case err == nil:
		return guide.Status{}
	case errors.Is(err, guide.ErrSignedOut):
		st := guide.Status{Problem: guide.ProblemSignedOut, Detail: "The key does not work any more", Fix: "rabbithole init --provider " + p.id}
		if a.Method != MethodKey {
			st.Detail = "The server asks for a key"
		} else if a.Secret == "" {
			st.Detail = "There is no saved key"
		}
		return st
	case errors.Is(err, context.DeadlineExceeded):
		return guide.Status{Problem: guide.ProblemUnknown, Detail: a.URL + " does not answer in time"}
	}
	return guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
}

// Login implements guide.Provider.
func (p *api) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	a.Secret = ""
	switch a.Method {
	case MethodKey:
		secret, err := lio.ReadSecret(fmt.Sprintf("Paste the key for %s (it stays hidden), or press Enter to cancel: ", a.URL))
		if err != nil {
			return "", err
		}
		if a.Secret = strings.TrimSpace(secret); a.Secret == "" {
			return "", guide.ErrCancelled
		}
	case MethodNone:
	default:
		return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	_, err := p.Models(ctx, a)
	if err == nil {
		return a.Secret, nil
	}
	if longer := a; errors.Is(err, errNoList) || errors.Is(err, errNotAPI) || errors.Is(err, guide.ErrSignedOut) {
		longer.URL += "/v1"
		if _, err := p.Models(ctx, longer); !strings.HasSuffix(a.URL, "/v1") && (err == nil || errors.Is(err, errNoModels)) {
			return "", fmt.Errorf("the address has to end with /v1: %s", longer.URL)
		}
	}
	switch {
	case errors.Is(err, guide.ErrSignedOut) && a.Method == MethodNone:
		return "", errors.New("the server asks for a key")
	case errors.Is(err, guide.ErrSignedOut):
		return "", errors.New("this key does not work; was it copied whole, and is it for this address?")
	case problem(err) != nil:
		return "", err
	}
	fmt.Fprintf(lio.Out, "Note: %v. Whether it answers shows when you choose a model.\n", err)
	return a.Secret, nil
}

// Run implements guide.Runner.
func (*api) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	if err := ready(a); err != nil {
		return guide.Answer{}, err
	}
	if guide.OnThisComputer(a.URL) {
		var stop func()
		on, stop = keepAlive(on)
		defer stop()
	}
	return client(a).Run(ctx, r, on)
}

// keepAlive reports signs of life until it is stopped. A model on this computer
// can take minutes to read a long question, and says nothing meanwhile.
func keepAlive(on func(guide.Event)) (func(guide.Event), func()) {
	var mu sync.Mutex
	stopped := false
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(aliveEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				mu.Lock()
				if !stopped {
					on(guide.Event{Kind: guide.EventAlive})
				}
				mu.Unlock()
			case <-done:
				return
			}
		}
	}()
	return func(e guide.Event) {
			mu.Lock()
			defer mu.Unlock()
			on(e)
		}, func() {
			mu.Lock()
			defer mu.Unlock()
			stopped = true
			close(done)
		}
}

// TryTools implements guide.ToolTrier.
func (*connection) TryTools(ctx context.Context, a guide.Access, model string) (guide.Answer, error) {
	if err := ready(a); err != nil {
		return guide.Answer{}, err
	}
	return client(a).TryTools(ctx, model)
}
