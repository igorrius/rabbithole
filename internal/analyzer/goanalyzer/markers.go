package goanalyzer

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer/detect"
	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer/gone"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// Markers come from two sources. Detectors look at single files while the syntax is
// in memory; what they find in the whole commit is kept with the index. The rest
// compares the change with its base or asks the call graph.

var goneKind = analyzer.MarkerKind{ID: "gone", Name: "Gone",
	About: "Protection the change has taken away: checks, locks, cleanup, time limits, and what tests made sure of. The marker stands where it was."}

// found is what a detector has found.
type found struct {
	kind, path string
	line       int
	text       string
}

// MarkerKinds lists what Markers can find.
func (a *Analyzer) MarkerKinds() []analyzer.MarkerKind {
	out := []analyzer.MarkerKind{contractKind, goneKind, neighborsKind}
	for _, d := range detect.All() {
		out = append(out, analyzer.MarkerKind{ID: d.ID, Name: d.Name, About: d.About})
	}
	return out
}

// detect runs the detectors over all files of the repository.
func (a *Analyzer) detect(loads [][]*packages.Package) []found {
	all := map[found]bool{} // a file is often a part of several packages: with tests and without
	for _, pkgs := range loads {
		for _, p := range pkgs {
			if p.TypesInfo == nil {
				continue
			}
			for _, f := range p.Syntax {
				path, _ := a.position(p.Fset, f.Package)
				file := a.ix.files[path]
				notes := a.ix.notes[path]
				if file == nil || notes.generated {
					continue
				}
				pass := &detect.Pass{Fset: p.Fset, Pkg: p.Types, Info: p.TypesInfo, File: f, Files: p.Syntax, Test: strings.HasSuffix(path, "_test.go"),
					Explained: func(from, to int) bool {
						for n := from; n <= to; n++ {
							if notes.comments[n] {
								return true
							}
						}
						return false
					}}
				for _, x := range detect.Run(pass) {
					all[found{x.Kind, path, p.Fset.PositionFor(x.Pos, false).Line, x.Text}] = true
				}
			}
		}
	}
	for _, x := range a.loneInterfaces(loads) {
		all[x] = true
	}
	return slices.SortedFunc(maps.Keys(all), func(x, y found) int {
		return cmp.Or(cmp.Compare(x.path, y.path), cmp.Compare(x.line, y.line), cmp.Compare(x.kind, y.kind), cmp.Compare(x.text, y.text))
	})
}

// addedLines are the new-side lines a change has written, by file.
type addedLines map[string]map[int]bool

func linesOf(files []diffparse.FileDiff) addedLines {
	out := addedLines{}
	for _, f := range files {
		lines := map[int]bool{}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == diffparse.KindAdd {
					lines[l.NewNo] = true
				}
			}
		}
		out[f.NewPath] = lines
	}
	return out
}

// Markers returns what is worth a look in a change.
func (a *Analyzer) Markers(ctx context.Context, files []diffparse.FileDiff, changed []analyzer.ChangedSymbol) ([]analyzer.Marker, error) {
	added := linesOf(files)
	var out []analyzer.Marker
	var dead map[analyzer.SymbolID]bool
	if a.status.Mode == analyzer.ModeFull {
		out, dead = a.unused(changed)
	}
	isDead := func(f found) bool {
		return slices.ContainsFunc(a.ix.atLine(f.path, f.line), func(d *decl) bool { return dead[d.sym.ID] })
	}
	limits := map[*decl]bool{} // functions with one already
	for _, f := range a.found {
		if added[f.path][f.line] {
			if strings.Contains(f.text, loneText) && isDead(f) {
				continue // that nothing uses it says more
			}
			if strings.HasPrefix(f.text, detect.LimitText) {
				// Checks of input are full of them: one word about a function is enough.
				if ds := a.ix.atLine(f.path, f.line); len(ds) > 0 {
					if limits[ds[0]] {
						continue
					}
					limits[ds[0]] = true
				}
			}
			out = append(out, analyzer.Marker{Kind: f.kind, Path: f.path, Line: f.line, Text: f.text})
		}
	}
	base, err := baseIndex(a.ix.mods, changedGoFiles(files), func(dir string) (map[string][]byte, error) { return a.src.BaseFiles(ctx, dir) })
	if err != nil {
		return nil, err
	}
	out = append(out, a.contract(base, changed, added)...)
	lost, err := a.gone(ctx, files)
	if err != nil {
		return nil, err
	}
	out = append(out, lost...)
	if a.status.Mode == analyzer.ModeFull {
		out = append(out, a.unlikeNeighbors(changed)...)
		out = append(out, a.untested(changed, dead)...)
	}
	slices.SortStableFunc(out, func(x, y analyzer.Marker) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
	})
	return out, nil
}

// gone finds protection that is not there any more. It needs the source of the base only.
func (a *Analyzer) gone(ctx context.Context, files []diffparse.FileDiff) ([]analyzer.Marker, error) {
	files = changedGoFiles(files)
	base := map[string][]byte{}
	read := map[string]bool{}
	for _, f := range files {
		dir := path.Dir(f.OldPath)
		if f.OldPath == "" || read[dir] {
			continue
		}
		read[dir] = true
		m, err := a.src.BaseFiles(ctx, dir)
		if err != nil {
			return nil, fmt.Errorf("base files of %s: %w", dir, err)
		}
		maps.Copy(base, m)
	}
	var out []analyzer.Marker
	for _, f := range gone.Find(files, base) {
		out = append(out, analyzer.Marker{Kind: goneKind.ID, Path: f.Path, Line: f.Line, Text: f.Text})
	}
	return out, nil
}
