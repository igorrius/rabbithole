package guidance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// hintsMark separates the overview from the hints in one answer.
const hintsMark = "---hints---"

const maxHints = 12

// Hint is a place in the change that the guide asks the reviewer to look at.
type Hint struct {
	ID     string `json:"id"` // stable for the same answer
	Path   string `json:"path"`
	Line   int    `json:"line"` // on the new side
	HunkID string `json:"hunkId"`
	Kind   string `json:"kind"` // "security" | "risk" | "question"
	Text   string `json:"text"`
}

// SplitHints separates an overview into its text and its hints. Hints that do
// not point to a line of the diff are dropped: a wrong place misleads.
func SplitHints(answer string, files []diffparse.FileDiff) (string, []Hint) {
	text, data, _ := strings.Cut(answer, hintsMark)
	text = strings.TrimSpace(text)
	hints := []Hint{}
	from, to := strings.IndexByte(data, '['), strings.LastIndexByte(data, ']')
	if from < 0 || to < from {
		return text, hints
	}
	var raw []Hint
	if json.Unmarshal([]byte(data[from:to+1]), &raw) != nil {
		return text, hints
	}
	type place struct {
		path string
		line int
	}
	hunks := map[place]string{}
	for _, f := range files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.NewNo > 0 {
					hunks[place{f.NewPath, l.NewNo}] = h.ID
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, h := range raw {
		h.Path, h.Text = path.Clean(h.Path), strings.TrimSpace(h.Text)
		id, ok := hunks[place{h.Path, h.Line}]
		if !ok || h.Text == "" || len(hints) == maxHints {
			continue
		}
		if h.Kind != "risk" && h.Kind != "security" {
			h.Kind = "question"
		}
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%s", h.Path, h.Line, h.Text))
		h.HunkID, h.ID = id, hex.EncodeToString(sum[:8])
		if !seen[h.ID] {
			seen[h.ID] = true
			hints = append(hints, h)
		}
	}
	// Otherwise the model has put the most important ones first.
	slices.SortStableFunc(hints, func(a, b Hint) int {
		first := func(h Hint) int {
			if h.Kind == "security" {
				return 0
			}
			return 1
		}
		return first(a) - first(b)
	})
	return text, hints
}

// HideHints passes a streamed answer on up to the hints. Call flush at the end.
func HideHints(on func(string)) (write func(string), flush func()) {
	held, hidden := "", false
	write = func(s string) {
		if hidden {
			return
		}
		held += s
		if i := strings.Index(held, hintsMark); i >= 0 {
			hidden = true
			if i > 0 {
				on(held[:i])
			}
			held = ""
			return
		}
		// The end may be the beginning of the mark.
		keep := 0
		for n := min(len(held), len(hintsMark)-1); n > 0; n-- {
			if strings.HasSuffix(held, hintsMark[:n]) {
				keep = n
				break
			}
		}
		if out := held[:len(held)-keep]; out != "" {
			on(out)
		}
		held = held[len(held)-keep:]
	}
	flush = func() {
		if held != "" {
			on(held)
		}
		held = ""
	}
	return write, flush
}
