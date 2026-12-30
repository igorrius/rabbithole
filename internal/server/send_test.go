package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/store"
)

type fakeRequest struct {
	discussions func() ([]forge.Discussion, error)
	sent        []forge.Message
	fail        map[string]error // by a word of the text
	done        []string         // what happened to discussions
	refuse      error
}

func (f *fakeRequest) Discussions(context.Context) ([]forge.Discussion, error) {
	if f.discussions == nil {
		return nil, nil
	}
	return f.discussions()
}

func (f *fakeRequest) Send(_ context.Context, m forge.Message) (string, error) {
	for word, err := range f.fail {
		if strings.Contains(m.Body, word) {
			return "", err
		}
	}
	f.sent = append(f.sent, m)
	return fmt.Sprintf("https://x/7#note_%d", len(f.sent)), nil
}

func (f *fakeRequest) Resolve(_ context.Context, d forge.Discussion, resolved bool) error {
	f.done = append(f.done, fmt.Sprintf("%s %v", d.Thread, resolved))
	return f.refuse
}

func (f *fakeRequest) Reply(_ context.Context, d forge.Discussion, body string) error {
	f.done = append(f.done, d.ID+" "+body)
	return f.refuse
}

func (f *fakeRequest) Edit(_ context.Context, d forge.Discussion, body string) error {
	f.done = append(f.done, d.ID+" now "+body)
	return f.refuse
}

func (f *fakeRequest) FileLink(_, path string, line int) string {
	return fmt.Sprintf("https://x/%s#L%d", path, line)
}

type sending struct {
	Comments []outgoing `json:"comments"`
}

func TestSendComments(t *testing.T) {
	f := newFixture(t, nil)
	if f.get(t, "/api/send", nil) != 404 || f.do(t, "POST", "/api/send", sending{}).Code != 404 {
		t.Error("without a merge request nothing can be sent")
	}
	mr := &fakeRequest{}
	f.srv.d.Request = mr
	add := func(path, side string, line int, kind, body string) int64 {
		t.Helper()
		rec := f.do(t, "POST", "/api/comments", commentReq{Path: path, Side: side, Line: line, Kind: kind, Body: body})
		if rec.Code != 201 {
			t.Fatal(rec.Body)
		}
		return decode[store.Comment](t, rec).ID
	}
	added := add("a.go", "new", 3, "blocker", "Why two?")
	deleted := add("a.go", "old", 3, "remark", "It was right")
	far := add("a.go", "new", 99, "question", "And here?")
	settled := add("a.go", "new", 1, "remark", "Done")
	if rec := f.do(t, "PUT", fmt.Sprintf("/api/comments/%d/settled", settled), map[string]bool{"settled": true}); rec.Code != 204 {
		t.Fatal(rec.Body)
	}

	var preview []outgoing
	if code := f.get(t, "/api/send", &preview); code != 200 || len(preview) != 3 {
		t.Fatalf("%d, %+v", code, preview)
	}
	want := map[int64]outgoing{
		added:   {ID: added, Body: "**Blocker:** Why two?"},
		deleted: {ID: deleted, Body: "**Remark:** It was right"},
		far:     {ID: far, Body: "**Question:** [`a.go:99`](https://x/a.go#L99)\n\nAnd here?", General: true},
	}
	for _, o := range preview {
		if o.UpdatedAt.IsZero() {
			t.Errorf("no version of the text: %+v", o)
		}
		o.UpdatedAt = time.Time{}
		if o != want[o.ID] {
			t.Errorf("got %+v, want %+v", o, want[o.ID])
		}
	}
	if len(mr.sent) > 0 {
		t.Fatal("a preview has sent something")
	}

	post := func(ids ...int64) map[int64]sendResult {
		t.Helper()
		var in sending
		for _, id := range ids {
			in.Comments = append(in.Comments, want[id])
		}
		rec := f.do(t, "POST", "/api/send", in)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body)
		}
		out := map[int64]sendResult{}
		for _, r := range decode[[]sendResult](t, rec) {
			out[r.ID] = r
		}
		return out
	}

	// One that is refused does not stop the others; only what was chosen goes.
	mr.fail = map[string]error{"Why two?": forge.ErrRefused}
	got := post(added, deleted)
	if got[added].Error == "" || got[deleted].Link != "https://x/7#note_1" || len(mr.sent) != 1 {
		t.Errorf("%+v, sent %+v", got, mr.sent)
	}
	if l := mr.sent[0].Line; l == nil || l.OldNo != 3 || l.NewNo != 0 || l.Head != f.srv.d.Res.HeadSHA || mr.sent[0].Thread {
		t.Errorf("a deleted line: %+v", mr.sent[0])
	}

	// A problem with the way stops the rest.
	mr.fail = map[string]error{"Why two?": errors.New("no route")}
	if got := post(added, far); got[added].Error != "no route" || got[far].Error == "" || len(mr.sent) != 1 {
		t.Errorf("%+v, sent %+v", got, mr.sent)
	}

	// That try has arrived after all: it is found, not sent again. Neither is what was sent before.
	mr.fail = nil
	mr.discussions = func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Path: "a.go", Side: "new", Line: 3, Commit: f.srv.d.Res.HeadSHA, Notes: []forge.Note{{Body: "**Blocker:** Why two?\r\n", Link: "https://x/7#note_found"}}}}, nil
	}
	got = post(added, deleted, far)
	if got[added].Link != "https://x/7#note_found" || got[deleted].Link != "https://x/7#note_1" || got[far].Link != "https://x/7#note_2" || len(mr.sent) != 2 {
		t.Errorf("%+v, sent %+v", got, mr.sent)
	}
	if m := mr.sent[1]; m.Line != nil || !m.Thread {
		t.Errorf("a general question: %+v", m)
	}
	if post(added, deleted, far); len(mr.sent) != 2 {
		t.Error("sent twice")
	}
	var list []store.Comment
	if f.get(t, "/api/comments", &list); len(list) != 4 {
		t.Fatal(list)
	}
	for _, c := range list {
		if (c.Sent != nil) != (c.ID != settled) {
			t.Errorf("%+v", c)
		}
	}
	var there discussionsResp
	if f.get(t, "/api/discussions", &there); len(there.Discussions) != 1 || there.Discussions[0].Comment != added {
		t.Errorf("not known as mine: %+v", there)
	}

	mr.discussions = func() ([]forge.Discussion, error) { return nil, errors.New("no token") }
	if rec := f.do(t, "POST", "/api/send", sending{}); rec.Code != 502 || !strings.Contains(rec.Body.String(), "no token") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
