package diffparse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func load(t *testing.T, name string) []FileDiff {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	fds, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return fds
}

func TestParseModified(t *testing.T) {
	fds := load(t, "modified.diff")
	if len(fds) != 1 {
		t.Fatalf("files=%d", len(fds))
	}
	fd := fds[0]
	if fd.Status != StatusModified || fd.NewPath != "m.go" || fd.OldPath != "m.go" {
		t.Fatalf("got %+v", fd)
	}
	if fd.Added != 3 || fd.Deleted != 1 {
		t.Fatalf("added=%d deleted=%d", fd.Added, fd.Deleted)
	}
	h := fd.Hunks[0]
	if h.OldStart != 1 || h.NewStart != 1 {
		t.Fatalf("hunk starts %d %d", h.OldStart, h.NewStart)
	}
	// Walk the hunk and check numbering is consistent.
	oldNo, newNo := h.OldStart, h.NewStart
	for _, l := range h.Lines {
		switch l.Kind {
		case KindCtx:
			if l.OldNo != oldNo || l.NewNo != newNo {
				t.Fatalf("ctx %q numbered %d/%d want %d/%d", l.Text, l.OldNo, l.NewNo, oldNo, newNo)
			}
			oldNo++
			newNo++
		case KindDel:
			if l.OldNo != oldNo || l.NewNo != 0 {
				t.Fatalf("del %q numbered %d/%d", l.Text, l.OldNo, l.NewNo)
			}
			oldNo++
		case KindAdd:
			if l.NewNo != newNo || l.OldNo != 0 {
				t.Fatalf("add %q numbered %d/%d", l.Text, l.OldNo, l.NewNo)
			}
			newNo++
		}
	}
	if oldNo != h.OldStart+h.OldLines || newNo != h.NewStart+h.NewLines {
		t.Fatalf("line counts don't match header")
	}
	if h.Lines[3].Text != "\treturn 1" || h.Lines[3].Kind != KindDel {
		t.Fatalf("line 3 = %+v", h.Lines[3])
	}
}

func TestParseStatuses(t *testing.T) {
	cases := []struct {
		file, oldPath, newPath string
		status                 Status
		noHunks                bool
	}{
		{"added.diff", "", "added.txt", StatusAdded, false},
		{"deleted.diff", "del.txt", "", StatusDeleted, false},
		{"rename_pure.diff", "r.txt", "renamed.txt", StatusRenamed, true},
		{"rename_edit.diff", "re.txt", "re2.txt", StatusRenamed, false},
		{"binary.diff", "bin.dat", "bin.dat", StatusBinary, true},
		{"mode.diff", "mode.sh", "mode.sh", StatusMode, true},
	}
	for _, c := range cases {
		fds := load(t, c.file)
		if len(fds) != 1 {
			t.Fatalf("%s: files=%d", c.file, len(fds))
		}
		fd := fds[0]
		if fd.Status != c.status || fd.OldPath != c.oldPath || fd.NewPath != c.newPath {
			t.Errorf("%s: got status=%s old=%q new=%q", c.file, fd.Status, fd.OldPath, fd.NewPath)
		}
		if c.noHunks != (len(fd.Hunks) == 0) {
			t.Errorf("%s: hunks=%d", c.file, len(fd.Hunks))
		}
	}
}

func TestParseNoEOL(t *testing.T) {
	h := load(t, "noeol.diff")[0].Hunks[0]
	if len(h.Lines) != 3 {
		t.Fatalf("lines=%d %+v", len(h.Lines), h.Lines)
	}
	if !h.Lines[1].NoEOL || !h.Lines[2].NoEOL || h.Lines[0].NoEOL {
		t.Fatalf("NoEOL flags wrong: %+v", h.Lines)
	}
	for _, l := range h.Lines {
		if strings.Contains(l.Text, "No newline") {
			t.Fatal("marker leaked into lines")
		}
	}
}

func TestParseCRLF(t *testing.T) {
	for _, l := range load(t, "crlf.diff")[0].Hunks[0].Lines {
		if strings.HasSuffix(l.Text, "\r") {
			t.Fatalf("CR left in %q", l.Text)
		}
	}
}

func TestParseInvalidUTF8(t *testing.T) {
	for _, l := range load(t, "latin1.diff")[0].Hunks[0].Lines {
		if !utf8.ValidString(l.Text) {
			t.Fatalf("invalid utf8 %q", l.Text)
		}
	}
}

func TestHunkIDStable(t *testing.T) {
	a := load(t, "modified.diff")[0].Hunks[0].ID
	b := load(t, "modified.diff")[0].Hunks[0].ID
	if a == "" || a != b || len(a) != 16 {
		t.Fatalf("ids %q %q", a, b)
	}
	raw, _ := os.ReadFile("testdata/modified.diff")
	changed, err := Parse([]byte(strings.Replace(string(raw), "+\treturn 2", "+\treturn 3", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if changed[0].Hunks[0].ID == a {
		t.Fatal("id did not change with content")
	}
}

func TestHunkIDStaysWhenLinesMove(t *testing.T) {
	const file = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n"
	const change = " x\n-y\n+z\n"
	ids := func(diff string) []string {
		t.Helper()
		files, err := Parse([]byte(file + diff))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range files[0].Hunks {
			out = append(out, h.ID)
		}
		return out
	}
	before := ids("@@ -10,2 +10,2 @@ func A() {\n" + change)[0]
	if after := ids("@@ -10,2 +13,2 @@ func Renamed() {\n" + change)[0]; after != before {
		t.Errorf("the same change at other lines: %s, was %s", after, before)
	}
	// The same change twice: a mark on one says nothing about the other.
	twice := ids("@@ -10,2 +10,2 @@\n" + change + "@@ -20,2 +20,2 @@\n" + change)
	if twice[0] == twice[1] || twice[0] == before || twice[1] == before {
		t.Errorf("equal changes: %v, one alone %s", twice, before)
	}
}

func TestParseMulti(t *testing.T) {
	fds := load(t, "multi.diff")
	var names []string
	for _, f := range fds {
		names = append(names, f.OldPath+">"+f.NewPath)
	}
	got := strings.Join(names, ",")
	if got != ">added.txt,del.txt>,m.go>m.go" {
		t.Fatalf("got %s", got)
	}
}
