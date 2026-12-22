package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// stubAnalyzer knows a.go of the fixture: A (changed) is called by many callers.
type stubAnalyzer struct {
	load func(ctx context.Context) error
}

func (s stubAnalyzer) Load(ctx context.Context, _ analyzer.Source, progress func(analyzer.Progress)) (analyzer.Status, error) {
	progress(analyzer.Progress{Stage: "load"})
	for i := range 1000 {
		progress(analyzer.Progress{Stage: "check", Done: i + 1, Total: 1000})
	}
	if s.load != nil {
		if err := s.load(ctx); err != nil {
			return analyzer.Status{}, err
		}
	}
	return analyzer.Status{Mode: analyzer.ModePartial, Problems: []analyzer.Problem{{Package: "p", Message: "broken"}}}, nil
}

var symA = analyzer.Symbol{ID: "m.A", Name: "A", Pkg: "m", Kind: analyzer.KindFunc, Signature: "func A() int",
	Loc: analyzer.Location{Path: "a.go", Line: 3, Col: 6, StartLine: 3, EndLine: 3}}

func (stubAnalyzer) ChangedSymbols(context.Context, []diffparse.FileDiff) ([]analyzer.ChangedSymbol, error) {
	return []analyzer.ChangedSymbol{
		{Symbol: symA, Change: analyzer.Modified, HunkIDs: []string{"h1"}},
		{Symbol: analyzer.Symbol{ID: "m.Gone", Loc: analyzer.Location{Path: "a.go"}}, Change: analyzer.Deleted},
	}, nil
}
func (stubAnalyzer) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	switch {
	case id == "m.A":
		return symA, true
	case strings.HasPrefix(string(id), "m.Caller"), strings.HasPrefix(string(id), "m.TestCaller"):
		return analyzer.Symbol{ID: id, Name: string(id[2:]), Kind: analyzer.KindFunc, Test: strings.Contains(string(id), "Test"), Loc: analyzer.Location{Path: "a/b/c.go", Line: 1, StartLine: 1, EndLine: 1}}, true
	case id == "strings.ToUpper":
		return analyzer.Symbol{ID: id, Loc: analyzer.Location{External: true}}, true
	}
	return analyzer.Symbol{}, false
}
func (stubAnalyzer) Implementations(id analyzer.SymbolID) ([]analyzer.Symbol, error) {
	switch id {
	case "m.A":
		return []analyzer.Symbol{{ID: "m.B", Test: true}, {ID: "m.C", Test: true}}, nil
	case "m.Broken":
		return nil, errors.New("no program")
	}
	return nil, nil
}
func (s stubAnalyzer) Implemented(path string) []analyzer.Implemented {
	if path != "a.go" {
		return nil
	}
	by, _ := s.Implementations("m.A")
	return []analyzer.Implemented{{Symbol: symA, By: by}}
}
func (stubAnalyzer) EntryPoints() []analyzer.Entry {
	return []analyzer.Entry{
		{Symbol: "m.Caller0", Kind: "http", Tag: "http", Label: "GET /", Site: analyzer.Location{Path: "main.go", Line: 7}},
	}
}
func (stubAnalyzer) Callers(id analyzer.SymbolID) (out []analyzer.Edge) {
	if id != "m.A" {
		return nil
	}
	out = append(out, analyzer.Edge{From: "m.TestCaller", To: "m.A", Kind: analyzer.EdgeCall})
	for i := range 30 {
		out = append(out, analyzer.Edge{From: analyzer.SymbolID(fmt.Sprintf("m.Caller%d", i)), To: "m.A", Kind: analyzer.EdgeCall, Site: analyzer.Location{Path: "a/b/c.go", Line: 1}})
	}
	return out
}
func (s stubAnalyzer) Callees(id analyzer.SymbolID) []analyzer.Edge {
	if id == "m.Caller0" {
		return []analyzer.Edge{{From: id, To: "m.A", Kind: analyzer.EdgeCall}}
	}
	if id == "m.A" {
		return []analyzer.Edge{{From: id, To: "m.Caller1", Kind: analyzer.EdgeCall, Site: analyzer.Location{Path: "a.go", Line: 3}}, {From: id, To: "m.Unknown"}}
	}
	return nil
}
func (stubAnalyzer) TypeUses(id analyzer.SymbolID) []analyzer.Edge {
	if id == "m.A" {
		return []analyzer.Edge{{From: id, To: "m.Caller2", Kind: analyzer.EdgeUse, Site: analyzer.Location{Path: "a.go", Line: 3}}}
	}
	return nil
}
func (stubAnalyzer) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	if path == "alias.go" {
		return analyzer.Symbol{ID: "m.T", Kind: analyzer.KindType, AliasOf: "m.A"}, true
	}
	used := line == 1 && col == 2
	return symA, path == "a.go" && (line == 3 && col == 6 || used)
}
func (stubAnalyzer) At(path string, line int) (analyzer.Symbol, bool) {
	return symA, path == "a.go" && line == 3
}
func (stubAnalyzer) Resolve(name string, near analyzer.SymbolID) []analyzer.Symbol {
	if name == "A" && near == "m.A" {
		return []analyzer.Symbol{symA}
	}
	return nil
}
func (stubAnalyzer) Fragments(_ string, src []byte, from, to analyzer.Place) []analyzer.Fragment {
	return []analyzer.Fragment{{Kind: "name", From: from, To: analyzer.Place{Line: to.Line, Col: to.Col + 1}, Name: from}}
}
func (stubAnalyzer) Similar(id analyzer.SymbolID, _ int) []analyzer.Similar {
	if id == "m.A" {
		return []analyzer.Similar{{Symbol: analyzer.Symbol{ID: "m.Old", Name: "Old", Pkg: "m", Loc: analyzer.Location{Path: "a/b/c.go", Line: 1}}, Score: 0.8}}
	}
	return nil
}
func (stubAnalyzer) Find(q string, limit int) []analyzer.Symbol {
	if q != "a" {
		return nil
	}
	lib := analyzer.Symbol{ID: "strings.Ab", Name: "Ab", Loc: analyzer.Location{External: true}}
	return []analyzer.Symbol{symA, lib, symA}[:min(limit, 3)]
}
func (stubAnalyzer) Library(string) (string, bool) { return "", false }
func (stubAnalyzer) Declared(_ string, src []byte, line int) (analyzer.Declared, bool) {
	return analyzer.Declared{From: line - 1, To: line, Doc: "Up is up."}, line > 1
}
func (stubAnalyzer) Occurrences(path string, line, col int) []analyzer.Span {
	if path != "a.go" || line != 3 {
		return nil
	}
	return []analyzer.Span{{Line: 3, Col: 6, End: 7}}
}
func (stubAnalyzer) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	if id != "m.A" {
		return nil, 0
	}
	return []analyzer.Location{{Path: "a.go", Line: 3, Col: 1}, {Path: "a/b/c.go", Line: 1, Col: 1}}, 500
}

