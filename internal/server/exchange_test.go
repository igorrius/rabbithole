package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/store"
)

// numbered is a file with a line for each number, and other lines after some of them.
func numbered(from, to int, after map[int]string) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		if x, ok := after[-i]; ok { // instead of it
			b.WriteString(x)
			continue
		}
		fmt.Fprintf(&b, "line %d\n%s", i, after[i])
	}
	return b.String()
}

// commit writes files to a branch of the fixture.
func (f *fixture) commit(t *testing.T, branch string, files map[string]string) {
	t.Helper()
	dir := f.srv.d.Git.Root
	git(t, dir, "checkout", "-q", branch)
	write(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "more")
}

// next is the review after new commits.
func (f *fixture) next(t *testing.T) *fixture {
	t.Helper()
	res, err := gitx.Resolve(t.Context(), f.srv.d.Git, gitx.Range{BaseRef: "main", HeadRef: "feat"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := f.srv.d
	d.Res = res
	s, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{srv: s, h: s.Handler(), token: s.Token()}
}

func (f *fixture) comment(t *testing.T, path, side string, line int, body string) int64 {
	t.Helper()
	rec := f.do(t, "POST", "/api/comments", commentReq{Path: path, Side: side, Line: line, Kind: "remark", Body: body})
	if rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	return decode[store.Comment](t, rec).ID
}

func (f *fixture) list(t *testing.T) map[string]store.Comment {
	t.Helper()
	out := map[string]store.Comment{}
	for _, c := range decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil)) {
		out[c.Body] = c
	}
	return out
}

func (f *fixture) preview(t *testing.T) map[int64]outgoing {
	t.Helper()
	out := map[int64]outgoing{}
	for _, o := range decode[[]outgoing](t, f.do(t, "GET", "/api/send", nil)) {
		out[o.ID] = o
	}
	return out
}

func (f *fixture) send(t *testing.T, list ...outgoing) []sendResult {
	t.Helper()
	return decode[[]sendResult](t, f.do(t, "POST", "/api/send", sending{list}))
}

