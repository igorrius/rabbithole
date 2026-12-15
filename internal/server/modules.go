package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/entries"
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
	Found  []analyzer.Entry `json:"found"`
	Total  int              `json:"total"`
	Unseen []analyzer.Entry `json:"unseen"`
}

func (s *Server) handleModules(w http.ResponseWriter, _ *http.Request) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		writeErr(w, err)
		return
	}
	st, _ := s.an.get()
	out := []moduleInfo{}
	for _, m := range s.d.Modules {
		info := moduleInfo{
			Info: m.Info(), On: !slices.Contains(c.ModulesOff, m.Info().ID), Used: !slices.Contains(s.d.ModulesOff, m.Info().ID),
			LooksFor: looksFor(m.Interests()), Found: []analyzer.Entry{}, Unseen: []analyzer.Entry{},
		}
		if st.State == "ready" {
			for _, e := range s.d.Analyzer.EntryPoints() {
				if string(e.Kind) == info.ID {
					if info.Total++; len(info.Found) < maxFound {
						info.Found = append(info.Found, e)
					}
				}
			}
			for _, e := range st.Unseen {
				if string(e.Kind) == info.ID {
					info.Unseen = append(info.Unseen, e)
				}
			}
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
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
	for _, id := range in.Off {
		if !slices.ContainsFunc(s.d.Modules, func(m entries.Module) bool { return m.Info().ID == id }) {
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
