package guidance

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

// parse builds a diff of two lines of context from a compact form.
func parse(t *testing.T, raw string) []diffparse.FileDiff {
	t.Helper()
	f, err := diffparse.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const delta = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -4,5 +4,7 @@
 four
 five
+new
+new
 six
-seven
+seven!
 eight
diff --git a/old.go b/new.go
similarity index 90%
rename from old.go
rename to new.go
diff --git a/gone.go b/gone.go
deleted file mode 100644
--- a/gone.go
+++ /dev/null
@@ -1,1 +0,0 @@
-x
`

func TestFollow(t *testing.T) {
	d := parse(t, delta)
	for _, tt := range []struct {
		path string
		line int
		to   string
		at   int
		ok   bool
	}{
		{"a.go", 2, "a.go", 2, true}, {"a.go", 5, "a.go", 5, true}, {"a.go", 6, "a.go", 8, true}, {"a.go", 7, "a.go", 9, false},
		{"a.go", 8, "a.go", 10, true}, {"a.go", 50, "a.go", 52, true}, {"old.go", 3, "new.go", 3, true}, {"gone.go", 1, "", 0, false}, {"same.go", 9, "same.go", 9, true},
	} {
		if to, at, ok := diffparse.Follow(d, tt.path, tt.line); to != tt.to || at != tt.at || ok != tt.ok {
			t.Errorf("%s:%d: %s:%d %v", tt.path, tt.line, to, at, ok)
		}
	}
}

// scripted answers with a fixed text.
type scripted struct {
	runner
	text string
}

func (r *scripted) Run(ctx context.Context, a guide.Access, q guide.Request, on func(guide.Event)) (guide.Answer, error) {
	_, err := r.runner.Run(ctx, a, q, on)
	return guide.Answer{Text: r.text}, err
}

// reviewed returns a service for the commit "head" in a review that has been looked at for "before".
func reviewed(t *testing.T, r guide.Runner, between string, files []diffparse.FileDiff) (*Service, Settings) {
	t.Helper()
	s := service(t, &runner{})
	s.d.Review = store.ReviewKey{BaseRef: "main", HeadRef: "feature"}
	s.d.Tools.Files = files
	s.d.Delta = func(_ context.Context, from string) ([]diffparse.FileDiff, error) {
		if from != "before" {
			return nil, errors.New("unknown commit " + from)
		}
		return parse(t, between), nil
	}
	set := with(&runner{})
	set.Runner = r
	old := s.result(Question{Kind: KindOverview}, set, "It was so.\n"+hintsMark+`[{"path":"a.go","line":6,"kind":"risk","text":"six"},{"path":"a.go","line":7,"kind":"security","text":"seven"}]`)
	old.Head = "before"
	if err := s.d.Store.SaveResult(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	return s, set
}

func bigChange() []diffparse.FileDiff {
	h := diffparse.Hunk{ID: "h"}
	for i := range 100 {
		h.Lines = append(h.Lines, diffparse.Line{Kind: diffparse.KindAdd, NewNo: i + 1, Text: "x"})
	}
	return []diffparse.FileDiff{{NewPath: "a.go", Status: diffparse.StatusAdded, Added: 100, Hunks: []diffparse.Hunk{h}}}
}

func TestOverviewIsUpdatedForNewCommits(t *testing.T) {
	r := &scripted{text: "It is so now.\n" + hintsMark + `[{"keep":1},{"path":"a.go","line":6,"kind":"question","text":"new one"},{"keep":2},{"keep":9},{"keep":-1}]`}
	s, set := reviewed(t, r, delta, bigChange())
	if _, err := s.Cached(t.Context(), Question{Kind: KindOverview}, set); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old answer does not fit the new code: %v", err)
	}
	a, err := s.Ask(t.Context(), Question{Kind: KindOverview}, set, func(guide.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	p := r.requests[0].Prompt
	for _, want := range []string{"It was so.", "1. [risk] a.go:8 six", "2. [security] a.go:9 seven (the code here has changed)", "+seven!", "New since then", "New commits"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
	text, hints := SplitHints(a, s.d.Tools.Files)
	// Note 1 has moved with its line, note 2 was on a line that is gone.
	if text != "It is so now." || len(hints) != 2 || hints[0].Line != 8 || hints[0].Text != "six" || hints[1].Text != "new one" {
		t.Errorf("%q %+v", text, hints)
	}
	if _, was := SplitHints("x"+hintsMark+`[{"path":"a.go","line":6,"kind":"risk","text":"six"}]`, s.d.Tools.Files); was[0].ID != hints[0].ID {
		t.Error("a dismissed note would come back")
	}
	saved, err := s.d.Store.LatestResult(t.Context(), "base", "head", "overview", "")
	if err != nil || saved.BuiltOn != "before" || saved.Text != a {
		t.Errorf("%+v, %v", saved, err)
	}
}

func TestFullOverviewWhenItPays(t *testing.T) {
	small := bigChange()
	small[0].Added = 3 // the new commits are most of the change
	for name, tt := range map[string]struct {
		files   []diffparse.FileDiff
		again   bool
		between string
	}{"on request": {bigChange(), true, delta}, "mostly new": {small, false, delta}} {
		r := &scripted{text: "Anew."}
		s, set := reviewed(t, r, tt.between, tt.files)
		if a, err := s.Ask(t.Context(), Question{Kind: KindOverview, Again: tt.again}, set, func(guide.Event) {}); err != nil || a != "Anew." || strings.Contains(r.requests[0].Prompt, "It was so.") {
			t.Errorf("%s: %q, %v", name, a, err)
		}
	}
}

// A merge of other work, or an amended message, changes nothing in what was said.
func TestUnrelatedCommitsCostNothing(t *testing.T) {
	const elsewhere = "diff --git a/z.go b/z.go\n--- a/z.go\n+++ b/z.go\n@@ -1,1 +1,1 @@\n-a\n+b\n"
	for name, between := range map[string]string{"nothing": "", "other files": elsewhere} {
		r := &scripted{text: "Anew."}
		s, set := reviewed(t, r, between, bigChange())
		if name == "other files" {
			s.d.Base = "newer base"
		}
		c, err := s.Cached(t.Context(), Question{Kind: KindOverview}, set)
		if err != nil || !strings.HasPrefix(c.Text, "It was so.") || r.calls.Load() != 0 {
			t.Errorf("%s: %+v, %v", name, c, err)
		}
		if _, hints := SplitHints(c.Text, s.d.Tools.Files); len(hints) != 2 {
			t.Errorf("%s: %+v", name, hints)
		}
	}
}

type placed struct {
	analyzer.Analyzer
	loc analyzer.Location
}

func (p placed) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	return analyzer.Symbol{ID: id, Loc: p.loc}, true
}

func TestExplanationOfUnchangedCodeStays(t *testing.T) {
	for _, tt := range []struct {
		from, to int
		stays    bool
	}{{1, 5, true}, {1, 6, false}, {9, 9, false}, {10, 20, true}, {8, 10, false}} {
		s, set := reviewed(t, &scripted{}, delta, bigChange())
		old := s.result(explain("x"), set, "It does.")
		old.Head = "before"
		if err := s.d.Store.SaveResult(t.Context(), old); err != nil {
			t.Fatal(err)
		}
		s.d.Tools.Analysis = func() *codetools.Analysis {
			return &codetools.Analysis{Analyzer: placed{loc: analyzer.Location{Path: "a.go", Line: tt.from, StartLine: tt.from, EndLine: tt.to}}}
		}
		c, err := s.Cached(t.Context(), explain("x"), set)
		if (err == nil) != tt.stays {
			t.Errorf("lines %d-%d: %+v, %v", tt.from, tt.to, c, err)
		}
	}
}

// An earlier answer says nothing about a review with nothing in it: after the
// branch was merged, nothing it said is there to read.
func TestEmptyReviewKeepsNothing(t *testing.T) {
	const elsewhere = "diff --git a/z.go b/z.go\n--- a/z.go\n+++ b/z.go\n@@ -1,1 +1,1 @@\n-a\n+b\n"
	for _, q := range []Question{{Kind: KindOverview}, {Kind: KindLook, Look: "security"}} {
		s, set := reviewed(t, &scripted{}, elsewhere, nil)
		withLooks(s)
		resolved, err := s.resolve(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		old := s.result(resolved, set, "It was so.")
		old.Head = "before"
		if err := s.d.Store.SaveResult(t.Context(), old); err != nil {
			t.Fatal(err)
		}
		s.d.Base = "newer base"
		if c, err := s.Cached(t.Context(), q, set); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %+v, %v", q.Kind, c, err)
		}
	}
}

// Nobody pays for an overview of nothing.
func TestEmptyReviewIsNotExplained(t *testing.T) {
	r := &scripted{text: "Nothing."}
	s, set := reviewed(t, r, "", nil)
	if _, err := s.Ask(t.Context(), Question{Kind: KindOverview, Again: true}, set, func(guide.Event) {}); !errors.Is(err, ErrInvalid) || r.calls.Load() != 0 {
		t.Errorf("%v, %d calls", err, r.calls.Load())
	}
}
