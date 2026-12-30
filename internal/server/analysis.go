package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/routes"
)

const (
	analysisTimeout = 10 * time.Minute
	maxCallers      = 20
	maxReferences   = 5000 // the page filters them, so it needs practically all
	// progressEvery limits how often counting alone is announced.
	progressEvery = 100 * time.Millisecond
)

// AnalysisState is what the UI and the console know about the background analysis.
type AnalysisState struct {
	State string `json:"state"` // "off" | "running" | "ready" | "failed"
	Stage string `json:"stage"`
	Done  int    `json:"done"` // of Total, if the stage counts
	Total int    `json:"total"`
	// StartedAt is in Unix milliseconds; TookMS is set once the analysis has ended.
	StartedAt int64                         `json:"startedAt"`
	TookMS    int64                         `json:"tookMs"`
	Cached    bool                          `json:"cached"` // taken from an earlier launch
	Mode      analyzer.Mode                 `json:"mode"`
	Problems  []analyzer.Problem            `json:"problems"`
	Unseen    []analyzer.Entry              `json:"unseen"` // see analyzer.Status
	Failed    map[analyzer.EntryKind]string `json:"failed,omitempty"`
	Languages []analyzer.LanguageStatus     `json:"languages"` // of the change, see analyzer.Status
	Error     string                        `json:"error"`
}

// analysis holds the state and, once ready, the results, which never change afterwards.
type analysis struct {
	mu      sync.Mutex
	state   AnalysisState
	changed chan struct{} // closed and replaced on every state change
	done    <-chan struct{}

	symbols []analyzer.ChangedSymbol
	tree    routes.Tree
	linked  func(analyzer.Symbol) bool // see linked
	byFile  map[string][]analyzer.ChangedSymbol
}

func newAnalysis() *analysis {
	return &analysis{state: AnalysisState{State: "off", Problems: []analyzer.Problem{}, Unseen: []analyzer.Entry{}, Languages: []analyzer.LanguageStatus{}}, changed: make(chan struct{})}
}

func (a *analysis) get() (AnalysisState, <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state, a.changed
}

