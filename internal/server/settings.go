package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

// languages are offered by the UI; any other valid tag can be typed.
var languages = []string{"uk", "en", "pl", "de", "fr", "es"}

type settingsResp struct {
	Review    store.Settings `json:"review"`    // chosen for this review
	Defaults  store.Settings `json:"defaults"`  // for all reviews
	Effective store.Settings `json:"effective"` // what applies now
	Languages []string       `json:"languages"`
	Recent    []config.Model `json:"recent"` // models chosen lately, in any review
}

type settingsReq struct {
	Review      store.Settings `json:"review"`
	MakeDefault bool           `json:"makeDefault"`
}

type providerResp struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Models []guide.Model `json:"models"`
	// ModelsError says why Models is empty or old.
	ModelsError  string `json:"modelsError,omitempty"`
	Experimental bool   `json:"experimental,omitempty"` // see guide.Experimental
	// AllowRetention is missing if the provider has no such choice, see guide.RetentionChoice.
	AllowRetention *bool `json:"allowRetention,omitempty"`
	// TriesTools means that a check shows whether a model can use tools, see guide.ToolTrier.
	TriesTools bool         `json:"triesTools,omitempty"`
	Status     guide.Status `json:"status"`
}

func (s *Server) settingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("PUT /api/settings", s.handleSetSettings)
	mux.HandleFunc("GET /api/providers", s.handleProviders)
	mux.HandleFunc("PUT /api/providers/{id}", s.handleSetProvider)
	mux.HandleFunc("POST /api/providers/{id}/check", s.handleCheckModel)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	review, err := s.d.Store.Settings(r.Context(), s.key)
	if err != nil {
		writeErr(w, err)
		return
	}
	d := overlay(store.Settings(c.Defaults), store.Settings{})
	writeJSON(w, http.StatusOK, settingsResp{Review: review, Defaults: d, Effective: overlay(d, review), Languages: languages, Recent: append([]config.Model{}, c.RecentModels...)})
}

// sameModel as FastModel means the thorough one, even if the default is another.
const sameModel = "same"

// overlay returns base with the non-empty fields of top. A model always comes with
// its provider: FastProvider is set if the fast model is another one, and only then.
func overlay(base, top store.Settings) store.Settings {
	if top.Provider != "" && top.Provider != base.Provider {
		base.Model, base.FastProvider, base.FastModel = "", "", ""
	}
	out := store.Settings{
		Provider:        cmp.Or(top.Provider, base.Provider),
		Model:           cmp.Or(top.Model, base.Model),
		ExplainLanguage: cmp.Or(top.ExplainLanguage, base.ExplainLanguage),
		ReportLanguage:  cmp.Or(top.ReportLanguage, base.ReportLanguage),
	}
	fast := base
	if top.FastModel != "" {
		fast = top
	}
	out.FastModel = fast.FastModel
	if fast.FastModel != "" && fast.FastModel != sameModel {
		out.FastProvider = cmp.Or(fast.FastProvider, out.Provider)
	}
	return out
}

func (s *Server) handleSetSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.validate(c, in.Review); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var chosen []config.Model
	if v := &in.Review; v.Model != "" {
		v.Provider = cmp.Or(v.Provider, c.Defaults.Provider) // the model is of this one, whatever the default is later
		chosen = append(chosen, config.Model{Provider: v.Provider, ID: v.Model})
	}
	if v := &in.Review; v.FastModel != "" && v.FastModel != sameModel {
		v.FastProvider = cmp.Or(v.FastProvider, v.Provider, c.Defaults.Provider)
		chosen = append(chosen, config.Model{Provider: v.FastProvider, ID: v.FastModel})
	} else {
		v.FastProvider = ""
	}
	if in.MakeDefault || len(chosen) > 0 {
		err := config.Update(s.d.ConfigDir, func(c *config.Config) {
			c.Remember(chosen...)
			if in.MakeDefault {
				c.Defaults = config.Defaults(overlay(store.Settings(c.Defaults), in.Review))
			}
		})
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	if err := s.d.Store.SetSettings(r.Context(), s.key, in.Review); err != nil {
		writeErr(w, err)
		return
	}
	s.handleSettings(w, r)
}

func (s *Server) validate(c config.Config, v store.Settings) error {
	if err := config.Defaults(v).Validate(); err != nil {
		return err
	}
	for _, m := range []string{v.Model, v.FastModel} {
		if m != "" && !guide.ValidModel(m) {
			return fmt.Errorf("%.60q is not a model name", m)
		}
	}
	ids := []string{""} // not chosen
	for _, p := range s.d.Providers(c) {
		ids = append(ids, p.ID())
	}
	for _, id := range []string{v.Provider, v.FastProvider} {
		if !slices.Contains(ids, id) {
			return fmt.Errorf("unknown provider %.60q; supported: %s", id, strings.Join(ids[1:], ", "))
		}
	}
	return nil
}

