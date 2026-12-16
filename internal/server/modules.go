package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/rules"
)

// maxFound limits the places listed for one module.
const maxFound = 200

type moduleInfo struct {
	entries.Info
	On bool `json:"on"` // by the settings
	// Used: the module took part in this analysis.
	Used     bool     `json:"used"`
	LooksFor []string `json:"looksFor"`
	// Found in this review: the first places and their number.
	Found []foundEntry `json:"found"`
	Total int          `json:"total"`
	// Leads is how many of all that were found have a route to the change.
	Leads  int              `json:"leads"`
	Unseen []analyzer.Entry `json:"unseen"`
	// Failed says why the module did not finish in this review.
	Failed string `json:"failed,omitempty"`
	// Own is set for modules of the user.
	Own *ownInfo `json:"own,omitempty"`
}

// foundEntry is an entry point as the window shows it.
type foundEntry struct {
	analyzer.Entry
	Handler *analyzer.Symbol `json:"handler"` // what runs
	// Leads: this change is reached from it, so it is among the routes.
	Leads bool `json:"leads"`
}

func (s *Server) foundEntry(e analyzer.Entry) foundEntry {
	f := foundEntry{Entry: e, Leads: s.an.tree.Leads(e.Symbol)}
	if sym, ok := s.d.Analyzer.Symbol(e.Symbol); ok {
		f.Handler = &sym
	}
	return f
}

type ownInfo struct {
	modules.Meta
	Code     string `json:"code"`
	Previous bool   `json:"previous"` // there is a version to go back to
	Problem  string `json:"problem,omitempty"`
}

func (s *Server) moduleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/modules", s.handleModules)
	mux.HandleFunc("PUT /api/modules", s.handleSetModules)
	mux.HandleFunc("GET /api/modules/example", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"code": modules.Example})
	})
	mux.HandleFunc("POST /api/modules", s.changeModule(func(r *http.Request, code string) (string, error) {
		return s.d.OwnModules.Add(r.Context(), code, "you")
	}))
	mux.HandleFunc("PUT /api/modules/{id}", s.changeModule(func(r *http.Request, code string) (string, error) {
		return r.PathValue("id"), s.d.OwnModules.Change(r.Context(), r.PathValue("id"), code, "you")
	}))
	mux.HandleFunc("POST /api/modules/{id}/restore", s.changeModule(func(r *http.Request, _ string) (string, error) {
		return r.PathValue("id"), s.d.OwnModules.Restore(r.Context(), r.PathValue("id"))
	}))
	mux.HandleFunc("DELETE /api/modules/{id}", s.changeModule(func(r *http.Request, _ string) (string, error) {
		return r.PathValue("id"), s.d.OwnModules.Delete(r.PathValue("id"))
	}))
}

// changeModule answers with the ID of the module. Only the page can reach this:
// the model has no tool for it.
func (s *Server) changeModule(change func(r *http.Request, code string) (string, error)) http.HandlerFunc {
	return changeProgram(func() bool { return s.d.OwnModules != nil }, change)
}

