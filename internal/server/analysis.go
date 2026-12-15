package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/routes"
)

const (
	analysisTimeout = 10 * time.Minute
	maxCallers      = 20
	maxReferences   = 200
)

// analysisState is what the UI knows about the background analysis.
type analysisState struct {
	State    string             `json:"state"` // "off" | "running" | "ready" | "failed"
	Stage    string             `json:"stage"`
	Mode     analyzer.Mode      `json:"mode"`
	Problems []analyzer.Problem `json:"problems"`
	Error    string             `json:"error"`
}

// analysis holds the state and, once ready, the results, which never change afterwards.
type analysis struct {
	mu      sync.Mutex
	state   analysisState
	changed chan struct{} // closed and replaced on every state change
	done    <-chan struct{}

	tree   routes.Tree
	byFile map[string][]analyzer.ChangedSymbol
}

func newAnalysis() *analysis {
	return &analysis{state: analysisState{State: "off", Problems: []analyzer.Problem{}}, changed: make(chan struct{})}
}

func (a *analysis) get() (analysisState, <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state, a.changed
}

func (a *analysis) set(st analysisState) {
	if st.Problems == nil {
		st.Problems = []analyzer.Problem{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state = st
	close(a.changed)
	a.changed = make(chan struct{})
}

// StartAnalysis runs the analyzer in the background. Cancelling ctx stops it and
// ends open event streams. It must be called before the server starts serving.
func (s *Server) StartAnalysis(ctx context.Context) {
	s.an.done = ctx.Done()
	if s.d.Analyzer == nil || !s.hasGoFiles() {
		return
	}
	s.an.set(analysisState{State: "running"})
	s.analyzing.Add(1)
	go func() {
		defer s.analyzing.Done()
		st, err := s.analyze(ctx)
		if err != nil {
			s.an.set(analysisState{State: "failed", Error: err.Error()})
			return
		}
		s.an.set(analysisState{State: "ready", Mode: st.Mode, Problems: st.Problems})
	}()
}

func (s *Server) hasGoFiles() bool {
	for _, f := range s.files {
		if strings.HasSuffix(f.Path(), ".go") {
			return true
		}
	}
	return false
}

// WaitAnalysis returns when the background analysis has stopped and cleaned up.
func (s *Server) WaitAnalysis() { s.analyzing.Wait() }

func (s *Server) analyze(ctx context.Context) (st analyzer.Status, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("analyzer crashed: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeoutCause(ctx, analysisTimeout, fmt.Errorf("analysis took longer than %s", analysisTimeout))
	defer cancel()
	st, err = s.d.Analyzer.Load(ctx, s.d.Source, func(stage string) {
		s.an.set(analysisState{State: "running", Stage: stage})
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = context.Cause(ctx)
		}
		return st, err
	}
	changed, err := s.d.Analyzer.ChangedSymbols(ctx, s.files)
	if err != nil {
		return st, fmt.Errorf("changed symbols: %w", err)
	}
	s.an.tree = routes.Build(s.d.Analyzer, changed)
	s.an.byFile = map[string][]analyzer.ChangedSymbol{}
	for _, c := range changed {
		if c.Change != analyzer.Deleted {
			s.an.byFile[c.Loc.Path] = append(s.an.byFile[c.Loc.Path], c)
		}
	}
	return st, nil
}

func (s *Server) analysisRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/analysis", func(w http.ResponseWriter, _ *http.Request) {
		st, _ := s.an.get()
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("GET /api/analysis/events", s.handleAnalysisEvents)
	mux.HandleFunc("GET /api/routes", s.whenReady(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.an.tree)
	}))
	mux.HandleFunc("GET /api/context/{path...}", s.whenReady(s.handleContext))
	mux.HandleFunc("GET /api/block", s.whenReady(s.handleBlock))
	mux.HandleFunc("GET /api/definition", s.whenReady(s.handleDefinition))
	mux.HandleFunc("GET /api/references", s.whenReady(s.handleReferences))
}

func (s *Server) whenReady(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if st, _ := s.an.get(); st.State != "ready" {
			http.Error(w, "analysis is "+st.State, http.StatusConflict)
			return
		}
		h(w, r)
	}
}

func (s *Server) handleAnalysisEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	for {
		st, changed := s.an.get()
		b, err := json.Marshal(st)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		case <-s.an.done:
			return
		}
	}
}

// linkedSymbol is an edge together with the symbol on its far side.
type linkedSymbol struct {
	analyzer.Edge
	Symbol analyzer.Symbol `json:"symbol"`
}

