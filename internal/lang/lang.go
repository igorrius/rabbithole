// Package lang says what rabbithole knows about programming languages: which files
// are whose, which of them are tests, and how code reads its settings. Nothing
// outside of this package and the analyzers may know a language by its name or by
// the names of its files.
package lang

import "strings"

// Language is described by data, so that the page can have it, too.
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"` // for people
	// Extensions and Tests are endings of file names; Tests are those of test code.
	Extensions []string `json:"extensions"`
	Tests      []string `json:"tests"`
	// Settings matches code that reads an environment variable, with the name in
	// double quotes; "" if that is not known. git grep has to understand it, too.
	Settings string `json:"-"`
}

// Go is the language of goanalyzer.
var Go = Language{
	ID: "go", Name: "Go", Extensions: []string{".go"}, Tests: []string{"_test.go"},
	// os.Getenv, a function with a similar name, or a struct tag.
	Settings: `([Gg]et[Ee]nv|[Ll]ookup[Ee]nv)\("[A-Z][A-Z0-9_]+"|env:"[A-Z][A-Z0-9_]+`,
}

var all = []Language{Go}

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

// Known reports whether the language of a file is known.
func Known(path string) bool {
	_, ok := Of(path)
	return ok
}

// Has reports whether a file is written in the language.
func (l Language) Has(path string) bool { return ends(path, l.Extensions) }

// IsTest reports whether a file of the language is test code.
func (l Language) IsTest(path string) bool { return ends(path, l.Tests) }

func ends(path string, with []string) bool {
	for _, e := range with {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}
