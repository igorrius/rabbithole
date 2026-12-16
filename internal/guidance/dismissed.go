package guidance

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/store"
)

// The guide writes its notes again for new commits, in other words and at other
// lines. A note the reviewer has dealt with stays away as long as the code it was
// about is the same: the guide is told, and what it repeats is recognized.

// How the reviewer has dealt with a note.
const (
	DoneDismissed = "dismissed"
	DoneCommented = "commented" // it has become a comment
)

// KindMarker marks a note that rules have found in the code, not the guide. It is
// dealt with in the same way, but the two never stand for each other.
const KindMarker = "marker"

const (
	neighbours   = 2  // lines around a note that have to stay as they are
	maxDismissed = 40 // told to the guide
	// How many words two notes must share to be the same one: a line can have two problems.
	sameLineWords, nearWords = 0.3, 0.5
)

// Finish records how the reviewer has dealt with a note; with "" it comes back.
func (s *Service) Finish(ctx context.Context, h Hint, done string) error {
	switch done {
	case "", DoneDismissed, DoneCommented:
	default:
		return fmt.Errorf("%w: a note cannot be %.20q", ErrInvalid, done)
	}
	lines, err := s.d.Tools.Read(ctx, h.Path)
	if err != nil || h.Text == "" || h.Line < 1 || h.Line > len(lines) {
		return fmt.Errorf("%w: there is no such note", ErrInvalid)
	}
	code, center := around(written(lines), h.Line)
	if len(code) == 0 {
		return fmt.Errorf("%w: there is no code at this note", ErrInvalid)
	}
	list, err := s.inForce(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.match(h) > 1 { // an earlier decision about the same note
			if err := s.d.Store.DeleteDismissal(ctx, d.ID); err != nil {
				return err
			}
		}
	}
	return s.d.Store.AddDismissal(ctx, s.d.Review, store.Dismissal{HeadSHA: s.d.Head, NoteID: h.ID, Path: h.Path, Line: h.Line, Kind: h.Kind, Text: h.Text, Done: done, Code: code, Center: center})
}

// Finished marks the notes of one answer the reviewer has dealt with already.
func (s *Service) Finished(ctx context.Context, hints []Hint) []Hint {
	out, _ := s.finished(ctx, hints)
	return out
}

// WithFinished also adds the dismissed notes the answer does not repeat: they can be
// brought back, and those that were stay.
func (s *Service) WithFinished(ctx context.Context, hints []Hint) []Hint {
	out, left := s.finished(ctx, hints)
	hunks := hunksOf(s.d.Tools.Files)
	for _, d := range left {
		if hunk, ok := hunks[place{d.Path, d.at[0]}]; ok && d.Done != DoneCommented && d.Kind != KindMarker {
			out = append(out, Hint{ID: d.NoteID, Path: d.Path, Line: d.at[0], HunkID: hunk, Kind: d.Kind, Text: d.Text, Done: d.Done})
		}
	}
	return out
}

// finished also returns the decisions about notes that are not among hints.
func (s *Service) finished(ctx context.Context, hints []Hint) (out []Hint, left []dismissal) {
	out = slices.Clone(hints)
	for i := range out {
		out[i].Done = "" // the model has no say in this
	}
	list, err := s.inForce(ctx)
	if err != nil {
		return out, nil // rather a note too many
	}
	taken := make([]bool, len(out))
	for _, d := range list {
		// One dismissal is about one note, the one most like it.
		best, at := 0.0, -1
		for i, h := range out {
			if m := d.match(h); m > best && !taken[i] {
				best, at = m, i
			}
		}
		if at < 0 {
			left = append(left, d)
			continue
		}
		out[at].Done, taken[at] = d.Done, true
	}
	return out, left
}

