package goanalyzer

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

func git(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

// diffOf produces a real git diff between two file sets.
func diffOf(t *testing.T, old, new map[string]string) []diffparse.FileDiff {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	for _, files := range []map[string]string{old, new} {
		ents, _ := filepath.Glob(filepath.Join(dir, "*"))
		for _, e := range ents {
			if filepath.Base(e) != ".git" {
				os.RemoveAll(e)
			}
		}
		for name, src := range files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "--allow-empty", "-m", "x")
	}
	files, err := diffparse.Parse(git(t, dir, "diff", "-M", "--no-color", "--full-index", "HEAD^", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func changedOf(t *testing.T, old, new map[string]string) ([]analyzer.ChangedSymbol, []diffparse.FileDiff) {
	t.Helper()
	files := diffOf(t, old, new)
	head := codeindex.NewDecls([]codeindex.Module{{Dir: ".", Path: "m"}})
	for p, src := range new {
		addFile(head, p, []byte(src), path.Dir(p))
	}
	goFiles := changedGoFiles(files)
	base, err := baseIndex(head.Mods, goFiles, func(dir string) (map[string][]byte, error) {
		m := map[string][]byte{}
		for p, src := range old {
			if path.Dir(p) == dir {
				m[p] = []byte(src)
			}
		}
		return m, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return codeindex.Changed(head, base, goFiles), files
}

func summary(cs []analyzer.ChangedSymbol) string {
	var s []string
	for _, c := range cs {
		s = append(s, fmt.Sprintf("%s %s", c.Change, c.ID))
	}
	return strings.Join(s, "\n")
}

const filler = "\n\n// 1\n\n// 2\n\n// 3\n\n// 4\n\n"

func TestChangedSymbols(t *testing.T) {
	f := func(files ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(files); i += 2 {
			m[files[i]] = files[i+1]
		}
		return m
	}
	aFn := "func A() int {\n\treturn 1\n}\n"
	tests := []struct {
		name     string
		old, new map[string]string
		want     string
	}{
		{"body", f("p/a.go", "package p\n\n"+aFn), f("p/a.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n"), "modified m/p.A"},
		{"doc comment only", f("p/a.go", "package p\n\n// A old.\n"+aFn), f("p/a.go", "package p\n\n// A new.\n"+aFn), "modified m/p.A"},
		{"added and deleted", f("p/a.go", "package p\n\nfunc Old() { println(1, 2, 3) }\n"+filler+aFn), f("p/a.go", "package p\n"+filler+aFn+filler+"func New() string { return \"x\" }\n"), "deleted m/p.Old\nadded m/p.New"},
		{"deleted line inside func", f("p/a.go", "package p\n\nfunc A() {\n\tprintln(1)\n\tprintln(2)\n}\n"), f("p/a.go", "package p\n\nfunc A() {\n\tprintln(1)\n}\n"), "modified m/p.A"},
		{"moved between files", f("p/a.go", "package p\n\nvar X = 1\n\n"+aFn, "p/b.go", "package p\n\nvar Y = 1\n"), f("p/a.go", "package p\n\nvar X = 1\n", "p/b.go", "package p\n\nvar Y = 1\n\n"+aFn), "modified m/p.A"},
		{"renamed file", f("p/a.go", "package p\n\n"+aFn+filler+"func B() {}\n"), f("p/z.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n"+filler+"func B() {}\n"), "modified m/p.A"},
		{"renamed to another directory", f("p/a.go", "package p\n\n"+aFn+filler+"func B() {}\n"), f("q/a.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n"+filler+"func B() {}\n"), "modified m/q.A"},
		{"grouped const", f("p/a.go", "package p\n\nconst (\n\tX = 1\n\tY = 2\n\tZ = 3\n)\n"), f("p/a.go", "package p\n\nconst (\n\tX = 1\n\tY = 5\n\tZ = 3\n)\n"), "modified m/p.Y"},
		{"neighbour not touched", f("p/a.go", "package p\n\n"+aFn+"\nfunc B() {\n}\n"), f("p/a.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n\nfunc B() {\n}\n"), "modified m/p.A"},
		{"generic method", f("p/a.go", "package p\n\ntype Set[T any] struct{}\n\nfunc (s *Set[T]) Add(v T) {}\n"), f("p/a.go", "package p\n\ntype Set[T any] struct{}\n\nfunc (s *Set[T]) Add(v T) { _ = v }\n"), "modified m/p.(Set).Add"},
		{"struct field", f("p/a.go", "package p\n\ntype S struct {\n\tA int\n}\n"), f("p/a.go", "package p\n\ntype S struct {\n\tA int\n\tB int\n}\n"), "modified m/p.S"},
		{"imports only", f("p/a.go", "package p\n\nimport \"fmt\"\n\nvar _ = 1\n"), f("p/a.go", "package p\n\nimport \"os\"\n\nvar _ = 1\n"), ""},
		{"two inits", f("p/a.go", "package p\n\nfunc init() { println(1) }\n"+filler+"func init() { println(2) }\n"), f("p/a.go", "package p\n\nfunc init() { println(1) }\n"+filler+"func init() { println(3) }\n"), "modified m/p.init·a.go·2"},
		{"external test package", f("p/a_test.go", "package p_test\n\n"+aFn), f("p/a_test.go", "package p_test\n\nfunc A() int {\n\treturn 2\n}\n"), "modified m/p_test.A"},
		{"non-go file", f("README.md", "a"), f("README.md", "b"), ""},
		{"deleted file", f("p/a.go", "package p\n\n"+aFn, "p/b.go", "package p\n"), f("p/b.go", "package p\n"), "deleted m/p.A"},
		{"unparsable file", f("p/a.go", "package p\n\n"+aFn+"\nfunc B() {}\n"), f("p/a.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n\nfunc B() {}\n\nfunc C( {\n"), "modified m/p.A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := changedOf(t, tt.old, tt.new)
			s := summary(got)
			if tt.name == "unparsable file" { // what the parser recovers after the error is not specified
				if !strings.Contains(s, tt.want) {
					t.Errorf("got:\n%s\nwant to contain:\n%s", s, tt.want)
				}
				return
			}
			if s != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", s, tt.want)
			}
		})
	}
}

func TestChangedSymbolDetails(t *testing.T) {
	old := map[string]string{"p/a.go": "package p\n\nfunc Old(x int) error { return nil }\n" + filler + "// Run runs.\nfunc (s *S) Run(\n\ta int,\n) {\n\tprintln(1)\n}\n"}
	new := map[string]string{"p/a.go": "package p\n" + filler + "// Run runs.\nfunc (s *S) Run(\n\ta int,\n) {\n\tprintln(2)\n}\n"}
	got, files := changedOf(t, old, new)
	if len(got) != 2 {
		t.Fatalf("got %d symbols:\n%s", len(got), summary(got))
	}
	del, run := got[0], got[1]
	if del.Loc.Path != "p/a.go" || del.Loc.Line != 3 || del.Signature != "func Old(x int) error" {
		t.Errorf("deleted = %+v", del)
	}
	if run.Name != "S.Run" || run.Kind != analyzer.KindMethod || run.Signature != "func (s *S) Run(a int)" || run.Pkg != "m/p" {
		t.Errorf("run = %+v", run)
	}
	if run.Loc.Line != run.Loc.StartLine+1 || run.Loc.EndLine != run.Loc.Line+4 || run.Loc.Col != 13 {
		t.Errorf("run.Loc = %+v", run.Loc)
	}
	hunks := files[0].Hunks
	if len(hunks) != 2 {
		t.Fatalf("hunks = %d", len(hunks))
	}
	if !reflect.DeepEqual(run.HunkIDs, []string{hunks[1].ID}) || !reflect.DeepEqual(del.HunkIDs, []string{hunks[0].ID}) {
		t.Errorf("hunk ids: run %v, del %v", run.HunkIDs, del.HunkIDs)
	}
}

func TestPackagePathOfNestedModule(t *testing.T) {
	ix := codeindex.NewDecls([]codeindex.Module{{Dir: ".", Path: "root"}, {Dir: "tools", Path: "example.com/tools"}})
	for dir, want := range map[string]string{".": "root", "a/b": "root/a/b", "tools": "example.com/tools", "tools/x": "example.com/tools/x", "toolsy": "root/toolsy"} {
		if got := ix.PkgPath(dir); got != want {
			t.Errorf("pkgPath(%q) = %q, want %q", dir, got, want)
		}
	}
}