func TestTextsDoNothing(t *testing.T) {
	for text, want := range map[string]string{
		"/close":                         `\/close`,
		"Clash:\n/label ~x\n/api/x\n /y": "Clash:\n\\/label ~x\n/api/x\n /y",
		"```\n/close\n```\n/close":       "```\n/close\n```\n\\/close",
		"~~~~\n~~~\n/close\n~~~~\n/done": "~~~~\n~~~\n/close\n~~~~\n\\/done",
		"a/close or /close":              "a/close or /close",
	} {
		if got := asText(text); got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
	f := newFixture(t, nil)
	for text, want := range map[string]string{
		"```go\nx\n```": "**Remark:**\n\n```go\nx\n```",
		"- a\n- b":      "**Remark:**\n\n- a\n- b",
		"1. a":          "**Remark:**\n\n1. a",
		"> a":           "**Remark:**\n\n> a",
		"-1 is wrong":   "**Remark:** -1 is wrong",
		"#12 again":     "**Remark:** #12 again",
	} {
		if got := f.srv.message(t.Context(), store.Comment{Kind: "remark"}, text, false); got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}

func TestDeletedLinesAfterNewCommits(t *testing.T) {
	f := newFixture(t, nil)
	f.commit(t, "main", map[string]string{"long.txt": numbered(1, 40, nil), "was.txt": numbered(100, 140, nil)})
	dir := f.srv.d.Git.Root
	git(t, dir, "checkout", "-q", "feat")
	git(t, dir, "rebase", "-q", "main")
	git(t, dir, "mv", "was.txt", "is.txt")
	f.commit(t, "feat", map[string]string{"long.txt": numbered(1, 40, map[int]string{-20: "", -30: ""}), "is.txt": numbered(100, 140, map[int]string{-120: ""})})
	f = f.next(t)
	first := f.srv.d.Res
	mr := &fakeRequest{}
	f.srv.d.Request = mr
	stays := f.comment(t, "long.txt", "old", 20, "stays")
	f.comment(t, "long.txt", "old", 30, "restored")
	f.comment(t, "is.txt", "old", 21, "renamed")

	check := func(f *fixture, want map[string]string) {
		t.Helper()
		for name, c := range f.list(t) {
			if got := fmt.Sprintf("%s:%d %v", c.Path, c.Line, c.Outdated); got != want[name] {
				t.Errorf("%s is at %s, want %s", name, got, want[name])
			}
		}
	}

	// A commit that does not touch them.
	f.commit(t, "feat", map[string]string{"new.txt": "x\n"})
	f = f.next(t)
	check(f, map[string]string{"stays": "long.txt:20 false", "restored": "long.txt:30 false", "renamed": "is.txt:21 false"})
	if p := f.preview(t)[stays]; p.General {
		t.Errorf("a line that is still deleted: %+v", p)
	}

	// The target has three lines more on top, and one deletion was taken back.
	top := "a\nb\nc\n"
	f.commit(t, "main", map[string]string{"long.txt": top + numbered(1, 40, nil)})
	git(t, dir, "checkout", "-q", "feat")
	git(t, dir, "rebase", "-q", "main")
	f.commit(t, "feat", map[string]string{"long.txt": top + numbered(1, 40, map[int]string{-20: ""})})
	f = f.next(t)
	check(f, map[string]string{"stays": "long.txt:23 false", "restored": "long.txt:33 true", "renamed": "is.txt:21 false"})

	// Discussions there know their base.
	on := func(id string, line int, base string) forge.Discussion {
		return forge.Discussion{ID: id, Path: "long.txt", Side: "old", Line: line, Commit: first.HeadSHA, Base: base, Notes: []forge.Note{{Body: id}}}
	}
	mr.discussions = func() ([]forge.Discussion, error) {
		return []forge.Discussion{on("there", 20, first.MergeBaseSHA), on("back", 30, first.MergeBaseSHA), on("bad", 20, "--output=x")}, nil
	}
	want := map[string]string{"there": "23 false", "back": "33 true", "bad": "0 true"}
	for _, d := range decode[discussionsResp](t, f.do(t, "GET", "/api/discussions", nil)).Discussions {
		if got := fmt.Sprintf("%d %v", d.Line, d.Outdated); got != want[d.ID] {
			t.Errorf("%s: %s, want %s", d.ID, got, want[d.ID])
		}
	}
}

// commitLink shows the commit in links, too.
type commitLink struct{ *fakeRequest }

func (commitLink) FileLink(commit, path string, line int) string {
	return fmt.Sprintf("%s/%s#L%d", commit, path, line)
}

func TestChangedLinesAreLinkedWhereTheyWere(t *testing.T) {
	f := newFixture(t, nil)
	f.srv.d.Request = commitLink{&fakeRequest{}}
	was := f.srv.d.Res
	gone := f.comment(t, "a/b/c.go", "new", 1, "gone")
	changed := f.comment(t, "a.go", "new", 3, "changed")
	git(t, f.srv.d.Git.Root, "rm", "-q", "a/b/c.go")
	f.commit(t, "feat", map[string]string{"a.go": "// More.\n\npackage a\n\nfunc A() int { return 3 }\n"})
	f = f.next(t)
	got := f.preview(t)
	for id, place := range map[int64]string{gone: "[`a/b/c.go:1`](" + was.HeadSHA + "/a/b/c.go#L1)", changed: "[`a.go:3`](" + was.HeadSHA + "/a.go#L3)"} {
		if !got[id].General || !strings.Contains(got[id].Body, place) {
			t.Errorf("%+v, want %s", got[id], place)
		}
	}
}

// A part of the branch is in the target already, but GitLab still compares with the base of the last push.
func TestLinesAgainstAnotherBase(t *testing.T) {
	f := newFixture(t, nil)
	f.commit(t, "main", map[string]string{"long.txt": numbered(1, 60, nil)})
	dir := f.srv.d.Git.Root
	git(t, dir, "checkout", "-q", "feat")
	git(t, dir, "rebase", "-q", "main")
	base := f.next(t).srv.d.Res.MergeBaseSHA
	first := numbered(1, 60, map[int]string{10: "added\n"})
	f.commit(t, "feat", map[string]string{"long.txt": first})
	git(t, dir, "branch", "-f", "main", "feat")
	f.commit(t, "feat", map[string]string{"long.txt": strings.Replace(strings.Replace(first, "line 14\n", "line fourteen\n", 1), "line 50\n", "", 1)})
	f = f.next(t)
	if f.srv.d.Res.MergeBaseSHA == base {
		t.Fatal("the base has not moved")
	}
	at := func(side string, line int) string {
		l := f.srv.lineOf(store.Comment{Path: "long.txt", Side: side, Line: line})
		if l == nil {
			t.Fatalf("line %d is not in the diff", line)
		}
		got, err := l.Against(t.Context(), base)
		if err != nil {
			return "none"
		}
		return fmt.Sprintf("%d %d", got.OldNo, got.NewNo)
	}
	for _, x := range []struct {
		side string
		line int
		want string
	}{
		{"new", 15, "0 15"},  // changed in the last commit
		{"new", 16, "15 16"}, // unchanged in both
		{"new", 49, "48 49"}, // the same, far from the first change
		{"old", 51, "50 0"},  // deleted in the last commit
	} {
		if got := at(x.side, x.line); got != x.want {
			t.Errorf("%s %d: %s, want %s", x.side, x.line, got, x.want)
		}
	}
	l := f.srv.lineOf(store.Comment{Path: "long.txt", Side: "new", Line: 15})
	if _, err := l.Against(t.Context(), "--output=x"); err == nil {
		t.Error("the answer of the server became an option of git")
	}
}

func TestReplyThatHasArrived(t *testing.T) {
	f := newFixture(t, nil)
	notes := []forge.Note{{Body: "Once"}}
	mr := &fakeRequest{refuse: errors.New("EOF")}
	mr.discussions = func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Notes: slices.Clone(notes)}}, nil
	}
	f.srv.d.Request = mr
	reply := func() int {
		return f.do(t, "POST", "/api/discussions/d/replies", map[string]string{"body": "Once"}).Code
	}
	twice := func() []int { return []int{reply(), reply()} }
	if !slices.Equal(twice(), []int{502, 502}) || len(mr.done) != 2 { // the text of before is another message
		t.Errorf("%q", mr.done)
	}
	notes = append(notes, forge.Note{Body: "Once"})
	f = f.next(t) // also after new commits
	if reply() != 204 || len(mr.done) != 2 {
		t.Errorf("sent again: %q", mr.done)
	}
	mr.refuse = nil
	if reply() != 204 || len(mr.done) != 3 { // meant this time
		t.Errorf("not sent: %q", mr.done)
	}
	mr.refuse = fmt.Errorf("no: %w", forge.ErrRefused)
	if !slices.Equal(twice(), []int{502, 502}) || len(mr.done) != 5 {
		t.Errorf("a refusal is no reason to look for it: %q", mr.done)
	}
}