// dismissedNotes tells the guide what not to say again.
func (s *Service) dismissedNotes(ctx context.Context) string {
	list, err := s.inForce(ctx)
	list = slices.DeleteFunc(list, func(d dismissal) bool { return d.Done == "" })
	if err != nil || len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("The reviewer has dealt with these notes, and the code at their lines is still the same. Do not write them again, not in other words and not at another line either. A different problem at the same place is still worth a note:\n")
	for _, d := range list[:min(len(list), maxDismissed)] {
		fmt.Fprintf(&b, "- %s:%d %s\n", d.Path, d.at[0], strings.Join(strings.Fields(d.Text), " "))
	}
	return b.String() + "\n"
}

// dismissal is one whose code is still there, at its path in this version.
type dismissal struct {
	store.Dismissal
	at []int // the lines; several if the code is repeated
}

func (s *Service) inForce(ctx context.Context) ([]dismissal, error) {
	all, err := s.d.Store.Dismissals(ctx, s.d.Review)
	if err != nil {
		return nil, err
	}
	files := map[string][]codeLine{}
	var out []dismissal
	for _, d := range all {
		if d.HeadSHA != s.d.Head && s.d.Delta != nil {
			// Without the earlier commit, for example after a rebase, the name has to do.
			if delta, err := s.d.Delta(ctx, d.HeadSHA); err == nil {
				d.Path, _, _ = diffparse.Follow(delta, d.Path, d.Line)
			}
		}
		if d.Path == "" {
			continue
		}
		code, known := files[d.Path]
		if !known {
			if lines, err := s.d.Tools.Read(ctx, d.Path); err == nil {
				code = written(lines)
			}
			files[d.Path] = code
		}
		if at := find(code, d.Code, d.Center); len(at) > 0 {
			out = append(out, dismissal{d, at})
		}
	}
	return out, nil
}

// match tells how surely h is the dismissed note; 0 means that it is another one.
func (d dismissal) match(h Hint) float64 {
	if h.Path != d.Path || (h.Kind == KindMarker) != (d.Kind == KindMarker) {
		return 0
	}
	if h.ID == d.NoteID {
		return 3
	}
	best, alike := 0.0, alike(d.Text, h.Text)
	for _, at := range d.at {
		switch far := max(at-h.Line, h.Line-at); {
		case far == 0 && alike >= sameLineWords:
			best = max(best, 1+alike)
		case far <= neighbours && alike >= nearWords:
			best = max(best, alike)
		}
	}
	return best
}

// codeLine is a line that is not blank, without its formatting.
type codeLine struct {
	no   int
	text string
}

func written(lines []string) []codeLine {
	var out []codeLine
	for i, l := range lines {
		if f := strings.Fields(l); len(f) > 0 {
			out = append(out, codeLine{i + 1, strings.Join(f, " ")})
		}
	}
	return out
}

// around returns a line with its neighbours, and its index among them.
func around(code []codeLine, line int) ([]string, int) {
	if len(code) == 0 {
		return nil, 0
	}
	i := slices.IndexFunc(code, func(l codeLine) bool { return l.no >= line })
	if i < 0 {
		i = len(code) - 1
	}
	from := max(0, i-neighbours)
	var out []string
	for _, l := range code[from:min(len(code), i+neighbours+1)] {
		out = append(out, l.text)
	}
	return out, i - from
}

// find returns the lines at which a piece of code stands.
func find(code []codeLine, piece []string, center int) []int {
	var out []int
	for i := 0; i+len(piece) <= len(code); i++ {
		if slices.EqualFunc(code[i:i+len(piece)], piece, func(l codeLine, p string) bool { return l.text == p }) {
			out = append(out, code[i+center].no)
		}
	}
	return out
}

// alike is the share of words two texts have in common, from 0 to 1.
func alike(a, b string) float64 {
	x, y := words(a), words(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	n := 0
	for w := range x {
		if y[w] {
			n++
		}
	}
	return float64(n) / float64(min(len(x), len(y)))
}

// words are the beginnings of the words of a text: the ends change with the grammar.
func words(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if r := []rune(w); len(r) >= 3 {
			out[string(r[:min(len(r), 5)])] = true
		}
	}
	return out
}
