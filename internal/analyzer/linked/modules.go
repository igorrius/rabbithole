package linked

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/lsp"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// mods are the entry point modules for the language.
func (a *Analyzer) mods() []entries.Module {
	return slices.DeleteFunc(slices.Clone(a.cfg.Modules), func(m entries.Module) bool { return !m.Info().For(a.lang.ID) })
}

// modules lets the modules find entry points, and the server tell what they run.
func (a *Analyzer) modules(ctx context.Context, c *lsp.Client) {
	mods := a.mods()
	if len(mods) == 0 {
		return
	}
	facts := make([][]entries.Fact, len(mods))
	for _, path := range slices.Sorted(maps.Keys(a.Decls.Files)) {
		g, ok := syntax.For(path)
		if !ok {
			continue
		}
		src, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path)))
		if err != nil {
			continue
		}
		for i, m := range mods {
			list, err := g.Facts(path, src, m.Interests())
			if err == nil {
				facts[i] = append(facts[i], list...)
			}
		}
	}
	type found struct {
		entries.Found
		info entries.Info
		at   entries.Place
	}
	var all []found
	for i, m := range mods {
		if len(facts[i]) == 0 {
			continue
		}
		places := map[string]entries.Place{}
		for _, f := range facts[i] {
			places[f.ID] = f.At
		}
		list, err := m.Detect(entries.Facts{Version: entries.Version, Facts: facts[i]})
		if err != nil {
			if a.Status.Failed == nil {
				a.Status.Failed = map[analyzer.EntryKind]string{}
			}
			a.Status.Failed[analyzer.EntryKind(m.Info().ID)] = err.Error()
			continue
		}
		for _, f := range list {
			all = append(all, found{f, m.Info(), places[f.Fact]})
		}
	}
	runs := make([]lsp.At, len(all))
	for i, f := range all {
		runs[i] = a.atID(f.Run.Value)
	}
	answers, _ := lsp.Many(ctx, runs, c.Definition)
	seen := map[analyzer.Entry]bool{}
	for i, f := range all {
		site := analyzer.Location{Path: f.at.Path, Line: f.at.Line, Col: f.at.Col}
		e := analyzer.Entry{Kind: analyzer.EntryKind(f.info.ID), Tag: f.info.Tag, Label: f.Label, Site: site}
		d := a.runs(answers[i])
		if d == "" {
			a.Status.Unseen = append(a.Status.Unseen, e)
			continue
		}
		e.Symbol = d
		if !seen[e] {
			seen[e] = true
			a.Entries = append(a.Entries, e)
		}
	}
}

// runs returns the declaration the server has led to, if it is one of the repository.
func (a *Analyzer) runs(list []lsp.Location) analyzer.SymbolID {
	for _, l := range list {
		if d := a.declAt(l); d != nil {
			return d.Sym.ID
		}
	}
	return ""
}

// atID turns an ID of a value, "path:offset", into a place to ask about.
func (a *Analyzer) atID(id string) lsp.At {
	i := strings.LastIndexByte(id, ':')
	if i < 0 {
		return lsp.At{}
	}
	path := id[:i]
	off, err := strconv.Atoi(id[i+1:])
	if err != nil {
		return lsp.At{}
	}
	line, col := 1, 1
	for n := 1; ; n++ {
		text := a.lineOf(path, n)
		if off <= len(text) || text == "" && a.lineOf(path, n+1) == "" {
			line, col = n, off+1
			break
		}
		off -= len(text) + 1
	}
	return a.at(path, line, col)
}