// switching sends slowly: the review is switched to new commits meanwhile.
type switching struct {
	*fakeRequest
	stop context.CancelFunc
}

func (s switching) Send(ctx context.Context, m forge.Message) (string, error) {
	s.stop()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.fakeRequest.Send(ctx, m)
}

func TestSendingGoesOnAfterSwitching(t *testing.T) {
	f := newFixture(t, nil)
	version, stop := context.WithCancel(t.Context())
	f.srv.StartGuide(version, "http://x")
	mr := &fakeRequest{}
	f.srv.d.Request = switching{mr, stop}
	f.comment(t, "a.go", "new", 3, "one")
	f.comment(t, "a.go", "new", 1, "two")
	var all []outgoing
	for _, o := range f.preview(t) {
		all = append(all, o)
	}
	for _, r := range f.send(t, all...) {
		if r.Error != "" {
			t.Errorf("%+v", r)
		}
	}
	if len(mr.sent) != 2 {
		t.Errorf("%d sent", len(mr.sent))
	}
	f.srv.WaitGuide()

	// It ends with rabbithole.
	ctx, end := context.WithCancel(t.Context())
	end()
	got, done := NewOutbox(ctx).open(t.Context())
	defer done()
	<-got.Done()
}

func TestWhatIsThereIsFoundAtItsPlace(t *testing.T) {
	f := newFixture(t, nil)
	was := f.srv.d.Res.HeadSHA
	mr := &fakeRequest{}
	f.srv.d.Request = mr
	added, deleted := f.comment(t, "a.go", "new", 3, "Same"), f.comment(t, "a.go", "old", 3, "Same")
	twin := f.comment(t, "a.go", "new", 3, "Same")
	f.commit(t, "feat", map[string]string{"a.go": "// More.\npackage a\n\nfunc A() int { return 2 }\n"})
	mr.discussions = func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Path: "a.go", Side: "new", Line: 3, Commit: was, Notes: []forge.Note{{Body: "**Remark:** Same", Link: "https://x/7#note_there"}}}}, nil
	}
	f = f.next(t)
	p := f.preview(t)
	got := f.send(t, p[added], p[deleted], p[twin])
	if got[0].Link != "https://x/7#note_there" || got[1].Link != "https://x/7#note_1" || got[2].Link != "https://x/7#note_2" || len(mr.sent) != 2 {
		t.Errorf("%+v", got)
	}

	// The link may be written in another way.
	mr.discussions = func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Notes: []forge.Note{{Body: "x", Link: "https://X/7#note_there"}}}}, nil
	}
	if d := decode[discussionsResp](t, f.do(t, "GET", "/api/discussions", nil)).Discussions; d[0].Comment != added {
		t.Errorf("%+v", d)
	}
}