type stubSource struct{}

func (stubSource) Export(context.Context, string) error { return nil }
func (stubSource) Files(context.Context, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

func (stubSource) BaseFiles(context.Context, string, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

func analyzing(t *testing.T, a analyzer.Analyzer) (*fixture, context.CancelFunc) {
	t.Helper()
	f := newFixture(t, nil)
	f.srv.d.Analyzer, f.srv.d.Source = a, stubSource{}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	f.srv.StartAnalysis(ctx)
	return f, cancel
}

func (f *fixture) get(t *testing.T, url string, v any) int {
	t.Helper()
	req := httptest.NewRequest("GET", url, nil)
	req.Header.Set("X-Rabbithole-Token", f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	if v != nil && w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatalf("%s: %v\n%s", url, err, w.Body)
		}
	}
	return w.Code
}

func (f *fixture) waitState(t *testing.T, want string) AnalysisState {
	t.Helper()
	var st AnalysisState
	for range 200 {
		f.get(t, "/api/analysis", &st)
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state = %+v, want %s", st, want)
	return st
}

func TestReviewAvailableWhileAnalyzing(t *testing.T) {
	release := make(chan struct{})
	f, _ := analyzing(t, stubAnalyzer{load: func(context.Context) error { <-release; return nil }})
	if st := f.waitState(t, "running"); st.Problems == nil {
		t.Error("problems must be [] not null")
	}
	for url, want := range map[string]int{
		"/api/review": 200, "/api/diff/a.go": 200, "/api/routes": 409, "/api/context/a.go": 409,
		"/api/block?symbol=m.A": 409, "/api/definition?path=a.go&line=3&col=6": 409, "/api/references?symbol=m.A": 409, "/api/implementations?symbol=m.A": 409,
	} {
		if got := f.get(t, url, nil); got != want {
			t.Errorf("%s = %d, want %d", url, got, want)
		}
	}
	close(release)
	st := f.waitState(t, "ready")
	if st.Mode != analyzer.ModePartial || len(st.Problems) != 1 {
		t.Errorf("state = %+v", st)
	}
}

func TestAnalysisFailureKeepsReviewWorking(t *testing.T) {
	for name, load := range map[string]func(context.Context) error{
		"error": func(context.Context) error { return errors.New("boom") },
		"panic": func(context.Context) error { panic("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := analyzing(t, stubAnalyzer{load: load})
			if st := f.waitState(t, "failed"); !strings.Contains(st.Error, "boom") {
				t.Errorf("error = %q", st.Error)
			}
			if code := f.get(t, "/api/review", nil); code != 200 {
				t.Errorf("review = %d", code)
			}
		})
	}
}

func TestAnalysisOff(t *testing.T) {
	f := newFixture(t, nil)
	f.srv.StartAnalysis(t.Context())
	var st AnalysisState
	if code := f.get(t, "/api/analysis", &st); code != 200 || st.State != "off" {
		t.Errorf("%d %+v", code, st)
	}
}

func TestEventsStream(t *testing.T) {
	release := make(chan struct{})
	f, cancel := analyzing(t, stubAnalyzer{load: func(context.Context) error { <-release; return nil }})
	ts := httptest.NewServer(f.h)
	defer ts.Close()
	res, err := http.Get(ts.URL + "/api/analysis/events?t=" + f.token)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content type %q", ct)
	}
	sc := bufio.NewScanner(res.Body)
	next := func() AnalysisState {
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var st AnalysisState
				if err := json.Unmarshal([]byte(data), &st); err != nil {
					t.Fatal(err)
				}
				return st
			}
		}
		return AnalysisState{State: "closed"}
	}
	if st := next(); st.State != "running" {
		t.Fatalf("first event %+v", st)
	}
	close(release)
	st := next()
	for st.State == "running" {
		st = next()
	}
	if st.State != "ready" {
		t.Fatalf("got %+v", st)
	}
	cancel()
	if st := next(); st.State != "closed" {
		t.Errorf("stream is still open: %+v", st)
	}
}

