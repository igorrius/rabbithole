package server

import (
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// tracingAnalyzer knows two values that GET / writes, one of them through changed code.
type tracingAnalyzer struct{ stubAnalyzer }

func (tracingAnalyzer) Traces() bool { return true }

func (tracingAnalyzer) Flows() []analyzer.Flow {
	through := func(line int) []analyzer.Spot {
		return []analyzer.Spot{{Symbol: "m.Caller0", Path: "a/b/c.go", Line: 1}, {Symbol: "m.A", Path: "a.go", Line: line}}
	}
	check := analyzer.Check{Spot: analyzer.Spot{Symbol: "m.A", Path: "a.go", Line: 3}, Text: "n > 3"}
	weak := analyzer.Check{Spot: check.Spot, Text: "n != 0", Weak: true}
	return []analyzer.Flow{
		{Entry: "m.Caller0", Value: "count", Kind: "number", SQL: "writes a", Steps: through(3)},
		{Entry: "m.Caller0", Value: "name", SQL: "writes a", Steps: through(3), Checks: []analyzer.Check{weak, check}},
		{Entry: "m.Caller0", Value: "name", SQL: "reads b", Text: true, Steps: through(3), Checks: []analyzer.Check{check}},
		{Entry: "m.Caller0", Value: "far", SQL: "writes a", Steps: []analyzer.Spot{{Symbol: "m.A", Path: "far.go", Line: 1}}},
		{Entry: "m.Unknown", Value: "lost", SQL: "writes a", Steps: through(3)},
	}
}

// silentAnalyzer is one of a language whose values are not followed.
type silentAnalyzer struct{ tracingAnalyzer }

func (silentAnalyzer) Traces() bool { return false }

func TestInput(t *testing.T) {
	open := func(a analyzer.Analyzer) (got inputResp) {
		f := newFixture(t, nil)
		f.srv.d.Analyzer, f.srv.d.Source = a, stubSource{}
		if code := f.get(t, "/api/input", nil); code != 409 {
			t.Errorf("before the analysis: %d", code)
		}
		f.srv.StartAnalysis(t.Context())
		f.waitState(t, "ready")
		if code := f.get(t, "/api/input", &got); code != 200 {
			t.Fatalf("%d", code)
		}
		return got
	}
	got := open(tracingAnalyzer{})
	if !got.Known || !got.Partial || len(got.Routes) != 1 || got.Routes[0].Entries[0].Label != "GET /" || len(got.Routes[0].Values) != 2 {
		t.Fatalf("%+v", got)
	}
	name, count := got.Routes[0].Values[0], got.Routes[0].Values[1]
	if name.Name != "name" || len(name.Ends) != 2 || !name.Ends[0].Text || len(name.Checks) != 2 || name.Checks[0].Text != "n > 3" || name.Checks[0].Symbol.ID != "m.A" {
		t.Errorf("%+v", name)
	}
	if count.Kind != "number" || len(count.Ends[0].Steps) != 2 || count.Ends[0].Steps[1].Line != 3 {
		t.Errorf("%+v", count)
	}
	if got := open(silentAnalyzer{}); got.Known || len(got.Routes) != 0 {
		t.Errorf("one that has nothing to follow with: %+v", got)
	}
	if got := open(stubAnalyzer{}); got.Known || got.Routes == nil {
		t.Errorf("an analyzer that cannot tell: %+v", got)
	}
}