// edited has a comment that is in the merge request and was edited here since.
func edited(t *testing.T) (f *fixture, mr *fakeRequest, id int64, there *forge.Discussion) {
	t.Helper()
	f = newFixture(t, nil)
	mr = &fakeRequest{}
	f.srv.d.Request = mr
	id = f.comment(t, "a.go", "new", 3, "Old")
	f.send(t, f.preview(t)[id])
	there = &forge.Discussion{ID: "d", Path: "a.go", Side: "new", Line: 3, Commit: f.srv.d.Res.HeadSHA, Notes: []forge.Note{{ID: "1", Body: "**Remark:** Old", Link: "https://x/7#note_1"}}}
	mr.discussions = func() ([]forge.Discussion, error) { return []forge.Discussion{*there}, nil }
	f.edit(t, id, "New\n/close")
	return f, mr, id, there
}

func (f *fixture) edit(t *testing.T, id int64, body string) {
	t.Helper()
	if rec := f.do(t, "PATCH", fmt.Sprintf("/api/comments/%d", id), map[string]string{"kind": "remark", "body": body}); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
}

func (f *fixture) sent(t *testing.T, id int64) *store.Sent {
	t.Helper()
	for _, c := range f.list(t) {
		if c.ID == id {
			return c.Sent
		}
	}
	return nil
}