func TestRoutesEndpoint(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	var tree struct {
		Routes []struct {
			Entry analyzer.Entry
			Root  struct {
				Children []struct{ Symbol analyzer.Symbol }
			}
		}
		Deleted []analyzer.ChangedSymbol
	}
	f.get(t, "/api/routes", &tree)
	if len(tree.Routes) != 1 || tree.Routes[0].Entry.Label != "GET /" || tree.Routes[0].Root.Children[0].Symbol.ID != "m.A" || len(tree.Deleted) != 1 {
		t.Errorf("tree = %+v", tree)
	}
}

func TestContextEndpoint(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	var c contextResp
	f.get(t, "/api/context/a.go", &c)
	if len(c.Symbols) != 1 {
		t.Fatalf("symbols = %+v", c.Symbols)
	}
	s := c.Symbols[0]
	if s.Symbol.ID != "m.A" || s.Change != analyzer.Modified || s.CallersTotal != 31 || len(s.Callers) != 20 || s.Callers[0].Symbol.Test {
		t.Errorf("symbol = %+v", s)
	}
	if len(s.Calls) != 2 || s.Calls[1].Symbol.ID != "m.Caller2" || s.Calls[0].Symbol.ID != "m.Caller1" || s.Calls[0].Site.Line != 3 {
		t.Errorf("calls = %+v", s.Calls)
	}
	var empty contextResp
	if code := f.get(t, "/api/context/big.txt", &empty); code != 200 || empty.Symbols == nil {
		t.Errorf("no symbols: %d %+v", code, empty)
	}
}

