package guidance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/store"
)

// Answers are about one commit. When new commits arrive, what is still true is
// carried over for nothing, and an overview is updated instead of made anew.

// earlier is an answer about an earlier head commit and what has changed since.
type earlier struct {
	store.Result
	delta []diffparse.FileDiff // all changes between the two heads
	ours  []diffparse.FileDiff // those that matter for the review
}

// previous finds the last answer about another head commit. False means there is
// nothing to build on.
func (s *Service) previous(ctx context.Context, q Question) (earlier, bool) {
	if s.d.Delta == nil || q.Kind == KindChat {
		return earlier{}, false
	}
	r, err := s.d.Store.PreviousResult(ctx, s.d.Review, s.d.Head, string(q.Kind), q.Symbol)
	if err != nil {
		return earlier{}, false
	}
	delta, err := s.d.Delta(ctx, r.Head)
	if err != nil {
		return earlier{}, false // the commit may be gone after a rebase
	}
	e := earlier{Result: r, delta: delta, ours: delta}
	if r.Base != s.d.Base {
		// Other work was merged in: only files of the review matter.
		in := map[string]bool{}
		for _, f := range s.d.Tools.Files {
			in[f.OldPath], in[f.NewPath] = true, true
		}
		e.ours = nil
		for _, f := range delta {
			if in[f.Path()] {
				e.ours = append(e.ours, f)
			}
		}
	}
	return e, true
}

// carry finds an answer about an earlier commit that is still true and keeps it
// for this one.
func (s *Service) carry(ctx context.Context, q Question) (store.Result, bool) {
	e, ok := s.previous(ctx, q)
	if !ok {
		return store.Result{}, false
	}
	r := e.Result
	switch q.Kind {
	case KindOverview:
		if len(e.ours) > 0 {
			return store.Result{}, false
		}
		text, notes := rawHints(r.Text)
		r.Text = joinHints(text, moved(e.delta, notes))
	case KindExplain:
		an := s.d.Tools.Analysis()
		if an == nil {
			return store.Result{}, false
		}
		sym, ok := an.Analyzer.Symbol(analyzer.SymbolID(q.Symbol))
		if !ok || touched(e.delta, sym.Loc) {
			return store.Result{}, false
		}
	}
	r.Base, r.Head, r.BuiltOn = s.d.Base, s.d.Head, e.Head
	_ = s.d.Store.SaveResult(ctx, r) // otherwise it is found the same way again
	return r, true
}

// worthUpdating tells whether the new commits are the smaller part of the review.
func (s *Service) worthUpdating(e earlier) bool {
	size := func(files []diffparse.FileDiff) (n int) {
		for _, f := range files {
			n += f.Added + f.Deleted
		}
		return n
	}
	return 2*size(e.ours) <= size(s.d.Tools.Files)
}

// moved brings notes to where their lines are now; those on changed lines are dropped.
func moved(delta []diffparse.FileDiff, notes []Hint) []Hint {
	var out []Hint
	for _, n := range notes {
		if p, l, ok := lineIn(delta, n.Path, n.Line); ok {
			n.Path, n.Line = p, l
			out = append(out, n)
		}
	}
	return out
}

// lineIn finds a line of the old version in the new one. False: it was changed or deleted.
func lineIn(delta []diffparse.FileDiff, path string, line int) (string, int, bool) {
	for _, f := range delta {
		if f.OldPath != path {
			continue
		}
		if f.NewPath == "" {
			return "", 0, false
		}
		shift := 0
		for _, h := range f.Hunks {
			if line < h.OldStart {
				break
			}
			if line < h.OldStart+h.OldLines {
				for _, l := range h.Lines {
					if l.OldNo == line {
						if l.NewNo == 0 {
							return "", 0, false
						}
						return f.NewPath, l.NewNo, true
					}
				}
			}
			shift = h.NewStart + h.NewLines - h.OldStart - h.OldLines
		}
		return f.NewPath, line + shift, true
	}
	return path, line, true
}

// touched tells whether lines of a declaration were added, changed or deleted.
func touched(delta []diffparse.FileDiff, at analyzer.Location) bool {
	for _, f := range delta {
		if f.NewPath != at.Path {
			continue
		}
		for _, h := range f.Hunks {
			next := h.NewStart // the line of the new version that follows
			for _, l := range h.Lines {
				switch l.Kind {
				case diffparse.KindAdd:
					if l.NewNo >= at.StartLine && l.NewNo <= at.EndLine {
						return true
					}
				case diffparse.KindDel:
					if next > at.StartLine && next <= at.EndLine {
						return true
					}
				}
				if l.NewNo > 0 {
					next = l.NewNo + 1
				}
			}
		}
	}
	return false
}

// updatePrompt asks to bring an earlier overview up to date.
func (s *Service) updatePrompt(e earlier) string {
	text, notes := rawHints(e.Text)
	var b strings.Builder
	b.WriteString(updateIntro + overviewFormat + updateNotes)
	fmt.Fprintf(&b, "Your earlier overview:\n%s\n\nYour earlier notes:\n", text)
	for i, n := range notes {
		p, l, ok := lineIn(e.delta, n.Path, n.Line)
		if ok {
			fmt.Fprintf(&b, "%d. [%s] %s:%d %s\n", i+1, n.Kind, p, l, n.Text)
		} else {
			fmt.Fprintf(&b, "%d. [%s] %s:%d %s (the code here has changed)\n", i+1, n.Kind, n.Path, n.Line, n.Text)
		}
	}
	if len(notes) == 0 {
		b.WriteString("none\n")
	}
	b.WriteString("\nNew commits, compared with the version you have explained:\n")
	diff := diffText(e.ours)
	if len(diff) > maxGiven {
		cut := strings.LastIndexByte(diff[:maxGiven], '\n') + 1
		diff = fmt.Sprintf("%s[cut here: %d of %d bytes shown; read the rest of these files with the tools]\n", strings.ToValidUTF8(diff[:cut], ""), cut, len(diff))
	}
	b.WriteString(diff + "\n")
	return b.String()
}

func diffText(files []diffparse.FileDiff) string {
	var b strings.Builder
	sign := map[diffparse.LineKind]string{diffparse.KindAdd: "+", diffparse.KindDel: "-", diffparse.KindCtx: " "}
	for _, f := range files {
		fmt.Fprintf(&b, "%s %s +%d -%d\n", f.Status, f.Path(), f.Added, f.Deleted)
		for _, h := range f.Hunks {
			b.WriteString(h.Header + "\n")
			for _, l := range h.Lines {
				b.WriteString(sign[l.Kind] + l.Text + "\n")
			}
		}
	}
	return b.String()
}

// merge replaces references to earlier notes in an updated overview by the notes.
func merge(answer string, e earlier) string {
	_, notes := rawHints(e.Text)
	text, data, _ := strings.Cut(answer, hintsMark)
	var items []struct {
		Keep int `json:"keep"`
		Hint
	}
	from, to := strings.IndexByte(data, '['), strings.LastIndexByte(data, ']')
	if from < 0 || to < from || json.Unmarshal([]byte(data[from:to+1]), &items) != nil {
		return answer
	}
	var out []Hint
	for _, it := range items {
		switch {
		case it.Keep == 0:
			it.ID = hintID(it.Hint)
			out = append(out, it.Hint)
		case it.Keep <= len(notes):
			out = append(out, moved(e.delta, notes[it.Keep-1:it.Keep])...)
		}
	}
	return joinHints(strings.TrimSpace(text), out)
}
