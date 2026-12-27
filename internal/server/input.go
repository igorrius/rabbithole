package server

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// inputResp tells where values from requests go, as far as the change is on their way.
type inputResp struct {
	Routes []inputRoute `json:"routes"`
	// Known is false if no language of the change can tell.
	Known   bool `json:"known"`
	Partial bool `json:"partial"`
}

type inputRoute struct {
	Entries []analyzer.Entry `json:"entries"` // that run the same code; never empty
	Values  []inputValue     `json:"values"`
}

type inputValue struct {
	Name   string       `json:"name"`
	Kind   string       `json:"kind,omitempty"`
	Ruled  bool         `json:"ruled,omitempty"`
	Checks []inputCheck `json:"checks"`
	Ends   []inputEnd   `json:"ends"`
}

type inputCheck struct {
	inputStep
	Text string `json:"text"`
	Weak bool   `json:"weak,omitempty"`
}

type inputEnd struct {
	SQL   string      `json:"sql"`
	Text  bool        `json:"text,omitempty"`
	Steps []inputStep `json:"steps"`
}

type inputStep struct {
	Symbol analyzer.Symbol `json:"symbol"`
	Line   int             `json:"line"`
}

func (s *Server) inputRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/input", s.whenReady(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, s.input()) }))
}

func (s *Server) input() inputResp {
	st, _ := s.an.get()
	resp := inputResp{Routes: []inputRoute{}, Partial: st.Mode != analyzer.ModeFull}
	t, ok := s.d.Analyzer.(analyzer.Tracing)
	if !ok || !t.Traces() {
		return resp
	}
	resp.Known = true
	added := codeindex.LinesOf(s.files)
	step := func(x analyzer.Spot) (inputStep, bool) {
		sym, ok := s.d.Analyzer.Symbol(x.Symbol)
		return inputStep{sym, x.Line}, ok
	}
	at := map[analyzer.SymbolID]int{}
	for _, f := range t.Flows() {
		if !codeindex.Touches(f, added) {
			continue
		}
		end := inputEnd{SQL: f.SQL, Text: f.Text}
		for _, x := range f.Steps {
			if y, ok := step(x); ok {
				end.Steps = append(end.Steps, y)
			}
		}
		if len(end.Steps) == 0 {
			continue
		}
		i, ok := at[f.Entry]
		if !ok {
			var entries []analyzer.Entry
			for _, e := range s.d.Analyzer.EntryPoints() {
				if e.Symbol == f.Entry {
					entries = append(entries, e)
				}
			}
			if len(entries) == 0 {
				continue
			}
			i = len(resp.Routes)
			at[f.Entry] = i
			resp.Routes = append(resp.Routes, inputRoute{Entries: entries})
		}
		r := &resp.Routes[i]
		j := slices.IndexFunc(r.Values, func(v inputValue) bool { return v.Name == f.Value && v.Kind == f.Kind })
		if j < 0 {
			j = len(r.Values)
			r.Values = append(r.Values, inputValue{Name: f.Value, Kind: f.Kind, Checks: []inputCheck{}})
		}
		v := &r.Values[j]
		v.Ruled = v.Ruled || f.Ruled
		v.Ends = append(v.Ends, end)
		for _, c := range f.Checks {
			if y, ok := step(c.Spot); ok {
				if z := (inputCheck{y, c.Text, c.Weak}); !slices.Contains(v.Checks, z) {
					v.Checks = append(v.Checks, z)
				}
			}
		}
	}
	for _, r := range resp.Routes {
		slices.SortStableFunc(r.Values, func(a, b inputValue) int { return cmp.Compare(a.rank(), b.rank()) })
		for _, v := range r.Values {
			slices.SortStableFunc(v.Checks, func(a, b inputCheck) int { return cmp.Compare(weight(a.Weak), weight(b.Weak)) })
			slices.SortStableFunc(v.Ends, func(a, b inputEnd) int { return cmp.Compare(weight(!a.Text), weight(!b.Text)) })
		}
	}
	return resp
}

func weight(last bool) int {
	if last {
		return 1
	}
	return 0
}

// rank puts first what deserves a look.
func (v inputValue) rank() int {
	switch {
	case slices.ContainsFunc(v.Ends, func(e inputEnd) bool { return e.Text }):
		return 0
	case v.Kind == "" && !v.Ruled && len(v.Checks) == 0:
		return 1
	case v.Kind == "":
		return 2
	}
	return 3
}