func TestBlockDefinitionReferencesEndpoints(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	var b blockResp
	if f.get(t, "/api/block?symbol=m.A", &b); b.Text != "func A() int { return 2 }" || b.Symbol.ID != "m.A" {
		t.Errorf("block = %+v", b)
	}
	var d analyzer.Symbol
	if f.get(t, "/api/definition?path=a.go&line=3&col=6", &d); d.ID != "m.A" {
		t.Errorf("definition = %+v", d)
	}
	var plain, aliased definitionResp
	f.get(t, "/api/definition?path=a.go&line=3&col=6", &plain)
	f.get(t, "/api/definition?path=alias.go&line=1&col=1", &aliased)
	if plain.Alias != nil || aliased.ID != "m.T" || aliased.Alias == nil || aliased.Alias.ID != "m.A" {
		t.Errorf("alias: plain %+v, aliased %+v", plain, aliased)
	}
	var at *analyzer.Symbol
	if f.get(t, "/api/at?path=a.go&line=3", &at); at == nil || at.ID != "m.A" {
		t.Errorf("at = %+v", at)
	}
	if code := f.get(t, "/api/at?path=a.go&line=1", &at); code != 200 || at != nil {
		t.Errorf("nothing there: %d %+v", code, at)
	}
	for _, near := range []map[string]any{{"symbol": "m.A"}, {"path": "a.go", "line": 3}} {
		got := decode[map[string][]definitionResp](t, f.do(t, "POST", "/api/names", map[string]any{"names": []string{"A", "A", "nope"}, "near": near}))
		if len(got) != 1 || len(got["A"]) != 1 || got["A"][0].ID != "m.A" {
			t.Errorf("names near %v = %+v", near, got)
		}
	}
	if got := decode[map[string][]definitionResp](t, f.do(t, "POST", "/api/names", map[string]any{"names": []string{"A"}})); len(got) != 0 {
		t.Errorf("without a context: %+v", got)
	}
	if rec := f.do(t, "POST", "/api/names", "x"); rec.Code != 400 {
		t.Errorf("bad request: %d", rec.Code)
	}
	var fr fragmentResp
	f.get(t, "/api/fragment?path=a.go&line=3&col=6&toLine=3&toCol=6", &fr)
	if len(fr.Levels) != 1 || fr.Levels[0].Text != "A" || fr.Levels[0].Symbol != "m.A" || fr.Within == nil || fr.Within.ID != "m.A" {
		t.Errorf("fragment = %+v", fr)
	}
	if !fr.Levels[0].Declared {
		t.Error("the name in its own declaration is not marked as declared")
	}
	fr = fragmentResp{}
	f.get(t, "/api/fragment?path=a.go&line=1&col=2&toLine=1&toCol=2", &fr)
	if len(fr.Levels) != 1 || fr.Levels[0].Symbol != "m.A" || fr.Levels[0].Declared {
		t.Errorf("fragment of a use = %+v", fr)
	}
	fr = fragmentResp{}
	if f.get(t, "/api/fragment?path=big.txt&line=1&col=1&toLine=1&toCol=1", &fr); fr.Levels == nil || len(fr.Levels) != 0 {
		t.Errorf("not Go: %+v", fr)
	}
	var r referencesResp
	f.get(t, "/api/references?symbol=m.A", &r)
	if r.Total != 500 || len(r.Locations) != 2 || r.Locations[0].Text != "func A() int { return 2 }" || r.Locations[1].Text != "package b" {
		t.Errorf("references = %+v", r)
	}
	var im implementationsResp
	if f.get(t, "/api/implementations?symbol=m.A", &im); len(im.Symbols) != 2 || im.Symbols[0].ID != "m.B" || im.Unknown != "" {
		t.Errorf("implementations = %+v", im)
	}
	im = implementationsResp{}
	if f.get(t, "/api/implementations?symbol=m.None", &im); im.Symbols == nil || len(im.Symbols) != 0 || im.Unknown != "" {
		t.Errorf("without implementations: %+v", im)
	}
	if f.get(t, "/api/implementations?symbol=m.Broken", &im); im.Unknown != "no program" {
		t.Errorf("unknown implementations: %+v", im)
	}
	for url, want := range map[string]int{
		"/api/block?symbol=nope": 404, "/api/block?symbol=strings.ToUpper": 404,
		"/api/definition?path=a.go&line=1&col=1": 404, "/api/definition?path=a.go&line=x&col=1": 400,
		"/api/fragment?path=a.go&line=1": 400, "/api/fragment?path=gone.go&line=1&col=1&toLine=1&toCol=1": 404, "/api/fragment?path=old.txt&line=1&col=1&toLine=1&toCol=1": 404,
	} {
		if got := f.get(t, url, nil); got != want {
			t.Errorf("%s = %d, want %d", url, got, want)
		}
	}
}

