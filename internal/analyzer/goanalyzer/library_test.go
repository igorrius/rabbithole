package goanalyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"golang.org/x/tools/go/packages"
)

func TestLibrary(t *testing.T) {
	a, _ := load(t, navFixture)
	s, _ := a.Definition("a/a.go", 14, at(t, navFixture, "a/a.go", 14, "ToUpper"))
	file, ok := a.Library(s.Loc.Path)
	if !ok {
		t.Fatalf("%s is not known", s.Loc.Path)
	}
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if line := strings.Split(string(src), "\n")[s.Loc.Line-1]; !strings.HasPrefix(line, "func ToUpper(") {
		t.Errorf("line %d is %q", s.Loc.Line, line)
	}
	if d, ok := a.Declared("a.go", src, s.Loc.Line); !ok || !strings.HasPrefix(d.Doc, "ToUpper returns") || d.From >= s.Loc.Line || d.To <= s.Loc.Line {
		t.Errorf("declared: %+v, %v", d, ok)
	}
	for _, p := range []string{"lib:std/os/file.go", "lib:../../etc/passwd", file, "a/a.go", ""} { // nothing the code does not refer to
		if f, ok := a.Library(p); ok {
			t.Errorf("%q gives %s", p, f)
		}
	}
	if s, _ := a.Definition("b/b.go", 11, at(t, navFixture, "b/b.go", 11, "error")); s.Loc.Path != "" {
		t.Errorf("a built-in type is in %s", s.Loc.Path)
	}

	// The same after the index was saved.
	data, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := codeindex.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := again.Library(s.Loc.Path); !ok || f != file {
		t.Errorf("after a restart: %q, %v", f, ok)
	}
}

func TestLibraryDirs(t *testing.T) {
	mod := func(path, pkg, version string) *packages.Package {
		return &packages.Package{ID: pkg, PkgPath: pkg, GoFiles: []string{filepath.Join("/x", pkg, "f.go")}, Module: &packages.Module{Path: path, Version: version}}
	}
	got := libraryDirs([]*packages.Package{mod("e.com/m", "e.com/m/sub", "v1.2.0"), mod("e.com/l", "e.com/l", ""), {ID: "net/http", PkgPath: "net/http", GoFiles: []string{"/go/net/http/f.go"}}})
	for dir, want := range map[string]string{"/x/e.com/m/sub": "e.com/m@v1.2.0/sub", "/x/e.com/l": "e.com/l", "/go/net/http": "std/net/http"} {
		if got[filepath.FromSlash(dir)] != want {
			t.Errorf("%s: %q, want %q", dir, got[dir], want)
		}
	}
}

func TestDeclared(t *testing.T) {
	src := `package p

// T is a type.
type T struct {
	// A counts.
	A int
	B int // B too
}

// Group.
const (
	// One is first.
	One = 1
	Two = 2
)

// F does
// things.
func F() {
	x := 1
	_ = x
}
`
	a := &Analyzer{}
	for line, want := range map[int]struct {
		from, to int
		doc      string
	}{4: {3, 8, "T is a type."}, 6: {5, 6, "A counts."}, 7: {7, 7, "B too"}, 13: {12, 13, "One is first."}, 14: {14, 14, ""}, 19: {17, 22, "F does\nthings."}} {
		d, ok := a.Declared("a.go", []byte(src), line)
		if !ok || d.From != want.from || d.To != want.to || d.Doc != want.doc {
			t.Errorf("line %d: %+v %v, want %+v", line, d, ok, want)
		}
	}
	if d, ok := a.Declared("a.go", []byte(src), 20); ok {
		t.Errorf("a local variable: %+v", d)
	}
}
