package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/outside"
)

type markingAnalyzer struct{ stubAnalyzer }

func (markingAnalyzer) MarkerKinds() []analyzer.MarkerKind {
	return []analyzer.MarkerKind{{ID: "contract", Name: "Contract"}, {ID: "errors", Name: "Errors"}}
}

func (a markingAnalyzer) Markers(_ context.Context, files []diffparse.FileDiff, changed []analyzer.ChangedSymbol) ([]analyzer.Marker, error) {
	if len(files) == 0 || len(changed) == 0 {
		return nil, nil
	}
	return []analyzer.Marker{
		{Kind: "contract", Path: "a.go", Line: 3, Text: "A can now panic", Places: a.Callers("m.A")[1:]},
		{Kind: "errors", Path: "a.go", Line: 3, Text: "The error of work is ignored"},
	}, nil
}

func TestMarkers(t *testing.T) {
	f, _, _ := guideFixture(t, answering{}, "opus")
	f.srv.d.Analyzer, f.srv.d.Source = stubAnalyzer{}, stubSource{}
	f.srv.StartAnalysis(t.Context())
	f.waitState(t, "ready")
	get := func() (out markersResp) {
		t.Helper()
		rec := f.do(t, "GET", "/api/markers", nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out
	}
	if got := get(); len(got.Kinds) != len(outside.Kinds()) || len(got.Markers) != 0 {
		t.Errorf("an analyzer without markers: %+v", got)
	}

	f.srv.WaitAnalysis()
	f.srv.d.Analyzer = markingAnalyzer{}
	f.srv.markers = nil // an analyzer is never replaced otherwise
	got := get()
	if len(got.Kinds) != 2+len(outside.Kinds()) || !got.Kinds[0].On || len(got.Markers) != 2 {
		t.Fatalf("%+v", got)
	}
	m, other := got.Markers[0], got.Markers[1]
	if m.HunkID == "" || m.ID == other.ID || len(m.Places) != maxPlaces || m.Total != 30 || m.Places[0].Symbol.Name != "Caller0" || m.Done != "" {
		t.Errorf("%+v", m)
	}

	done := func(how string) {
		t.Helper()
		h := guidance.Hint{ID: m.ID, Path: m.Path, Line: m.Line, Kind: guidance.KindMarker, Text: m.Text}
		if rec := f.do(t, "PUT", "/api/hints/done", map[string]any{"hint": h, "done": how}); rec.Code != 204 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	done("dismissed")
	if got := get().Markers; got[0].Done != "dismissed" || got[1].Done != "" {
		t.Errorf("after it was dismissed: %+v", got)
	}
	// A note of the guide in the same words at the same line is something else.
	note := []guidance.Hint{{ID: "x", Path: m.Path, Line: m.Line, Kind: "risk", Text: m.Text}}
	if got := f.srv.guide.WithFinished(t.Context(), note); len(got) != 1 || got[0].Done != "" {
		t.Errorf("notes of the guide: %+v", got)
	}
	done("")
	if got := get().Markers; got[0].Done != "" {
		t.Errorf("brought back: %+v", got)
	}

	if rec := f.do(t, "PUT", "/api/markers", map[string]any{"off": []string{"errors"}}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k := get().Kinds; !k[0].On || k[1].On {
		t.Errorf("%+v", k)
	}
	if rec := f.do(t, "PUT", "/api/markers", map[string]any{"off": []string{"nothing"}}); rec.Code != 400 {
		t.Errorf("unknown kind: %d", rec.Code)
	}
}