func TestSymbolsEndpoint(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	var got []analyzer.Symbol
	if f.get(t, "/api/symbols?q=+a+", &got); len(got) != 1 || got[0].ID != "m.A" {
		t.Errorf("symbols = %+v, want m.A once and nothing of libraries", got)
	}
	if f.get(t, "/api/symbols?q=zz", &got); got == nil || len(got) != 0 {
		t.Errorf("no match = %+v, want an empty list", got)
	}
	if f.get(t, "/api/symbols?q=", &got); got == nil || len(got) != 0 {
		t.Errorf("empty query = %+v", got)
	}
}

func TestAnalysisRequiresToken(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	for _, url := range []string{"/api/analysis", "/api/analysis/events", "/api/routes", "/api/context/a.go", "/api/block", "/api/definition", "/api/references", "/api/implementations"} {
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != 401 {
			t.Errorf("%s = %d, want 401", url, w.Code)
		}
	}
}

func TestFollowAnalysis(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	f, _ := analyzing(t, stubAnalyzer{load: func(context.Context) error { close(started); <-release; return nil }})
	<-started // the stub has reported all its progress by now
	var seen []AnalysisState
	f.srv.FollowAnalysis(t.Context(), func(st AnalysisState) {
		if seen = append(seen, st); len(seen) == 1 {
			close(release)
		}
	})
	first, last := seen[0], seen[len(seen)-1]
	if first.State != "running" || first.Stage != "check" || first.Done != 1000 || first.Total != 1000 || first.StartedAt == 0 {
		t.Errorf("first = %+v", first)
	}
	if last.State != "ready" || last.StartedAt != first.StartedAt {
		t.Errorf("last = %+v", last)
	}
}

// keepingAnalyzer found a saved result and is asked to keep it.
type keepingAnalyzer struct {
	stubAnalyzer
	kept chan error
}

func (keepingAnalyzer) Load(context.Context, analyzer.Source, func(analyzer.Progress)) (analyzer.Status, error) {
	return analyzer.Status{Mode: analyzer.ModeFull, Cached: true}, nil
}
func (k keepingAnalyzer) Keep(ctx context.Context) {
	time.Sleep(50 * time.Millisecond)
	k.kept <- ctx.Err()
}