func TestEditedCommentIsUpdated(t *testing.T) {
	f, mr, id, there := edited(t)
	o := f.preview(t)[id]
	if o.There != "**Remark:** Old" || o.Body != "**Remark:** New\n\\/close" || o.Problem != "" || len(mr.done) != 0 {
		t.Fatalf("%+v, %q", o, mr.done)
	}

	mr.refuse = fmt.Errorf("no: %w", forge.ErrRefused)
	if got := f.send(t, o)[0]; got.Error == "" || got.Updated || !f.sent(t, id).Changed {
		t.Errorf("refused: %+v", got)
	}
	mr.refuse, mr.done = nil, nil
	if got := f.send(t, o)[0]; got.Error != "" || !got.Updated || got.Link != "https://x/7#note_1" || !slices.Equal(mr.done, []string{"d now " + o.Body}) || len(mr.sent) != 1 {
		t.Errorf("%+v, %q", got, mr.done)
	}
	if s := f.sent(t, id); s == nil || s.Changed {
		t.Errorf("still edited: %+v", s)
	}
	there.Notes[0].Body = o.Body
	if o := f.preview(t)[id]; o.There != "" {
		t.Errorf("offered again: %+v", o)
	}
	if f.send(t, o); len(mr.done) != 1 || len(mr.sent) != 1 {
		t.Errorf("written twice: %q", mr.done)
	}
}

// The place there stays as it is, wherever the line is now.
func TestUpdateKeepsItsForm(t *testing.T) {
	f, _, id, there := edited(t)
	f.commit(t, "feat", map[string]string{"a.go": "package a\n\nfunc A() int { return 3 }\n"})
	f = f.next(t)
	if o := f.preview(t)[id]; o.General || strings.Contains(o.Body, "https://x/") {
		t.Errorf("on a line there: %+v", o)
	}
	there.Path, there.Side, there.Line = "", "", 0
	if o := f.preview(t)[id]; !o.General || !strings.Contains(o.Body, "https://x/a.go#L3") {
		t.Errorf("a general one there: %+v", o)
	}
}

func TestUpdateLosesNothing(t *testing.T) {
	f, mr, id, there := edited(t)
	o := f.preview(t)[id]

	// Edited on the website after the reviewer has looked.
	there.Notes[0].Body = "**Remark:** Edited there"
	if got := f.send(t, o)[0]; !strings.Contains(got.Error, "changed there") || len(mr.done) != 0 {
		t.Errorf("%+v, %q", got, mr.done)
	}
	if o = f.preview(t)[id]; o.There != "**Remark:** Edited there" {
		t.Errorf("%+v", o)
	}

	// Edited here after the reviewer has looked: what was seen is written, the rest is still to do.
	f.edit(t, id, "Newer")
	if got := f.send(t, o)[0]; !got.Updated || !f.sent(t, id).Changed {
		t.Errorf("%+v", got)
	}

	// A window that does not know that it is there already.
	mr.done = nil
	o = f.preview(t)[id]
	o.There = ""
	if got := f.send(t, o)[0]; got.Error == "" || len(mr.done)+len(mr.sent) != 1 {
		t.Errorf("%+v, %q", got, mr.done)
	}

	// The answer to an update was lost.
	o = f.preview(t)[id]
	there.Notes[0].Body = o.Body
	if got := f.send(t, o)[0]; got.Error != "" || len(mr.done) != 0 || f.sent(t, id).Changed {
		t.Errorf("%+v, %q", got, mr.done)
	}

	// Changed back here, or the same was done there: nothing is left to do.
	f.edit(t, id, "Same")
	there.Notes[0].Body = "**Remark:** Same"
	if o = f.preview(t)[id]; o.There != "" || o.Problem != "" || f.sent(t, id).Changed {
		t.Errorf("%+v", o)
	}

	f.edit(t, id, "Gone")
	o = f.preview(t)[id]
	mr.discussions = nil
	if got := f.send(t, o)[0]; got.Error == "" || len(mr.done) != 0 {
		t.Errorf("deleted there: %+v", got)
	}
	if o = f.preview(t)[id]; o.Problem == "" || o.There != "" {
		t.Errorf("deleted there: %+v", o)
	}
	other := f.comment(t, "a.go", "new", 1, "Other")
	mr.discussions = func() ([]forge.Discussion, error) { return nil, errors.New("no token") }
	if p := f.preview(t); p[id].Problem != "no token" || p[other].Problem != "" {
		t.Errorf("%+v", p)
	}
}
