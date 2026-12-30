package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/history"
	"github.com/igorrius/rabbithole/internal/risk"
	"github.com/igorrius/rabbithole/internal/routes"
)

const (
	// earlierChanges is how far back files that change together are looked for.
	earlierChanges = 1000
	historyTimeout = 30 * time.Second
)

func (s *Server) startRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/start", s.whenReady(s.handleStart))
	mux.HandleFunc("GET /api/companions", s.handleCompanions)
}

// handleStart answers with the changed functions, those to read first in front.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	marks, err := s.currentMarkers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, risk.Rate(s.changedFunctions(marks)))
}

// changedFunctions gathers what is known about the changed functions, and about
// types that have markers. marks are those the reviewer still has to look at.
func (s *Server) changedFunctions(marks []namedMarker) []risk.Function {
	var measures map[analyzer.SymbolID]analyzer.Measure
	if m, ok := s.d.Analyzer.(analyzer.Measuring); ok {
		measures = m.Measures(s.an.symbols)
	}
	changed := map[analyzer.SymbolID]bool{}
	for _, c := range s.an.symbols {
		changed[c.ID] = true
	}
	lines := changedLines(s.files)
	entries := entriesOf(s.an.tree)
	out := []risk.Function{}
	for _, c := range s.an.symbols {
		if c.Change == analyzer.Deleted || c.Test {
			continue
		}
		f := risk.Function{ChangedSymbol: c, Entries: entries[c.ID]}
		for _, m := range marks {
			if m.Path != c.Loc.Path || m.Line < c.Loc.StartLine || m.Line > c.Loc.EndLine {
				continue
			}
			if i := slices.IndexFunc(f.Markers, func(x risk.Marker) bool { return x.Kind == m.Kind }); i >= 0 {
				f.Markers[i].Count++
			} else {
				f.Markers = append(f.Markers, risk.Marker{Kind: m.Kind, Name: m.name, Count: 1})
			}
		}
		switch c.Kind {
		case analyzer.KindFunc, analyzer.KindMethod, analyzer.KindHandler:
		default:
			if len(f.Markers) == 0 {
				continue
			}
		}
		for _, l := range lines[c.Loc.Path] {
			if c.Loc.StartLine <= l && l <= c.Loc.EndLine {
				f.Lines++
			}
		}
		m := measures[c.ID]
		f.Branches, f.Untested, f.Touches = m.Branches, m.Untested, m.Touches
		for _, e := range s.d.Analyzer.Callers(c.ID) {
			if from, ok := s.d.Analyzer.Symbol(e.From); ok && !from.Test && !changed[e.From] {
				f.Users++
			}
		}
		out = append(out, f)
	}
	return out
}

// changedLines lists the new-side places of all written and deleted lines by file.
func changedLines(files []diffparse.FileDiff) map[string][]int {
	out := map[string][]int{}
	for _, f := range files {
		for _, h := range f.Hunks {
			next := h.NewStart
			for _, l := range h.Lines {
				if l.Kind != diffparse.KindCtx {
					out[f.NewPath] = append(out[f.NewPath], next)
				}
				if l.Kind != diffparse.KindDel {
					next++
				}
			}
		}
	}
	return out
}

// entriesOf tells which registered entry points lead to a change.
func entriesOf(t routes.Tree) map[analyzer.SymbolID][]string {
	out := map[analyzer.SymbolID][]string{}
	for _, r := range t.Routes {
		switch r.Entry.Kind {
		case analyzer.EntryMain, analyzer.EntryExported, analyzer.EntryUnreached, analyzer.EntryTest: // everything runs from main
			continue
		}
		var walk func(n routes.Node)
		walk = func(n routes.Node) {
			if n.Change != "" && !slices.Contains(out[n.Symbol.ID], r.Entry.Label) {
				out[n.Symbol.ID] = append(out[n.Symbol.ID], r.Entry.Label)
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(r.Root)
	}
	return out
}

// handleCompanions answers with files that usually change together with those of the
// change, and have not this time. It needs no analysis.
func (s *Server) handleCompanions(w http.ResponseWriter, r *http.Request) {
	list, err := s.companions(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// companions reads the history once: the commits never change.
func (s *Server) companions(ctx context.Context) ([]history.Companion, error) {
	files, err := s.headFiles(ctx)
	if err != nil {
		return nil, err
	}
	s.companionsMu.Lock()
	defer s.companionsMu.Unlock()
	if s.together != nil {
		return s.together, nil
	}
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	earlier, err := s.d.Git.Earlier(ctx, s.d.Res.MergeBaseSHA, earlierChanges)
	if err != nil {
		return nil, err
	}
	var changed []string
	known := map[string]bool{}
	for _, f := range s.files {
		for _, p := range []string{f.OldPath, f.NewPath} {
			if p != "" && !known[p] {
				known[p] = true
				changed = append(changed, p)
			}
		}
	}
	s.together = history.Companions(earlier, changed, func(p string) bool {
		_, ok := slices.BinarySearch(files, p)
		return ok
	})
	return s.together, nil
}
