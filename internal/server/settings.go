package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/config"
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
	ModelsError string `json:"modelsError,omitempty"`
	// AllowRetention is missing if the provider has no such choice, see guide.RetentionChoice.
	AllowRetention *bool        `json:"allowRetention,omitempty"`
	Status         guide.Status `json:"status"`
}

func (s *Server) settingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("PUT /api/settings", s.handleSetSettings)
	mux.HandleFunc("GET /api/providers", s.handleProviders)
	mux.HandleFunc("PUT /api/providers/{id}", s.handleSetProvider)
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
	d := store.Settings(c.Defaults)
	writeJSON(w, http.StatusOK, settingsResp{Review: review, Defaults: d, Effective: overlay(d, review), Languages: languages})
}

// overlay returns base with the non-empty fields of top. Models of one provider
// are never used with another.
func overlay(base, top store.Settings) store.Settings {
	if top.Provider != "" && top.Provider != base.Provider {
		base.Model, base.FastModel = "", ""
	}
	return store.Settings{
		Provider:        cmp.Or(top.Provider, base.Provider),
		Model:           cmp.Or(top.Model, base.Model),
		FastModel:       cmp.Or(top.FastModel, base.FastModel),
		ExplainLanguage: cmp.Or(top.ExplainLanguage, base.ExplainLanguage),
		ReportLanguage:  cmp.Or(top.ReportLanguage, base.ReportLanguage),
	}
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
	if in.Review.Provider == "" && (in.Review.Model != "" || in.Review.FastModel != "") {
		in.Review.Provider = c.Defaults.Provider // the models are chosen for this one, whatever the default is later
	}
	if in.MakeDefault {
		err := config.Update(s.d.ConfigDir, func(c *config.Config) {
			c.Defaults = config.Defaults(overlay(store.Settings(c.Defaults), in.Review))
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
	if v.Provider == "" {
		return nil
	}
	ids := []string{}
	for _, p := range s.d.Providers(c) {
		ids = append(ids, p.ID())
	}
	if !slices.Contains(ids, v.Provider) {
		return fmt.Errorf("unknown provider %.60q; supported: %s", v.Provider, strings.Join(ids, ", "))
	}
	return nil
}

// handleProviders checks the providers on every call: the user may have just signed in.
func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	all := s.d.Providers(c)
	out := make([]providerResp, len(all))
	var wg sync.WaitGroup
	for i, p := range all {
		wg.Go(func() {
			out[i] = providerResp{ID: p.ID(), Name: p.Name(), Models: []guide.Model{}}
			if _, ok := p.(guide.RetentionChoice); ok {
				allow := c.Providers[p.ID()].AllowRetention
				out[i].AllowRetention = &allow
			}
			access, err := s.access(c, p.ID())
			switch {
			case err != nil:
				out[i].Status = guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
			case access.Method == "":
				out[i].Status = guide.Status{Problem: guide.ProblemNotSetUp, Detail: "Not set up yet", Fix: "rabbithole init"}
			default:
				out[i].Status = p.Status(r.Context(), access)
			}
			if err != nil {
				return // the access must not be used
			}
			models, err := s.d.Models.Models(r.Context(), p, access)
			if err != nil {
				out[i].ModelsError = err.Error()
			}
			out[i].Models = append(out[i].Models, models...)
		})
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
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
