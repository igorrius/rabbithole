package guidance

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

var hintFiles = []diffparse.FileDiff{
	{OldPath: "a.go", NewPath: "a.go", Hunks: []diffparse.Hunk{{ID: "h1", Lines: []diffparse.Line{
		{Kind: diffparse.KindCtx, OldNo: 9, NewNo: 9}, {Kind: diffparse.KindDel, OldNo: 10}, {Kind: diffparse.KindAdd, NewNo: 10}, {Kind: diffparse.KindAdd, NewNo: 11},
	}}}},
	{OldPath: "gone.go", Hunks: []diffparse.Hunk{{ID: "h2", Lines: []diffparse.Line{{Kind: diffparse.KindDel, OldNo: 1}}}}},
}

func TestSecurityHintsComeFirst(t *testing.T) {
	files := []diffparse.FileDiff{{NewPath: "a.go", Hunks: []diffparse.Hunk{{ID: "h", Lines: []diffparse.Line{{NewNo: 1}, {NewNo: 2}, {NewNo: 3}}}}}}
	_, hints := SplitHints("x\n"+hintsMark+`[{"path":"a.go","line":1,"kind":"risk","text":"r"},{"path":"a.go","line":2,"kind":"question","text":"q"},{"path":"a.go","line":3,"kind":"security","text":"s"}]`, files)
	got := ""
	for _, h := range hints {
		got += h.Kind + " "
	}
	if got != "security risk question " {
		t.Error(got)
	}
}

func TestSplitHints(t *testing.T) {
	const good = `[{"path":"a.go","line":10,"kind":"risk","text":"Overflow."},{"path":"./a.go","line":11,"kind":"nonsense","text":" Why? "},
		{"path":"a.go","line":99,"kind":"risk","text":"not in the diff"},{"path":"gone.go","line":1,"kind":"risk","text":"x"},{"path":"b.go","line":1,"kind":"risk","text":"x"},{"path":"a.go","line":9,"kind":"risk","text":""}]`
	for name, tt := range map[string]struct {
		answer, text string
		hints        int
	}{
		"plain":       {"Overview.\n\n" + hintsMark + "\n" + good, "Overview.", 2},
		"fenced":      {"Overview.\n" + hintsMark + "\n```json\n" + good + "\n```\n", "Overview.", 2},
		"none":        {"Overview.\n" + hintsMark + "\n[]", "Overview.", 0},
		"no mark":     {"Overview.", "Overview.", 0},
		"broken json": {"Overview.\n" + hintsMark + "\n[{", "Overview.", 0},
	} {
		t.Run(name, func(t *testing.T) {
			text, hints := SplitHints(tt.answer, hintFiles)
			if text != tt.text || len(hints) != tt.hints {
				t.Fatalf("%q, %+v", text, hints)
			}
			if tt.hints == 2 && (hints[0] != Hint{ID: hints[0].ID, Path: "a.go", Line: 10, HunkID: "h1", Kind: "risk", Text: "Overflow."} || hints[1].Kind != "question" || hints[1].Text != "Why?" || hints[0].ID == hints[1].ID || hints[0].ID == "") {
				t.Errorf("%+v", hints)
			}
		})
	}
	many := strings.Repeat(`{"path":"a.go","line":10,"kind":"risk","text":"x"},`, 30)
	if _, hints := SplitHints(hintsMark+"["+strings.TrimSuffix(many, ",")+"]", hintFiles); len(hints) != 1 {
		t.Errorf("equal hints: %d", len(hints))
	}
}

// Notes that are there must not be lost in silence because of one that is broken.
func TestBrokenHints(t *testing.T) {
	const one, two = `{"path":"a.go","line":10,"kind":"risk","text":"Overflow of [n]."}`, `{"path":"a.go","line":11,"kind":"risk","text":"Leak."}`
	for name, tt := range map[string]struct {
		data  string
		hints int
	}{
		"cut in the second":  {"[" + one + `,{"path":"a.go","line":1`, 1},
		"cut after a ]":      {"[" + one + `,{"path":"a.go","line":11,"text":"see x[1] and`, 1},
		"quote in the first": {`[{"path":"a.go","line":10,"text":"a "b" of x[1]"},` + two + "]", 1},
		"line as a word":     {`[{"path":"a.go","line":"ten","text":"x"},` + two + "]", 1},
		"words after it":     {"[" + one + "," + two + "]\nThat is all [really] {}", 2},
	} {
		if _, hints := SplitHints("Overview.\n"+hintsMark+"\n"+tt.data, hintFiles); len(hints) != tt.hints {
			t.Errorf("%s: %+v", name, hints)
		}
	}
}

// The reviewer must not see the data part flicker by, however the text is cut.
func TestHideHints(t *testing.T) {
	answer := "One --- two.\n\n" + hintsMark + "\n[]"
	for size := 1; size < len(answer); size++ {
		var got strings.Builder
		write, flush := HideHints(func(s string) { got.WriteString(s) })
		for i := 0; i < len(answer); i += size {
			write(answer[i:min(i+size, len(answer))])
		}
		flush()
		if strings.TrimSpace(got.String()) != "One --- two." {
			t.Fatalf("pieces of %d: %q", size, got.String())
		}
	}
	var got strings.Builder
	write, flush := HideHints(func(s string) { got.WriteString(s) })
	write("ends with --")
	flush()
	if got.String() != "ends with --" {
		t.Errorf("%q", got.String())
	}
}
