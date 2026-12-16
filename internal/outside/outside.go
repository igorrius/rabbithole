// Package outside finds risky changes next to the code: in migrations, dependencies
// and settings. They get the least attention in a review and do the most harm.
package outside

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

const (
	kindMigrations   = "migrations"
	kindDependencies = "dependencies"
	kindSettings     = "settings"
)

// Kinds lists what Find can find.
func Kinds() []analyzer.MarkerKind {
	return []analyzer.MarkerKind{
		{ID: kindMigrations, Name: "Migrations", About: "Migrations that lose data, fail on tables with rows, lock a table, or have been changed after they were there."},
		{ID: kindDependencies, Name: "Dependencies", About: "New dependencies, other major versions, steps back and replacements in go.mod and package.json."},
		{ID: kindSettings, Name: "Settings", About: "Environment variables the new code reads and no other file of the repository mentions."},
	}
}

// Change is what has to be known about a change.
type Change struct {
	Files []diffparse.FileDiff
	// Old and New are the contents of the files Wants asks for.
	Old, New map[string][]byte
	// Postgres: what locks a table is known for this database only.
	Postgres bool
	// Unknown are environment variables nothing mentions, out of SettingNames.
	Unknown map[string]bool
}

// Wants reports whether the whole content of a file is needed.
func Wants(p string) bool {
	return path.Base(p) == "go.mod" || path.Base(p) == "package.json" || isMigration(p)
}

// Find returns what is worth a look, ordered by place.
func Find(c Change) []analyzer.Marker {
	var out []analyzer.Marker
	told := map[string]bool{} // settings: where one is read first is enough
	for _, f := range c.Files {
		if f.NewPath == "" {
			continue
		}
		say := func(kind string, line int, text string) {
			out = append(out, analyzer.Marker{Kind: kind, Path: f.NewPath, Line: max(line, 1), Text: text})
		}
		old, now := c.Old[f.OldPath], c.New[f.NewPath]
		switch {
		case isMigration(f.NewPath):
			migration(f, string(now), c.Postgres, func(line int, text string) { say(kindMigrations, line, text) })
		case path.Base(f.NewPath) == "go.mod":
			goModule(f.NewPath, old, now, func(line int, text string) { say(kindDependencies, line, text) })
		case path.Base(f.NewPath) == "package.json":
			nodePackage(old, now, func(line int, text string) { say(kindDependencies, line, text) })
		default:
			settings(f, c.Unknown, told, func(line int, text string) { say(kindSettings, line, text) })
		}
	}
	slices.SortStableFunc(out, func(x, y analyzer.Marker) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
	})
	return out
}

func addedLines(f diffparse.FileDiff) map[int]string {
	out := map[int]string{}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind == diffparse.KindAdd {
				out[l.NewNo] = l.Text
			}
		}
	}
	return out
}

func inTests(p string) bool {
	return strings.Contains("/"+p, "/testdata/") || strings.Contains("/"+p, "/node_modules/") || strings.Contains("/"+p, "/vendor/")
}
