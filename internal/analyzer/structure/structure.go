// Package structure is an analyzer for languages of which only the syntax is known.
// It tells what the code declares and what has changed, and finds similar code. It has
// no calls: a name that looks like a function is no proof that it is one.
package structure

import (
	"context"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/parallel"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// Analyzer of one language. The embedded index is empty until Load.
type Analyzer struct {
	*codeindex.Index
	lang lang.Language
	src  analyzer.Source
}

// New returns an analyzer for a language package syntax can read.
func New(l lang.Language) *Analyzer {
	return &Analyzer{Index: codeindex.New(nil), lang: l}
}

// foreign are directories with code of others, or code nobody has written.
var foreign = []string{"node_modules", "vendor", "dist", "build", "target", "bin", "obj", "out", "venv", "site-packages", "__pycache__", "bower_components"}

// own reports whether a file of the language belongs to the project.
func (a *Analyzer) own(p string) bool {
	if !a.lang.Has(p) || strings.Contains(p, ".min.") {
		return false
	}
	dirs := strings.Split(p, "/")
	return !slices.ContainsFunc(dirs[:len(dirs)-1], func(d string) bool { return strings.HasPrefix(d, ".") || slices.Contains(foreign, d) })
}

// Load reads the files of the language in the head commit.
func (a *Analyzer) Load(ctx context.Context, src analyzer.Source, progress func(analyzer.Progress)) (analyzer.Status, error) {
	if progress == nil {
		progress = func(analyzer.Progress) {}
	}
	progress(analyzer.Progress{Stage: analyzer.StageExport})
	files, err := src.Files(ctx, a.own)
	if err != nil {
		return analyzer.Status{}, fmt.Errorf("read %s files: %w", a.lang.Name, err)
	}
	paths := slices.Sorted(maps.Keys(files))
	read := make([]*codeindex.File, len(paths))
	failed := make([]error, len(paths))
	var next, done atomic.Int64
	var wg sync.WaitGroup
	var said sync.Mutex
	for range min(runtime.GOMAXPROCS(0), max(len(paths), 1)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(paths) || ctx.Err() != nil {
					return
				}
				read[i], failed[i] = a.read(paths[i], paths[i], files[paths[i]])
				said.Lock()
				progress(analyzer.Progress{Stage: analyzer.StageCheck, Done: int(done.Add(1)), Total: len(paths)})
				said.Unlock()
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return analyzer.Status{}, context.Cause(ctx)
	}

	ix := codeindex.New(nil)
	ix.Status = analyzer.Status{Mode: analyzer.ModeStructure, Problems: []analyzer.Problem{}}
	for i, p := range paths {
		if failed[i] != nil {
			ix.Status.Problems = append(ix.Status.Problems, analyzer.Problem{Package: p, Message: failed[i].Error()})
			continue
		}
		ix.Decls.Add(p, read[i])
	}
	ix.Seal(nil, nil)
	a.Index, a.src = ix, src
	return ix.Status, nil
}

// Restore uses an index made earlier from the same source.
func (a *Analyzer) Restore(ix *codeindex.Index, src analyzer.Source) { a.Index, a.src = ix, src }

func (a *Analyzer) read(path, as string, src []byte) (*codeindex.File, error) {
	g, ok := syntax.For(path)
	if !ok {
		return nil, fmt.Errorf("no grammar for %s", path)
	}
	return g.Read(path, as, src)
}

// ChangedSymbols compares the changed files with their old versions.
func (a *Analyzer) ChangedSymbols(ctx context.Context, files []diffparse.FileDiff) ([]analyzer.ChangedSymbol, error) {
	base, err := a.Before(ctx, files)
	if err != nil {
		return nil, err
	}
	return codeindex.Changed(a.Decls, base.Decls, base.Changed), nil
}

// Before is the old version of what a change touches.
type Before struct {
	Changed []diffparse.FileDiff // of the language
	Sources map[string][]byte    // by old path
	Decls   *codeindex.Decls
}

// Before reads the old versions of the changed files.
func (a *Analyzer) Before(ctx context.Context, files []diffparse.FileDiff) (Before, error) {
	out := Before{Sources: map[string][]byte{}, Decls: codeindex.NewDecls(nil)}
	wanted := map[string][]string{} // old paths by directory
	for _, f := range files {
		if !a.own(f.Path()) || len(f.Hunks) == 0 {
			continue
		}
		out.Changed = append(out.Changed, f)
		if f.OldPath != "" && f.OldPath != "/dev/null" && a.lang.Has(f.OldPath) {
			wanted[dirOf(f.OldPath)] = append(wanted[dirOf(f.OldPath)], f.OldPath)
		}
	}
	// Asking for a directory starts git, so files of one are asked for together.
	dirs := slices.Sorted(maps.Keys(wanted))
	old, failed := make([]map[string][]byte, len(dirs)), make([]error, len(dirs))
	parallel.Each(ctx, len(dirs), func(i int) {
		old[i], failed[i] = a.src.BaseFiles(ctx, dirs[i], func(p string) bool { return slices.Contains(wanted[dirs[i]], p) })
	})
	if ctx.Err() != nil {
		return out, context.Cause(ctx)
	}
	for i, dir := range dirs {
		if failed[i] != nil {
			return out, fmt.Errorf("the old version of %s: %w", dir, failed[i])
		}
		for _, p := range wanted[dir] {
			if src, ok := old[i][p]; ok {
				out.Sources[p] = src
			}
		}
	}
	read := make([]*codeindex.File, len(out.Changed))
	parallel.Each(ctx, len(read), func(i int) {
		f := out.Changed[i]
		if src, ok := out.Sources[f.OldPath]; ok {
			read[i], _ = a.read(f.OldPath, f.Path(), src) // a file that was moved keeps its declarations under the new path
		}
	})
	if ctx.Err() != nil {
		return out, context.Cause(ctx)
	}
	for i, f := range out.Changed {
		if read[i] != nil {
			out.Decls.Add(f.OldPath, read[i])
		}
	}
	return out, nil
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return "."
}

// Fragments needs only the source.
func (a *Analyzer) Fragments(path string, src []byte, from, to analyzer.Place) []analyzer.Fragment {
	if g, ok := syntax.For(path); ok {
		return g.Fragments(path, src, from, to)
	}
	return nil
}

// Declared needs only the source.
func (a *Analyzer) Declared(path string, src []byte, line int) (analyzer.Declared, bool) {
	if g, ok := syntax.For(path); ok {
		return g.Declared(path, src, line)
	}
	return analyzer.Declared{}, false
}

// Outline needs only the source.
func (a *Analyzer) Outline(path string, src []byte) []analyzer.Symbol {
	if g, ok := syntax.For(path); ok {
		return g.Outline(path, src)
	}
	return nil
}

// Implementations are not known: that a type has methods of the same names proves nothing.
func (a *Analyzer) Implementations(analyzer.SymbolID) ([]analyzer.Symbol, error) {
	return nil, fmt.Errorf("only the structure of %s code is known", a.lang.Name)
}
