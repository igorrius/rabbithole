package goanalyzer

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// changedSymbols maps diff lines to declarations: added lines to head, deleted
// lines to base. baseFiles returns the .go files of one base directory.
func changedSymbols(head *index, files []diffparse.FileDiff, baseFiles func(dir string) (map[string][]byte, error)) ([]analyzer.ChangedSymbol, error) {
	goFiles := changedGoFiles(files)
	base, err := baseIndex(head.mods, goFiles, baseFiles)
	if err != nil {
		return nil, err
	}

	byID := map[analyzer.SymbolID]*analyzer.ChangedSymbol{}
	var order []analyzer.SymbolID
	touch := func(d *decl, change analyzer.Change, hunk string) {
		id := d.sym.ID
		c := byID[id]
		if c == nil {
			c = &analyzer.ChangedSymbol{Symbol: d.sym, Change: change}
			byID[id] = c
			order = append(order, id)
		}
		if n := len(c.HunkIDs); n == 0 || c.HunkIDs[n-1] != hunk {
			c.HunkIDs = append(c.HunkIDs, hunk)
		}
	}
	for _, f := range goFiles {
		added := map[int]bool{}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == diffparse.KindAdd {
					added[l.NewNo] = true
				}
			}
		}
		// status of a head declaration; a handler literal has no identity in base,
		// so it is new only if every line of it is.
		status := func(d *decl) analyzer.Change {
			if d.sym.Kind == analyzer.KindHandler {
				for n := d.sym.Loc.StartLine; n <= d.sym.Loc.EndLine; n++ {
					if !added[n] {
						return analyzer.Modified
					}
				}
				return analyzer.Added
			}
			if _, ok := base.syms[d.sym.ID]; ok {
				return analyzer.Modified
			}
			return analyzer.Added
		}
		for _, h := range f.Hunks {
			next := h.NewStart // new-side line that follows the current position
			if h.NewLines == 0 {
				next++
			}
			for _, l := range h.Lines {
				switch l.Kind {
				case diffparse.KindAdd:
					for _, d := range head.atLine(f.NewPath, l.NewNo) {
						touch(d, status(d), h.ID)
					}
				case diffparse.KindDel:
					for _, old := range base.atLine(f.OldPath, l.OldNo) {
						d := head.in(f.NewPath, old.sym.ID)
						if d == nil {
							d = head.syms[old.sym.ID] // moved to another file
						} else if lit := deletedFrom(head, f.NewPath, next, replaced(h, l)); lit != nil {
							d = lit
						}
						if d == nil {
							touch(old, analyzer.Deleted, h.ID)
						} else {
							touch(d, status(d), h.ID)
						}
					}
				}
				if l.Kind != diffparse.KindDel {
					next = l.NewNo + 1
				}
			}
		}
	}
	out := make([]analyzer.ChangedSymbol, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Loc, out[j].Loc
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Line < b.Line
	})
	return out, nil
}

func changedGoFiles(files []diffparse.FileDiff) []diffparse.FileDiff {
	var out []diffparse.FileDiff
	for _, f := range files {
		if strings.HasSuffix(f.Path(), ".go") && len(f.Hunks) > 0 && !ignoredPath(f.Path()) {
			out = append(out, f)
		}
	}
	return out
}

// baseIndex holds the declarations of the base directories the files are in.
func baseIndex(mods []module, goFiles []diffparse.FileDiff, baseFiles func(dir string) (map[string][]byte, error)) (*index, error) {
	base := newIndex(mods)
	loaded := map[string]bool{}
	loadDir := func(dir string) error {
		if loaded[dir] {
			return nil
		}
		loaded[dir] = true
		m, err := baseFiles(dir)
		if err != nil {
			return fmt.Errorf("base files of %s: %w", dir, err)
		}
		for p, src := range m {
			if _, ok := base.files[p]; !ok {
				base.addFile(p, src)
			}
		}
		return nil
	}

	// A file moved to another directory keeps its symbols under the new package.
	for _, f := range goFiles {
		if f.OldPath == "" || f.NewPath == "" || path.Dir(f.OldPath) == path.Dir(f.NewPath) {
			continue
		}
		m, err := baseFiles(path.Dir(f.OldPath))
		if err != nil {
			return nil, fmt.Errorf("base files of %s: %w", path.Dir(f.OldPath), err)
		}
		if src, ok := m[f.OldPath]; ok {
			base.addFileAs(f.OldPath, src, path.Dir(f.NewPath))
		}
	}
	for _, f := range goFiles {
		for _, p := range []string{f.OldPath, f.NewPath} {
			if p != "" {
				if err := loadDir(path.Dir(p)); err != nil {
					return nil, err
				}
			}
		}
	}
	return base, nil
}

// deletedFrom returns the handler a line was deleted from, given the new-side
// line that now follows the place.
func deletedFrom(head *index, file string, next int, replaced bool) *decl {
	if replaced {
		return head.handlerAt(file, next, next)
	}
	return head.handlerAt(file, next-1, next)
}

// replaced reports whether added lines follow the block of deletions that l is part of.
func replaced(h diffparse.Hunk, l diffparse.Line) bool {
	for i := range h.Lines {
		if h.Lines[i].Kind == diffparse.KindDel && h.Lines[i].OldNo == l.OldNo {
			for ; i < len(h.Lines); i++ {
				if h.Lines[i].Kind != diffparse.KindDel {
					return h.Lines[i].Kind == diffparse.KindAdd
				}
			}
		}
	}
	return false
}

// ignoredDir reports whether the go tool and the index skip a directory.
func ignoredDir(name string) bool {
	return name == "vendor" || name == "testdata" || name == "node_modules" || (len(name) > 1 && (name[0] == '.' || name[0] == '_'))
}

// ignoredPath reports whether a file is inside an ignored directory.
func ignoredPath(p string) bool {
	for _, dir := range strings.Split(path.Dir(p), "/") {
		if ignoredDir(dir) {
			return true
		}
	}
	return false
}