type symbolContext struct {
	Symbol       analyzer.Symbol `json:"symbol"`
	Change       analyzer.Change `json:"change"`
	Callers      []linkedSymbol  `json:"callers"`
	CallersTotal int             `json:"callersTotal"`
	Calls        []linkedSymbol  `json:"calls"`
}

type contextResp struct {
	Symbols []symbolContext `json:"symbols"`
}

func (s *Server) handleContext(w http.ResponseWriter, r *http.Request) {
	resp := contextResp{Symbols: []symbolContext{}}
	for _, c := range s.an.byFile[r.PathValue("path")] {
		callers := s.link(s.d.Analyzer.Callers(c.ID), func(e analyzer.Edge) analyzer.SymbolID { return e.From })
		sort.SliceStable(callers, func(i, j int) bool { return !callers[i].Symbol.Test && callers[j].Symbol.Test })
		sc := symbolContext{
			Symbol: c.Symbol, Change: c.Change, Callers: callers, CallersTotal: len(callers),
			Calls: s.link(s.d.Analyzer.Callees(c.ID), func(e analyzer.Edge) analyzer.SymbolID { return e.To }),
		}
		if len(callers) > maxCallers {
			sc.Callers = callers[:maxCallers]
		}
		resp.Symbols = append(resp.Symbols, sc)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) link(edges []analyzer.Edge, far func(analyzer.Edge) analyzer.SymbolID) []linkedSymbol {
	out := []linkedSymbol{}
	for _, e := range edges {
		if sym, ok := s.d.Analyzer.Symbol(far(e)); ok && !sym.Loc.External {
			out = append(out, linkedSymbol{Edge: e, Symbol: sym})
		}
	}
	return out
}

type blockResp struct {
	Symbol analyzer.Symbol `json:"symbol"`
	Text   string          `json:"text"`
}

func (s *Server) handleBlock(w http.ResponseWriter, r *http.Request) {
	sym, ok := s.d.Analyzer.Symbol(analyzer.SymbolID(r.URL.Query().Get("symbol")))
	if !ok || sym.Loc.External {
		http.NotFound(w, r)
		return
	}
	lines, err := s.headLines(r.Context(), sym.Loc.Path)
	if err != nil {
		writeErr(w, err)
		return
	}
	from, to := max(sym.Loc.StartLine, 1), min(sym.Loc.EndLine, len(lines))
	if from > to {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, blockResp{Symbol: sym, Text: strings.Join(lines[from-1:to], "\n")})
}

// headLines reads a file of the head commit, normalized like diff lines are.
func (s *Server) headLines(ctx context.Context, path string) ([]string, error) {
	b, err := s.d.Git.Show(ctx, s.d.Res.HeadSHA, path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	lines := strings.Split(strings.ToValidUTF8(string(b), "�"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines, nil
}

type definitionResp struct {
	analyzer.Symbol
	// Alias is the type behind a type alias.
	Alias *analyzer.Symbol `json:"alias,omitempty"`
}

func (s *Server) handleDefinition(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	line, err1 := strconv.Atoi(q.Get("line"))
	col, err2 := strconv.Atoi(q.Get("col"))
	if err1 != nil || err2 != nil {
		http.Error(w, "line and col must be numbers", http.StatusBadRequest)
		return
	}
	sym, ok := s.d.Analyzer.Definition(q.Get("path"), line, col)
	if !ok {
		http.NotFound(w, r)
		return
	}
	resp := definitionResp{Symbol: sym}
	if real, ok := s.d.Analyzer.Symbol(sym.AliasOf); ok && sym.AliasOf != "" {
		resp.Alias = &real
	}
	writeJSON(w, http.StatusOK, resp)
}

type reference struct {
	analyzer.Location
	Text string `json:"text"`
}

type referencesResp struct {
	Locations []reference `json:"locations"`
	Total     int         `json:"total"`
}

func (s *Server) handleReferences(w http.ResponseWriter, r *http.Request) {
	locs, total := s.d.Analyzer.References(analyzer.SymbolID(r.URL.Query().Get("symbol")), maxReferences)
	resp := referencesResp{Locations: []reference{}, Total: total}
	files := map[string][]string{}
	for _, l := range locs {
		lines, ok := files[l.Path]
		if !ok {
			lines, _ = s.headLines(r.Context(), l.Path) // without the text the location is still useful
			files[l.Path] = lines
		}
		ref := reference{Location: l}
		if l.Line >= 1 && l.Line <= len(lines) {
			ref.Text = strings.TrimSpace(lines[l.Line-1])
		}
		resp.Locations = append(resp.Locations, ref)
	}
	writeJSON(w, http.StatusOK, resp)
}