// changeProgram is the same for modules and rules; kept tells whether there is a place for them.
func changeProgram(kept func() bool, change func(r *http.Request, code string) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !kept() {
			http.NotFound(w, r)
			return
		}
		var in struct {
			Code string `json:"code"`
		}
		if r.Method != http.MethodDelete {
			body, ok := readBody(w, r, 1<<20)
			if !ok {
				return
			}
			if err := json.Unmarshal(body, &in); err != nil {
				http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		id, err := change(r, in.Code)
		switch {
		case errors.Is(err, modules.ErrInvalid), errors.Is(err, rules.ErrInvalid):
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		case errors.Is(err, modules.ErrNotFound):
			http.NotFound(w, r)
		case err != nil:
			writeErr(w, err)
		default:
			writeJSON(w, http.StatusOK, map[string]string{"id": id})
		}
	}
}

// allModules lists the built-in modules and those of the user as they are now,
// which may be others than the analysis has used.
func (s *Server) allModules(ctx context.Context) ([]entries.Module, map[string]modules.Own, error) {
	byID := map[string]modules.Own{}
	if s.d.OwnModules == nil {
		return modules.Builtin(), byID, nil
	}
	own, err := s.d.OwnModules.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, o := range own {
		byID[o.ID] = o
	}
	return modules.Usable(own), byID, nil
}

func (s *Server) handleModules(w http.ResponseWriter, r *http.Request) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	all, own, err := s.allModules(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	used := map[string]string{} // IDs of the modules in this analysis with the hash of their code
	for _, m := range s.d.Modules {
		used[m.Info().ID] = hashOf(m)
	}
	st, _ := s.an.get()
	out := []moduleInfo{}
	for _, m := range all {
		was, ok := used[m.Info().ID]
		info := moduleInfo{
			Info: m.Info(), On: !slices.Contains(c.ModulesOff, m.Info().ID), Used: ok && was == hashOf(m), Failed: st.Failed[analyzer.EntryKind(m.Info().ID)],
			LooksFor: looksFor(m.Interests()), Found: []foundEntry{}, Unseen: []analyzer.Entry{},
		}
		if st.State == "ready" {
			for _, e := range s.d.Analyzer.EntryPoints() {
				if string(e.Kind) == info.ID {
					f := s.foundEntry(e)
					info.Total++
					if f.Leads {
						info.Leads++
					}
					if len(info.Found) < maxFound {
						info.Found = append(info.Found, f)
					}
				}
			}
			for _, e := range st.Unseen {
				if string(e.Kind) == info.ID {
					info.Unseen = append(info.Unseen, e)
				}
			}
		}
		if o, ok := own[info.ID]; ok {
			info.Own = &ownInfo{Meta: o.Meta, Code: o.Code, Previous: o.Previous}
			delete(own, info.ID)
		}
		out = append(out, info)
	}
	for _, id := range slices.Sorted(maps.Keys(own)) { // those that cannot run
		o := own[id]
		out = append(out, moduleInfo{
			Info: entries.Info{ID: id, Name: id, Tag: "?", Description: o.Problem, Libraries: []string{}}, LooksFor: []string{}, Found: []foundEntry{}, Unseen: []analyzer.Entry{},
			Own: &ownInfo{Meta: o.Meta, Code: o.Code, Previous: o.Previous, Problem: o.Problem},
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func hashOf(m entries.Module) string {
	if h, ok := m.(interface{ Hash() string }); ok {
		return h.Hash()
	}
	return ""
}

// looksFor tells in words what a module is interested in.
func looksFor(in entries.Interests) []string {
	out := []string{}
	// Functions of the same type or package go together.
	names := map[string][]string{}
	var owners []string
	for _, f := range in.Calls {
		owner := f.Pkg
		if f.Recv != "" {
			owner += "." + f.Recv
		}
		if names[owner] == nil {
			owners = append(owners, owner)
		}
		names[owner] = append(names[owner], f.Name)
	}
	slices.Sort(owners)
	for _, o := range owners {
		slices.Sort(names[o])
		list := names[o][0]
		for _, n := range names[o][1:] {
			list += ", " + n
		}
		out = append(out, o+": "+list)
	}
	for _, t := range in.CallsWith {
		out = append(out, "functions that take "+t)
	}
	for _, t := range in.Literals {
		out = append(out, "values of "+t)
	}
	if in.Tables {
		out = append(out, "maps from strings to handlers")
	}
	return out
}

func (s *Server) handleSetModules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Off []string `json:"off"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	all, _, err := s.allModules(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	for _, id := range in.Off {
		if !slices.ContainsFunc(all, func(m entries.Module) bool { return m.Info().ID == id }) {
			http.Error(w, fmt.Sprintf("no module %.40q", id), http.StatusBadRequest)
			return
		}
	}
	if err := config.Update(s.d.ConfigDir, func(c *config.Config) { c.ModulesOff = in.Off }); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
