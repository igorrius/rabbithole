package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/workshop"
)

// newWorkshop is where the guide writes modules for this review.
func (s *Server) newWorkshop() *workshop.Workshop {
	return &workshop.Workshop{
		Open: func(ctx context.Context) (analyzer.Probe, error) {
			p, ok := s.d.Analyzer.(analyzer.Prober)
			if !ok {
				return nil, errors.New("there is no code analysis in this review")
			}
			return p.Probe(ctx, s.d.Source)
		},
		Drafts: s.d.Store, Review: s.key, By: s.providerName,
	}
}

// providerName is shown as the author of a module.
func (s *Server) providerName() string {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return "the guide"
	}
	set, err := s.effective(context.Background())
	if err != nil {
		return "the guide"
	}
	for _, p := range s.d.Providers(c) {
		if p.ID() == set.Provider {
			return p.Name()
		}
	}
	return "the guide"
}

// aboutModules tells the guide how modules work and what is there already.
func (s *Server) aboutModules(ctx context.Context, id string) string {
	var b strings.Builder
	b.WriteString(modules.Guide())
	all, own, err := s.allModules(ctx)
	if err != nil {
		return b.String()
	}
	b.WriteString("\nModules there are already:\n")
	for _, m := range all {
		i := m.Info()
		fmt.Fprintf(&b, "- %s: %s\n", i.Name, i.Description)
	}
	if st, _ := s.an.get(); len(st.Unseen) > 0 {
		b.WriteString("\nPlaces where a module has found a registration, but it is not certain what runs:\n")
		for _, u := range st.Unseen {
			fmt.Fprintf(&b, "- %s (%s) at %s:%d", u.Label, u.Tag, u.Site.Path, u.Site.Line)
			if sym, ok := s.d.Analyzer.At(u.Site.Path, u.Site.Line); ok {
				fmt.Fprintf(&b, " in %s", sym.ID)
			}
			b.WriteString("\n")
		}
	}
	if o, ok := own[id]; ok {
		fmt.Fprintf(&b, "\nThe module to change has the ID %s; give it to module_test. Its code:\n```js\n%s\n```\n", id, o.Code)
	}
	return b.String()
}

type draftFound struct {
	Info   entries.Info     `json:"info"`
	Places []foundEntry     `json:"places"`
	Total  int              `json:"total"`
	Leads  int              `json:"leads"`
	Unseen []analyzer.Entry `json:"unseen"`
}

type draftInfo struct {
	store.Draft
	// Found is told with what is known now: the code may have changed since.
	Found draftFound `json:"found"`
	// Was is the name of the module it changes.
	Was string `json:"was,omitempty"`
}

func (s *Server) draftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/drafts", func(w http.ResponseWriter, r *http.Request) {
		l, err := s.d.Store.ProposedDrafts(r.Context(), s.key)
		if err != nil {
			writeErr(w, err)
			return
		}
		_, own, err := s.allModules(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		out := []draftInfo{}
		for _, d := range l {
			i := draftInfo{Draft: d}
			var f workshop.Found
			if err := json.Unmarshal(d.Found, &f); err != nil {
				writeErr(w, err)
				return
			}
			i.Found = draftFound{Info: f.Info, Places: []foundEntry{}, Total: f.Total, Unseen: f.Unseen}
			if st, _ := s.an.get(); st.State == "ready" {
				for _, e := range f.Places {
					p := s.foundEntry(e)
					if p.Leads {
						i.Found.Leads++
					}
					i.Found.Places = append(i.Found.Places, p)
				}
			}
			if o, ok := own[d.Module]; !ok {
				i.Module = "" // deleted meanwhile, so it is a new one
			} else if o.Module != nil {
				i.Was = o.Module.Info().Name
			}
			out = append(out, i)
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("DELETE /api/drafts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.d.Store.DeleteDraft(r.Context(), s.key, r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/drafts/{id}/accept", s.changeModule(func(r *http.Request, _ string) (string, error) {
		l, err := s.d.Store.ProposedDrafts(r.Context(), s.key)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(l, func(d store.Draft) bool { return d.ID == r.PathValue("id") })
		if i < 0 {
			return "", modules.ErrNotFound
		}
		d, id := l[i], l[i].Module
		if id != "" {
			err = s.d.OwnModules.Change(r.Context(), id, d.Code, d.By)
		}
		if id == "" || errors.Is(err, modules.ErrNotFound) {
			id, err = s.d.OwnModules.Add(r.Context(), d.Code, d.By)
		}
		if err != nil {
			return "", err
		}
		return id, s.d.Store.DeleteDraft(r.Context(), s.key, d.ID)
	}))
}
