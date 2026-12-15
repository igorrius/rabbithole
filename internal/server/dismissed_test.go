package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestADismissedNoteStaysAway(t *testing.T) {
	note := func(text string) string {
		return fmt.Sprintf("\n---hints---\n"+`[{"path":"a.go","line":3,"kind":"security","text":%q}]`, text)
	}
	f, ts, _ := guideFixture(t, answering{answer: "One." + note("Anyone can call this without a token.")}, "opus")
	hint := func(body string) guidance.Hint {
		t.Helper()
		_, ev := ask(t, f, ts, body)
		last := ev[len(ev)-1]
		if last.Kind != "done" || len(last.Hints) != 1 {
			t.Fatalf("%+v", ev)
		}
		return last.Hints[0]
	}
	h := hint(`{"kind": "overview"}`)
	if h.Done != "" {
		t.Fatalf("%+v", h)
	}
	if rec := f.do(t, "PUT", "/api/hints/done", map[string]any{"hint": h, "done": "dismissed"}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if h := hint(`{"kind": "overview", "cachedOnly": true}`); h.Done != "dismissed" {
		t.Errorf("after loading the page again: %+v", h)
	}
	f.srv.d.Providers = providersOf(answering{answer: "Two." + note("Without a token anyone may call it.")})
	again := hint(`{"kind": "overview", "again": true}`)
	if again.ID == h.ID || again.Done != "dismissed" {
		t.Errorf("in other words: %+v", again)
	}
	if rec := f.do(t, "PUT", "/api/hints/done", map[string]any{"hint": again, "done": ""}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if h := hint(`{"kind": "overview", "cachedOnly": true}`); h.Done != "" {
		t.Errorf("brought back: %+v", h)
	}
	if rec := f.do(t, "PUT", "/api/hints/done", map[string]any{"hint": h, "done": "eaten"}); rec.Code != 400 {
		t.Errorf("unknown: %d", rec.Code)
	}
}

// While the guide checks, the reviewer goes on working.
func TestCheckLeavesChangedCommentsAlone(t *testing.T) {
	f, _, _ := guideFixture(t, answering{}, "opus")
	var ids []int64
	for range 3 {
		c, err := f.srv.d.Store.AddComment(t.Context(), store.Comment{Key: f.srv.key, HeadSHA: f.srv.d.Res.MergeBaseSHA, Path: "a.go", Side: "new", Line: 1, Kind: "blocker", Body: "x"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	p := meanwhile{answering{
		stubProvider: stubProvider{new(guide.Access)},
		answer:       fmt.Sprintf(`[{"id":%d,"status":"fixed"},{"id":%d,"status":"fixed"},{"id":%d,"status":"fixed"}]`, ids[0], ids[1], ids[2]),
	}, func() {
		time.Sleep(2 * time.Millisecond)
		if _, err := f.srv.d.Store.UpdateComment(t.Context(), ids[0], "blocker", "something else"); err != nil {
			t.Error(err)
		}
		if err := f.srv.d.Store.SettleComment(t.Context(), ids[1], f.srv.d.Res.HeadSHA, false); err != nil {
			t.Error(err)
		}
	}}
	f.srv.d.Providers = func(config.Config) []guide.Provider { return []guide.Provider{p} }
	got := map[int64]*store.Check{}
	for _, c := range decode[checkResp](t, f.do(t, "POST", "/api/comments/check", nil)).Comments {
		got[c.ID] = c.Check
	}
	if got[ids[0]] != nil {
		t.Errorf("about a text that is not there any more: %+v", got[ids[0]])
	}
	if c := got[ids[1]]; c == nil || c.Status != store.StatusOpen || c.By != store.ByReviewer {
		t.Errorf("the reviewer has decided: %+v", c)
	}
	if c := got[ids[2]]; c == nil || c.Status != store.StatusFixed {
		t.Errorf("%+v", c)
	}
}

// meanwhile does something while the provider answers.
type meanwhile struct {
	answering
	do func()
}

func (p meanwhile) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	p.do()
	return p.answering.Run(ctx, a, r, on)
}