// handleProviders checks the providers on every call: the user may have just signed in.
// With ?refresh they are asked for their models too, not only once an hour.
func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	list := s.d.Models.Models
	if r.URL.Query().Has("refresh") {
		list = s.d.Models.Refresh
	}
	all := s.d.Providers(c)
	out := make([]providerResp, len(all))
	var wg sync.WaitGroup
	for i, p := range all {
		wg.Go(func() {
			out[i] = providerResp{ID: p.ID(), Name: p.Name(), Models: []guide.Model{}, Experimental: guide.Experimental(p)}
			if _, ok := p.(guide.RetentionChoice); ok {
				allow := c.Providers[p.ID()].AllowRetention
				out[i].AllowRetention = &allow
			}
			_, out[i].TriesTools = p.(guide.ToolTrier)
			access, err := s.access(c, p.ID())
			switch {
			case err != nil:
				out[i].Status = guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
			case access.Method == "":
				out[i].Status = guide.Status{Problem: guide.ProblemNotSetUp, Detail: "Not set up yet", Fix: "rabbithole init --provider " + p.ID()}
			default:
				out[i].Status = p.Status(r.Context(), access)
			}
			if err != nil {
				return // the access must not be used
			}
			models, err := list(r.Context(), p, access)
			if err != nil {
				out[i].ModelsError = err.Error()
			}
			out[i].Models = append(out[i].Models, models...)
		})
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
}

type modelCheckResp struct {
	Problem string  `json:"problem"` // see guideProblem; empty: the model has answered
	Detail  string  `json:"detail"`
	TookMS  int64   `json:"tookMs"`
	Cost    float64 `json:"cost"` // US dollars
}

// checkLimit is how long a person would wait for one word.
const checkLimit = time.Minute

// handleCheckModel asks a model for one word: whether it answers shows only then.
func (s *Server) handleCheckModel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model string `json:"model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || !guide.ValidModel(in.Model) {
		http.Error(w, "this is not a model name", http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	all := s.d.Providers(c)
	i := slices.IndexFunc(all, func(p guide.Provider) bool { return p.ID() == r.PathValue("id") })
	if i < 0 {
		http.Error(w, "unknown provider", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, s.checkModel(r.Context(), c, all[i], in.Model))
}

func (s *Server) checkModel(ctx context.Context, c config.Config, p guide.Provider, model string) modelCheckResp {
	access, err := s.access(c, p.ID())
	if err == nil && access.Method == "" {
		err = errNotSetUp
	}
	if err != nil {
		return modelCheckResp{Problem: guideProblem(err), Detail: guideDetail(err)}
	}
	ctx, stop := s.untilStopped(ctx)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, checkLimit)
	defer cancel()
	start := time.Now()
	var a guide.Answer
	if t, ok := p.(guide.ToolTrier); ok {
		a, err = t.TryTools(ctx, access, model)
	} else {
		a, err = p.Run(ctx, access, guide.Request{System: "You answer with one word.", Prompt: "Answer with the word OK.", Model: model, Quick: true}, func(guide.Event) {})
	}
	out := modelCheckResp{TookMS: time.Since(start).Milliseconds(), Cost: a.Usage.Cost}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = guidance.ErrTimeout
		}
		out.Problem, out.Detail = guideProblem(err), guideDetail(err)
	}
	return out
}

// handleSetProvider changes whether services may keep the data, for every review.
func (s *Server) handleSetProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AllowRetention *bool `json:"allowRetention"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.AllowRetention == nil {
		http.Error(w, "allowRetention is missing", http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	id := r.PathValue("id")
	if !slices.ContainsFunc(s.d.Providers(c), func(p guide.Provider) bool {
		_, ok := p.(guide.RetentionChoice)
		return ok && p.ID() == id
	}) {
		http.Error(w, fmt.Sprintf("%.60q has no such choice", id), http.StatusBadRequest)
		return
	}
	if err := config.Update(s.d.ConfigDir, func(c *config.Config) {
		p := c.Providers[id]
		p.AllowRetention = *in.AllowRetention
		c.Providers[id] = p
	}); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// access returns what `rabbithole init` saved for a provider.
func (s *Server) access(c config.Config, provider string) (guide.Access, error) {
	p := c.Providers[provider]
	if p.URL != "" { // may have been edited by hand
		url, err := guide.ParseURL(p.URL)
		if err != nil {
			return guide.Access{}, fmt.Errorf("the address of %s in config.json: %w", provider, err)
		}
		p.URL = url
	}
	secret, err := config.LoadSecret(s.d.ConfigDir, config.SecretName(provider, p.URL))
	if err != nil {
		return guide.Access{}, err
	}
	return guide.Access{Method: p.Auth, URL: p.URL, Secret: secret, AllowRetention: p.AllowRetention}, nil
}
