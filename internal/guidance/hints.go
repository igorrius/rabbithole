package guidance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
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
	// Done says how the reviewer has dealt with it, see Service.Finished.
	Done string `json:"done,omitempty"`
}

// rawHints separates an overview into its text and its notes as they were
// written. Every note has an ID, which it keeps when its line moves.
func rawHints(answer string) (string, []Hint) {
	text, data, _ := strings.Cut(answer, hintsMark)
	text = strings.TrimSpace(text)
	raw := readList[Hint](data)
	for i := range raw {
		h := &raw[i]
		h.Path, h.Text = path.Clean(h.Path), strings.TrimSpace(h.Text)
		if !knownID.MatchString(h.ID) {
			h.ID = hintID(*h)
		}
	}
	return text, raw
}

// readList reads the objects of a JSON array in what a model has written. If the
// array is broken, for example because the answer ends in the middle of it, the good
// ones are returned: silence would look as if there was nothing to say. Nil means
// that there is no array.
func readList[T any](text string) []T {
	from := strings.IndexByte(text, '[')
	if from < 0 {
		return nil
	}
	list, rest, next := []T{}, text[from+1:], "{]"
	for {
		at := strings.IndexAny(rest, next)
		if at < 0 || rest[at] == ']' {
			return list
		}
		rest = rest[at:]
		d := json.NewDecoder(strings.NewReader(rest))
		var item json.RawMessage
		if d.Decode(&item) != nil {
			rest, next = rest[1:], "{" // the next one may be whole, and a ] may belong to a text
			continue
		}
		var v T
		if json.Unmarshal(item, &v) == nil {
			list = append(list, v)
		}
		rest = rest[d.InputOffset():]
	}
}

func joinHints(text string, hints []Hint) string {
	if hints == nil {
		hints = []Hint{}
	}
	b, err := json.Marshal(hints)
	if err != nil {
		panic(err) // strings and numbers always marshal
	}
	return text + "\n\n" + hintsMark + "\n" + string(b)
}

var knownID = regexp.MustCompile(`^[0-9a-f]{16}$`)

func hintID(h Hint) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%s", path.Clean(h.Path), h.Line, strings.TrimSpace(h.Text)))
	return hex.EncodeToString(sum[:8])
}

type place struct {
	path string
	line int
}

// hunksOf finds the hunk of every line of the new version the diff shows.
func hunksOf(files []diffparse.FileDiff) map[place]string {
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
	return hunks
}

// SplitHints separates an overview into its text and its hints. Hints that do
// not point to a line of the diff are dropped: a wrong place misleads.
func SplitHints(answer string, files []diffparse.FileDiff) (string, []Hint) {
	text, raw := rawHints(answer)
	hints := []Hint{}
	hunks := hunksOf(files)
	seen := map[string]bool{}
	for _, h := range raw {
		id, ok := hunks[place{h.Path, h.Line}]
		if !ok || h.Text == "" || len(hints) == maxHints {
			continue
		}
		if h.Kind != "risk" && h.Kind != "security" {
			h.Kind = "question"
		}
		h.HunkID = id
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
