package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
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
	Status guide.Status  `json:"status"`
}

func (s *Server) settingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("PUT /api/settings", s.handleSetSettings)
	mux.HandleFunc("GET /api/providers", s.handleProviders)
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

// overlay returns base with the non-empty fields of top.
func overlay(base, top store.Settings) store.Settings {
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

// modelName is strict because the name becomes an argument of a command.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]{0,127}$`)

func (s *Server) validate(c config.Config, v store.Settings) error {
	if err := config.Defaults(v).Validate(); err != nil {
		return err
	}
	for _, m := range []string{v.Model, v.FastModel} {
		if m != "" && !modelName.MatchString(m) {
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
			out[i] = providerResp{ID: p.ID(), Name: p.Name(), Models: p.Models()}
			access, err := s.access(c, p.ID())
			switch {
			case err != nil:
				out[i].Status = guide.Status{Problem: guide.ProblemUnknown, Detail: err.Error()}
			case access.Method == "":
				out[i].Status = guide.Status{Problem: guide.ProblemNotSetUp, Detail: "Not set up yet", Fix: "rabbithole init"}
			default:
				out[i].Status = p.Status(r.Context(), access)
			}
		})
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
}

// access returns what `rabbithole init` saved for a provider.
func (s *Server) access(c config.Config, provider string) (guide.Access, error) {
	secret, err := config.LoadSecret(s.d.ConfigDir, provider)
	return guide.Access{Method: c.Providers[provider].Auth, Secret: secret}, err
}
