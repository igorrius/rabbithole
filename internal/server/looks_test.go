package server

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/looks"
)

func TestLooks(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{}, "opus")
	n := len(looks.Builtin())
	if got := decode[[]looks.Look](t, f.do(t, "GET", "/api/looks", nil)); len(got) != n || got[0].Own {
		t.Fatalf("%+v", got)
	}
	got := decode[[]looks.Look](t, f.do(t, "PUT", "/api/looks", looks.Look{Name: " Idempotent ", Text: "Twice."}))
	if len(got) != n+1 || got[n].Name != "Idempotent" || !got[n].Own || got[n].ID == "" {
		t.Fatalf("%+v", got)
	}
	own := got[n]
	own.Text = "Three times."
	if got := decode[[]looks.Look](t, f.do(t, "PUT", "/api/looks", own)); len(got) != n+1 || got[n].Text != "Three times." {
		t.Errorf("%+v", got)
	}
	for _, bad := range []looks.Look{{Name: "x"}, {ID: "security", Name: "x", Text: "y"}} {
		if rec := f.do(t, "PUT", "/api/looks", bad); rec.Code != 400 {
			t.Errorf("%+v: %d", bad, rec.Code)
		}
	}
	_, ev := ask(t, f, ts, `{"kind":"look","look":"`+own.ID+`"}`)
	if last := ev[len(ev)-1]; last.Kind != "done" || strings.Contains(last.Text, "---hints---") {
		t.Errorf("%+v", ev)
	}
	if _, ev := ask(t, f, ts, `{"kind":"look","look":"concurrency","cachedOnly":true}`); ev[len(ev)-1].Kind != "none" {
		t.Errorf("not asked for yet: %+v", ev)
	}
	if got := decode[[]looks.Look](t, f.do(t, "DELETE", "/api/looks/"+own.ID, nil)); len(got) != n {
		t.Errorf("%+v", got)
	}
}