func (a *analysis) set(st AnalysisState) {
	if st.Problems == nil {
		st.Problems = []analyzer.Problem{}
	}
	if st.Languages == nil {
		st.Languages = []analyzer.LanguageStatus{}
	}
	if st.Unseen == nil {
		st.Unseen = []analyzer.Entry{}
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
	if s.d.Analyzer == nil || !s.hasCode() {
		return
	}
	started := time.Now()
	s.an.set(AnalysisState{State: "running", StartedAt: started.UnixMilli()})
	s.analyzing.Add(1)
	go func() {
		defer s.analyzing.Done()
		st, err := s.analyze(ctx, started)
		end := AnalysisState{StartedAt: started.UnixMilli(), TookMS: time.Since(started).Milliseconds()}
		if err != nil {
			end.State, end.Error = "failed", err.Error()
			s.an.set(end)
			return
		}
		end.State, end.Mode, end.Problems, end.Unseen, end.Failed, end.Cached, end.Languages = "ready", st.Mode, st.Problems, st.Unseen, st.Failed, st.Cached, st.Languages
		s.an.set(end)
		if k, ok := s.d.Analyzer.(analyzer.Keeper); ok {
			// Nobody waits for this, but stopping right after the analysis must not lose it.
			k.Keep(context.WithoutCancel(ctx))
		}
		// Go keeps freed memory for a long time, and after a large repository that is
		// gigabytes which other programs need.
		debug.FreeOSMemory()
		s.compareBehavior(ctx)
		debug.FreeOSMemory()
	}()
}

// reporter publishes progress. Every stage is announced, counting only now and then.
func (s *Server) reporter(started time.Time) func(analyzer.Progress) {
	var stage string
	var last time.Time
	return func(p analyzer.Progress) {
		if p.Stage == stage && p.Done < p.Total && time.Since(last) < progressEvery {
			return
		}
		stage, last = p.Stage, time.Now()
		s.an.set(AnalysisState{State: "running", Stage: p.Stage, Done: p.Done, Total: p.Total, StartedAt: started.UnixMilli()})
	}
}

// FollowAnalysis calls fn with the current state and after every change, until
// the analysis has ended or ctx is done.
func (s *Server) FollowAnalysis(ctx context.Context, fn func(AnalysisState)) {
	for {
		st, changed := s.an.get()
		fn(st)
		if st.State != "running" {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) hasCode() bool {
	for _, f := range s.files {
		if lang.Known(f.Path()) {
			return true
		}
	}
	return false
}

// WaitAnalysis returns when the background analysis has stopped and cleaned up.
func (s *Server) WaitAnalysis() { s.analyzing.Wait() }

// CloseAnalysis ends what the analyzer keeps running for navigation. Call it after
// WaitAnalysis, when the review is not served any more.
func (s *Server) CloseAnalysis() {
	if c, ok := s.d.Analyzer.(interface{ Close() }); ok {
		c.Close()
	}
}

// linked tells whether the calls of a symbol are known: by the language of its file,
// as far as it was analyzed in this review.
func linked(st analyzer.Status) func(analyzer.Symbol) bool {
	shallow := map[string]bool{}
	for _, l := range st.Languages {
		shallow[l.ID] = l.Mode == analyzer.ModeStructure || l.Error != ""
	}
	return func(y analyzer.Symbol) bool {
		l, ok := lang.Of(y.Loc.Path)
		return !ok || !shallow[l.ID] && l.Level >= lang.LevelLinks
	}
}

func (s *Server) analyze(ctx context.Context, started time.Time) (st analyzer.Status, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("analyzer crashed: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeoutCause(ctx, analysisTimeout, fmt.Errorf("analysis took longer than %s", analysisTimeout))
	defer cancel()
	if a, ok := s.d.Analyzer.(analyzer.Selective); ok {
		a.Touched(s.files)
	}
	st, err = s.d.Analyzer.Load(ctx, s.d.Source, s.reporter(started))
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
	s.an.symbols, s.an.linked = changed, linked(st)
	s.an.tree = routes.Build(s.d.Analyzer, changed, s.an.linked)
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
	mux.HandleFunc("GET /api/same", s.whenReady(s.handleSame))
	mux.HandleFunc("GET /api/at", s.whenReady(s.handleAt))
	mux.HandleFunc("POST /api/names", s.whenReady(s.handleNames))
	mux.HandleFunc("GET /api/fragment", s.handleFragment)
	mux.HandleFunc("GET /api/references", s.whenReady(s.handleReferences))
	mux.HandleFunc("GET /api/implementations", s.whenReady(s.handleImplementations))
	mux.HandleFunc("GET /api/symbols", s.whenReady(s.handleSymbols))
}

// maxSymbols is how many declarations the search of the page shows for a name.
const maxSymbols = 30

// handleSymbols finds declarations of the repository by a part of their name, for
// the search of the page: the closest matches and production code first.
func (s *Server) handleSymbols(w http.ResponseWriter, r *http.Request) {
	out := []analyzer.Symbol{}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	seen := map[analyzer.SymbolID]bool{}
	for _, sym := range s.d.Analyzer.Find(q, maxSymbols*2) {
		if sym.Loc.External || sym.Loc.Path == "" || seen[sym.ID] || len(out) == maxSymbols {
			continue
		}
		seen[sym.ID] = true
		out = append(out, sym)
	}
	writeJSON(w, http.StatusOK, out)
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
	// Similar are functions a new one looks like.
	Similar []analyzer.Similar `json:"similar"`
}

// minAlike is the score from which the editor points to a similar function. The
// guide also looks at weaker candidates.
const minAlike = 0.45

type contextResp struct {
	Symbols []symbolContext `json:"symbols"`
	Entries []entryMark     `json:"entries"`
	// Implements are types of the file that implement interfaces everyone knows.
	Implements []analyzer.Implements `json:"implements"`
	// Implemented are interfaces of the file, and their methods, that something implements.
	Implemented []implementedMark `json:"implemented"`
}

type implementedMark struct {
	Symbol analyzer.Symbol `json:"symbol"`
	// First is the one most likely looked for, of Total; Tests: all are in tests.
	First analyzer.Symbol `json:"first"`
	Total int             `json:"total"`
	Tests bool            `json:"tests"`
}

func implementedMarks(list []analyzer.Implemented) []implementedMark {
	out := make([]implementedMark, 0, len(list))
	for _, x := range list {
		out = append(out, implementedMark{Symbol: x.Symbol, First: x.By[0], Total: len(x.By),
			Tests: !slices.ContainsFunc(x.By, func(s analyzer.Symbol) bool { return !s.Test })})
	}
	return out
}

// entryMark is a line of a file where an entry point is registered, or the function it runs.
type entryMark struct {
	Kind   analyzer.EntryKind `json:"kind"`
	Tag    string             `json:"tag"`
	Label  string             `json:"label"`
	Line   int                `json:"line"`
	At     string             `json:"at"` // "site" | "handler"
	Symbol analyzer.Symbol    `json:"symbol"`
	Site   analyzer.Location  `json:"site"`
}

// entryMarks lists what modules have found in a file. Main functions, tests and
// exported functions are not registered anywhere, and one sees what they are.
func (s *Server) entryMarks(path string) []entryMark {
	out := []entryMark{}
	for _, e := range s.d.Analyzer.EntryPoints() {
		switch e.Kind {
		case analyzer.EntryMain, analyzer.EntryTest, analyzer.EntryExported, analyzer.EntryUnreached:
			continue
		}
		sym, ok := s.d.Analyzer.Symbol(e.Symbol)
		if !ok {
			continue
		}
		m := entryMark{Kind: e.Kind, Tag: e.Tag, Label: e.Label, Symbol: sym, Site: e.Site}
		if e.Site.Path == path {
			m.Line, m.At = e.Site.Line, "site"
			out = append(out, m)
		}
		if sym.Loc.Path == path && (e.Site.Path != path || e.Site.Line != sym.Loc.Line) { // a literal is both in one line
			m.Line, m.At = sym.Loc.Line, "handler"
			out = append(out, m)
		}
	}
	return out
}

func (s *Server) handleContext(w http.ResponseWriter, r *http.Request) {
	resp := contextResp{Symbols: []symbolContext{}, Entries: s.entryMarks(r.PathValue("path")), Implements: []analyzer.Implements{}, Implemented: []implementedMark{}}
	if m, ok := s.d.Analyzer.(analyzer.Implementing); ok {
		resp.Implements = m.Implements(r.PathValue("path"))
	}
	if f, ok := s.d.Analyzer.(analyzer.Fulfilling); ok {
		resp.Implemented = implementedMarks(f.Implemented(r.PathValue("path")))
	}
	for _, c := range s.an.byFile[r.PathValue("path")] {
		callers := s.link(s.d.Analyzer.Callers(c.ID), func(e analyzer.Edge) analyzer.SymbolID { return e.From })
		sort.SliceStable(callers, func(i, j int) bool { return !callers[i].Symbol.Test && callers[j].Symbol.Test })
		sc := symbolContext{
			Symbol: c.Symbol, Change: c.Change, Callers: callers, CallersTotal: len(callers),
			Calls: s.link(slices.Concat(s.d.Analyzer.Callees(c.ID), s.d.Analyzer.TypeUses(c.ID)), func(e analyzer.Edge) analyzer.SymbolID { return e.To }),
		}
		if len(callers) > maxCallers {
			sc.Callers = callers[:maxCallers]
		}
		sc.Similar = []analyzer.Similar{}
		if c.Change == analyzer.Added && !c.Test {
			for _, l := range s.d.Analyzer.Similar(c.ID, 2) {
				if l.Score >= minAlike {
					sc.Similar = append(sc.Similar, l)
				}
			}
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
	Doc    string          `json:"doc,omitempty"` // of library code; elsewhere it is in the text
}

func (s *Server) handleBlock(w http.ResponseWriter, r *http.Request) {
	sym, ok := s.d.Analyzer.Symbol(analyzer.SymbolID(r.URL.Query().Get("symbol")))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if sym.Loc.External {
		s.libraryBlock(w, r, sym)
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

// readLibrary reads a file of a library the reviewed code refers to. No other
// file outside the repository can be asked for.
func (s *Server) readLibrary(path string) ([]byte, bool) {
	if st, _ := s.an.get(); st.State != "ready" {
		return nil, false
	}
	file, ok := s.d.Analyzer.Library(path)
	if !ok {
		return nil, false
	}
	b, err := os.ReadFile(file)
	return b, err == nil // the module cache may have been cleaned since
}

// libraryBlock answers with a declaration of a library and its documentation.
func (s *Server) libraryBlock(w http.ResponseWriter, r *http.Request, sym analyzer.Symbol) {
	src, ok := s.readLibrary(sym.Loc.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	d, ok := s.d.Analyzer.Declared(sym.Loc.Path, src, sym.Loc.Line)
	if !ok {
		http.NotFound(w, r)
		return
	}
	lines := textLines(src)
	writeJSON(w, http.StatusOK, blockResp{Symbol: sym, Text: strings.Join(lines[d.From-1:min(d.To, len(lines))], "\n"), Doc: d.Doc})
}

// headLines reads a file of the head commit, normalized like diff lines are.
func (s *Server) headLines(ctx context.Context, path string) ([]string, error) {
	b, err := s.d.Git.Show(ctx, s.d.Res.HeadSHA, path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return textLines(b), nil
}

func textLines(b []byte) []string {
	lines := strings.Split(strings.ToValidUTF8(string(b), "�"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

type definitionResp struct {
	analyzer.Symbol
	// Alias is the type behind a type alias.
	Alias *analyzer.Symbol `json:"alias,omitempty"`
}

// placeOf reads the place a request is about, or answers that it is wrong.
func placeOf(w http.ResponseWriter, r *http.Request) (path string, line, col int, ok bool) {
	q := r.URL.Query()
	line, err1 := strconv.Atoi(q.Get("line"))
	col, err2 := strconv.Atoi(q.Get("col"))
	if err1 != nil || err2 != nil {
		http.Error(w, "line and col must be numbers", http.StatusBadRequest)
		return "", 0, 0, false
	}
	return q.Get("path"), line, col, true
}

// handleSame lists the places of a file that name the same thing as the one given.
func (s *Server) handleSame(w http.ResponseWriter, r *http.Request) {
	path, line, col, ok := placeOf(w, r)
	if !ok {
		return
	}
	same := s.d.Analyzer.Occurrences(path, line, col)
	if same == nil {
		same = []analyzer.Span{}
	}
	writeJSON(w, http.StatusOK, same)
}

func (s *Server) handleDefinition(w http.ResponseWriter, r *http.Request) {
	path, line, col, ok := placeOf(w, r)
	if !ok {
		return
	}
	sym, ok := s.d.Analyzer.Definition(path, line, col)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, s.definition(sym))
}

func (s *Server) definition(sym analyzer.Symbol) definitionResp {
	resp := definitionResp{Symbol: sym}
	if real, ok := s.d.Analyzer.Symbol(sym.AliasOf); ok && sym.AliasOf != "" {
		resp.Alias = &real
	}
	return resp
}

// maxNames limits the names resolved at once; no answer of the guide has more.
const maxNames = 500

type namesReq struct {
	Names []string `json:"names"`
	// Near is what the text with the names is about: a symbol or a place, if known.
	Near struct {
		Symbol analyzer.SymbolID `json:"symbol"`
		Path   string            `json:"path"`
		Line   int               `json:"line"`
	} `json:"near"`
}

// handleNames tells what names in a text stand for. Unknown ones are left out.
func (s *Server) handleNames(w http.ResponseWriter, r *http.Request) {
	var in namesReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	near := in.Near.Symbol
	if sym, ok := s.d.Analyzer.At(in.Near.Path, in.Near.Line); near == "" && ok {
		near = sym.ID
	}
	out := map[string][]definitionResp{}
	for _, name := range in.Names[:min(len(in.Names), maxNames)] {
		if _, done := out[name]; done {
			continue
		}
		for _, sym := range s.d.Analyzer.Resolve(name, near) {
			out[name] = append(out[name], s.definition(sym))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAt returns the declaration around a line, or null.
func (s *Server) handleAt(w http.ResponseWriter, r *http.Request) {
	line, err := strconv.Atoi(r.URL.Query().Get("line"))
	if err != nil {
		http.Error(w, "line must be a number", http.StatusBadRequest)
		return
	}
	if sym, ok := s.d.Analyzer.At(r.URL.Query().Get("path"), line); ok {
		writeJSON(w, http.StatusOK, sym)
		return
	}
	writeJSON(w, http.StatusOK, nil)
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
	var paths []string
	for _, l := range locs {
		if _, ok := files[l.Path]; !ok {
			files[l.Path] = nil
			paths = append(paths, l.Path)
		}
	}
	contents, _ := s.d.Git.ShowAll(r.Context(), s.d.Res.HeadSHA, paths) // without the text a location is still useful
	for p, b := range contents {
		files[p] = textLines(b)
	}
	for _, l := range locs {
		lines := files[l.Path]
		ref := reference{Location: l}
		if l.Line >= 1 && l.Line <= len(lines) {
			ref.Text = strings.TrimSpace(lines[l.Line-1])
		}
		resp.Locations = append(resp.Locations, ref)
	}
	writeJSON(w, http.StatusOK, resp)
}

type implementationsResp struct {
	Symbols []analyzer.Symbol `json:"symbols"`
	// Unknown says why it cannot be told whether there are any.
	Unknown string `json:"unknown,omitempty"`
}

// handleImplementations lists what implements an interface or a method of one.
func (s *Server) handleImplementations(w http.ResponseWriter, r *http.Request) {
	resp := implementationsResp{Symbols: []analyzer.Symbol{}, Unknown: "nothing is known of this code"}
	if f, ok := s.d.Analyzer.(analyzer.Fulfilling); ok {
		list, err := f.Implementations(analyzer.SymbolID(r.URL.Query().Get("symbol")))
		resp.Unknown = ""
		if err != nil {
			resp.Unknown = err.Error()
		}
		resp.Symbols = append(resp.Symbols, list...)
	}
	writeJSON(w, http.StatusOK, resp)
}
