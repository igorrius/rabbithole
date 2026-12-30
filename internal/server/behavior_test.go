package server

import (
	"context"
	"errors"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// reachingAnalyzer says what GET / does.
type reachingAnalyzer struct {
	stubAnalyzer
	does string
}

func (a reachingAnalyzer) Effects(analyzer.SymbolID) []analyzer.Effect {
	return []analyzer.Effect{{Kind: "database", Text: a.does, At: symA, Line: 3}}
}

func TestBehavior(t *testing.T) {
	open := func(base analyzer.Analyzer) *fixture {
		f := newFixture(t, nil)
		f.srv.d.Analyzer, f.srv.d.Source = reachingAnalyzer{does: "writes orders"}, stubSource{}
		f.srv.d.Base = func() (analyzer.Analyzer, analyzer.Source) { return base, stubSource{} }
		f.srv.StartAnalysis(t.Context())
		f.waitState(t, "ready")
		return f
	}
	var got behaviorResp
	if code := open(reachingAnalyzer{does: "reads orders"}).get(t, "/api/behavior", &got); code != 200 || len(got.Routes) != 1 || !got.Compared {
		t.Fatalf("%d %+v", code, got)
	}
	if r := got.Routes[0]; r.Entry.Label != "GET /" || r.Gained[0].Text != "writes orders" || r.Lost[0].Text != "reads orders" {
		t.Errorf("%+v", r)
	}
	if code := open(reachingAnalyzer{stubAnalyzer: stubAnalyzer{load: func(context.Context) error { return errors.New("broken") }}}).get(t, "/api/behavior", nil); code != 500 {
		t.Errorf("a broken base: %d", code)
	}
	got = behaviorResp{}
	if code := open(stubAnalyzer{}).get(t, "/api/behavior", &got); code != 200 || got.Routes == nil || len(got.Routes) != 0 || got.Compared {
		t.Errorf("an analyzer that cannot tell: %d %+v", code, got)
	}
}
