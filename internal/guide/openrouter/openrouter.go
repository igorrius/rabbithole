// Package openrouter gives access to models of many companies through OpenRouter.
package openrouter

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/chatapi"
)

// Ways to sign in.
const (
	MethodBrowser = "browser"
	MethodKey     = "key"
)

const statusTimeout = 10 * time.Second

// OpenRouter implements guide.Provider.
type OpenRouter struct {
	site string // another one only in tests
}

var (
	_ guide.Provider        = (*OpenRouter)(nil)
	_ guide.RetentionChoice = (*OpenRouter)(nil)
)

// New returns the provider.
func New() *OpenRouter { return &OpenRouter{site: "https://openrouter.ai"} }

func (*OpenRouter) ID() string   { return "openrouter" }
func (*OpenRouter) Name() string { return "OpenRouter" }

// URLExample is empty: there is one address.
func (*OpenRouter) URLExample() string { return "" }

// RetentionChoice implements guide.RetentionChoice.
func (*OpenRouter) RetentionChoice() {}

func (*OpenRouter) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodBrowser, Description: "In the browser: OpenRouter creates a separate key for rabbithole", Terminal: true},
		{ID: MethodKey, Description: "A key you already have", Terminal: true},
	}
}

func (o *OpenRouter) client(secret string) *chatapi.Client {
	return &chatapi.Client{URL: o.site + "/api/v1", Key: secret}
}

var errNoKey = fmt.Errorf("%w: there is no saved key", guide.ErrSignedOut)

// Models lists those that can call tools and, unless it is allowed to keep data,
// have a service that does not. Nobody is asked without a key.
func (o *OpenRouter) Models(ctx context.Context, a guide.Access) ([]guide.Model, error) {
	if a.Secret == "" {
		return nil, errNoKey
	}
	var all struct {
		Data []struct {
			ID           string                              `json:"id"`
			Name         string                              `json:"name"`
			Parameters   []string                            `json:"supported_parameters"`
			Context      int                                 `json:"context_length"`
			Pricing      struct{ Prompt, Completion string } `json:"pricing"` // dollars for a token
			Architecture struct {
				Output []string `json:"output_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	c := o.client(a.Secret)
	if err := c.Call(ctx, http.MethodGet, "/models/user", nil, &all); err != nil {
		return nil, fmt.Errorf("load the models: %w", err)
	}
	private := map[string]bool{}
	if !a.AllowRetention {
		var services struct {
			Data []struct {
				Model      string   `json:"model_id"`
				Parameters []string `json:"supported_parameters"`
				Safety     bool     `json:"safety_retention"` // keeps some questions after all
			} `json:"data"`
		}
		if err := c.Call(ctx, http.MethodGet, "/endpoints/zdr", nil, &services); err != nil {
			return nil, fmt.Errorf("load the models that keep no data: %w", err)
		}
		for _, s := range services.Data {
			if !s.Safety && slices.Contains(s.Parameters, "tools") {
				private[s.Model] = true
			}
		}
	}
	models := []guide.Model{}
	for _, m := range all.Data {
		switch {
		case !slices.Contains(m.Parameters, "tools") || !slices.Contains(m.Architecture.Output, "text"):
		case strings.HasSuffix(m.ID, ":batch"): // answers hours later
		case !a.AllowRetention && !private[m.ID]:
		case !guide.ValidModel(m.ID):
		default:
			models = append(models, guide.Model{ID: m.ID, Name: cmp.Or(m.Name, m.ID), Context: m.Context, Price: price(m.Pricing.Prompt, m.Pricing.Completion)})
		}
	}
	slices.SortFunc(models, func(a, b guide.Model) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return models, nil
}

// price is nil unless both are known. OpenRouter writes -1 when it depends on the
// model that a question is passed on to.
func price(input, output string) *guide.Price {
	in, err1 := strconv.ParseFloat(input, 64)
	out, err2 := strconv.ParseFloat(output, 64)
	if err1 != nil || err2 != nil || in < 0 || out < 0 {
		return nil
	}
	perMillion := func(v float64) float64 { return math.Round(v*1e12) / 1e6 }
	return &guide.Price{Input: perMillion(in), Output: perMillion(out)}
}

// Status checks the key, which costs nothing.
func (o *OpenRouter) Status(ctx context.Context, a guide.Access) guide.Status {
	if a.Secret == "" {
		return guide.Status{Problem: guide.ProblemSignedOut, Detail: "There is no saved key", Fix: "rabbithole init --provider openrouter"}
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	switch err := o.check(ctx, a.Secret); {
	case errors.Is(err, guide.ErrSignedOut):
		return guide.Status{Problem: guide.ProblemSignedOut, Detail: "The key does not work any more", Fix: "rabbithole init --provider openrouter"}
	case err != nil:
		return guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
	}
	return guide.Status{}
}

func (o *OpenRouter) check(ctx context.Context, secret string) error {
	var about struct{}
	return o.client(secret).Call(ctx, http.MethodGet, "/key", nil, &about)
}

// Run implements guide.Runner.
func (o *OpenRouter) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	if a.Secret == "" {
		return guide.Answer{}, errNoKey
	}
	c := o.client(a.Secret)
	c.Body = func(r guide.Request) map[string]any {
		b := map[string]any{}
		if !a.AllowRetention {
			b["provider"] = map[string]any{"zdr": true}
		}
		if r.Quick {
			b["reasoning"] = map[string]any{"effort": "low"}
		}
		// Others keep the beginning of a conversation by themselves.
		if strings.HasPrefix(strings.TrimPrefix(r.Model, "~"), "anthropic/") {
			b["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		return b
	}
	return c.Run(ctx, r, on)
}
