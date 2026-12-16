package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/history"
)

func (markingAnalyzer) Measures(changed []analyzer.ChangedSymbol) map[analyzer.SymbolID]analyzer.Measure {
	return map[analyzer.SymbolID]analyzer.Measure{"m.A": {Branches: 5, Untested: true, Touches: []string{"money"}}}
}

func TestStart(t *testing.T) {
	f, _ := analyzing(t, markingAnalyzer{})
	f.waitState(t, "ready")
	var got []struct {
		Name, Level string
		Reasons     []string
		HunkIDs     []string `json:"hunkIds"`
	}
	if code := f.get(t, "/api/start", &got); code != 200 || len(got) != 1 {
		t.Fatalf("%d %+v", code, got)
	}
	a := got[0]
	// Of the 30 callers one is an entry point; the test is not counted.
	for _, want := range []string{"used in 30 other places", "no test reaches it", "touches money", "⚑ Contract, Errors", "runs from GET /", "5 branches"} {
		if !strings.Contains(strings.Join(a.Reasons, "; "), want) {
			t.Errorf("no %q in %q", want, a.Reasons)
		}
	}
	if a.Name != "A" || a.Level != "high" || len(a.HunkIDs) == 0 {
		t.Errorf("%+v", a)
	}
}

func TestCompanionsWithoutHistory(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(t, "GET", "/api/companions", nil)
	var got []history.Companion
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != 200 || err != nil || got == nil || len(got) != 0 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