func TestAnalysisIsKeptEvenWhenStopped(t *testing.T) {
	k := keepingAnalyzer{kept: make(chan error, 1)}
	f, cancel := analyzing(t, k)
	if st := f.waitState(t, "ready"); !st.Cached {
		t.Errorf("state %+v", st)
	}
	cancel()
	f.srv.WaitAnalysis()
	select {
	case err := <-k.kept:
		if err != nil {
			t.Errorf("kept with a stopped context: %v", err)
		}
	default:
		t.Error("stopped without keeping the result")
	}
}

// alsoExported has a function nobody calls as an entry point too.
type alsoExported struct{ stubAnalyzer }

func (a alsoExported) EntryPoints() []analyzer.Entry {
	return append(a.stubAnalyzer.EntryPoints(), analyzer.Entry{Symbol: "m.A", Kind: analyzer.EntryExported, Tag: "api", Label: "m.A", Site: analyzer.Location{Path: "a.go", Line: 3}})
}

func TestContextMarksEntryPoints(t *testing.T) {
	f, _ := analyzing(t, alsoExported{})
	f.waitState(t, "ready")
	marks := func(path string) string {
		var c contextResp
		f.get(t, "/api/context/"+path, &c)
		var out []string
		for _, e := range c.Entries {
			out = append(out, fmt.Sprintf("%s %s:%d %s", e.Label, e.At, e.Line, e.Symbol.ID))
		}
		return strings.Join(out, "; ")
	}
	if got := marks("main.go"); got != "GET / site:7 m.Caller0" {
		t.Errorf("where it is registered: %q", got)
	}
	if got := marks("a/b/c.go"); got != "GET / handler:1 m.Caller0" {
		t.Errorf("what it runs: %q", got)
	}
	if got := marks("a.go"); got != "" { // exported functions are not registered anywhere
		t.Errorf("a plain function: %q", got)
	}
}

func TestSame(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	for query, want := range map[string]string{"path=a.go&line=3&col=6": "[{3 6 7}]", "path=b.go&line=1&col=1": "[]"} {
		var got []analyzer.Span
		if code := f.get(t, "/api/same?"+query, &got); code != 200 || got == nil || fmt.Sprint(got) != want {
			t.Errorf("%s: %d %v, want %s", query, code, got, want)
		}
	}
	if code := f.get(t, "/api/same?path=a.go&line=x&col=1", nil); code != 400 {
		t.Errorf("no number: %d", code)
	}
}

// withLibrary knows one file outside the repository.
type withLibrary struct {
	stubAnalyzer
	file string
}

func (a withLibrary) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	if id == "lib.Up" || id == "lib.Gone" {
		return analyzer.Symbol{ID: id, Loc: analyzer.Location{External: true, Path: "lib:x/" + string(id[4:]) + ".go", Line: 3}}, true
	}
	return a.stubAnalyzer.Symbol(id)
}

func (a withLibrary) Library(path string) (string, bool) {
	return map[string]string{"lib:x/Up.go": a.file, "lib:x/Gone.go": a.file + ".gone"}[path], strings.HasPrefix(path, "lib:x/")
}

func TestLibraryCode(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Up.go")
	if err := os.WriteFile(file, []byte("package x\n// Up is up.\nfunc Up() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ := analyzing(t, withLibrary{file: file})
	f.waitState(t, "ready")
	var b blockResp
	if code := f.get(t, "/api/block?symbol=lib.Up", &b); code != 200 || b.Doc != "Up is up." || b.Text != "// Up is up.\nfunc Up() {}" {
		t.Errorf("block: %d %+v", code, b)
	}
	var c contentResp
	if code := f.get(t, "/api/content/lib:x/Up.go?side=new", &c); code != 200 || !strings.HasPrefix(c.Text, "package x\n") {
		t.Errorf("content: %d %+v", code, c)
	}
	for _, url := range []string{"/api/block?symbol=lib.Gone", "/api/content/lib:x/Gone.go?side=new", "/api/content/lib:y.go?side=new", "/api/content/lib:" + file + "?side=new"} {
		if code := f.get(t, url, nil); code != 404 {
			t.Errorf("%s = %d, want 404", url, code)
		}
	}
}
