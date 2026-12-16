// Package lang says what rabbithole knows about programming languages: which files
// are whose, which of them are tests, and how code reads its settings. Nothing
// outside of this package and the analyzers may know a language by its name or by
// the names of its files.
package lang

import (
	"slices"
	"strings"
)

// Language is described by data, so that the page can have it, too.
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"` // for people
	// Extensions and Tests are endings of file names; Tests are those of test code.
	Extensions []string `json:"extensions"`
	Tests      []string `json:"tests"`
	// TestStarts are beginnings of file names, TestDirs directories with nothing but
	// test code.
	TestStarts []string `json:"testStarts"`
	TestDirs   []string `json:"testDirs"`
	// Level tells how much is known of the code, see the levels.
	Level int `json:"level"`
	// Experimental: not yet tried on a real repository.
	Experimental bool `json:"experimental"`
	// Settings matches code that reads an environment variable, with the name in
	// double quotes; "" if that is not known. git grep has to understand it, too.
	Settings string `json:"-"`
}

// Levels of support; each includes those before it.
const (
	LevelStructure = 1 // what a file declares
	LevelLinks     = 2 // what names stand for, calls
	LevelHole      = 3 // entry points, effects, markers of the language
)

// Go is the language of goanalyzer.
var Go = Language{
	ID: "go", Name: "Go", Extensions: []string{".go"}, Tests: []string{"_test.go"}, Level: LevelHole,
	// os.Getenv, a function with a similar name, or a struct tag.
	Settings: `([Gg]et[Ee]nv|[Ll]ookup[Ee]nv)\("[A-Z][A-Z0-9_]+"|env:"[A-Z][A-Z0-9_]+`,
}

// structure describes a language of which only the syntax is known so far.
func structure(id, name string, extensions ...string) Language {
	return Language{ID: id, Name: name, Extensions: extensions, Level: LevelStructure, Experimental: true}
}

var all = []Language{Go, typeScript(), python(), rust(), java(), cSharp(), php()}

func typeScript() Language {
	l := structure("ts", "TypeScript/JavaScript", ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs")
	for _, kind := range []string{".test", ".spec", ".e2e", ".stories"} {
		for _, e := range l.Extensions {
			l.Tests = append(l.Tests, kind+e)
		}
	}
	l.TestDirs = []string{"__tests__", "__mocks__"}
	return l
}

func python() Language {
	l := structure("py", "Python", ".py", ".pyi")
	l.Tests, l.TestStarts, l.TestDirs = []string{"_test.py", "conftest.py"}, []string{"test_"}, []string{"tests"}
	return l
}

func rust() Language {
	l := structure("rs", "Rust", ".rs")
	l.TestDirs = []string{"tests"}
	return l
}

func java() Language {
	l := structure("java", "Java", ".java")
	l.Tests, l.TestDirs = []string{"Test.java", "Tests.java", "IT.java"}, []string{"test"}
	return l
}

func cSharp() Language {
	l := structure("cs", "C#", ".cs")
	l.Tests = []string{"Test.cs", "Tests.cs"}
	return l
}

func php() Language {
	l := structure("php", "PHP", ".php")
	l.Tests, l.TestDirs = []string{"Test.php"}, []string{"tests"}
	return l
}

// All lists the languages with an analyzer.
func All() []Language { return all }

// Of returns the language of a file, if it is a known one.
func Of(path string) (Language, bool) {
	for _, l := range all {
		if l.Has(path) {
			return l, true
		}
	}
	return Language{}, false
}

// OfSymbol returns the language of a symbol by its ID; see analyzer.SymbolID.
func OfSymbol(id string) Language {
	for _, l := range all {
		if l.ID != Go.ID && strings.HasPrefix(id, l.ID+":") {
			return l
		}
	}
	return Go
}

// Known reports whether the language of a file is known.
func Known(path string) bool {
	_, ok := Of(path)
	return ok
}

// Has reports whether a file is written in the language.
func (l Language) Has(path string) bool { return ends(path, l.Extensions) }

// IsTest reports whether a file of the language is test code.
func (l Language) IsTest(p string) bool {
	if !l.Has(p) {
		return false
	}
	name := p[strings.LastIndexByte(p, '/')+1:]
	if ends(p, l.Tests) || slices.ContainsFunc(l.TestStarts, func(s string) bool { return strings.HasPrefix(name, s) }) {
		return true
	}
	return slices.ContainsFunc(l.TestDirs, func(d string) bool { return strings.Contains("/"+p, "/"+d+"/") })
}

// IsTest reports whether a file is test code of any language.
func IsTest(path string) bool {
	l, ok := Of(path)
	return ok && l.IsTest(path)
}

func ends(path string, with []string) bool {
	for _, e := range with {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}
