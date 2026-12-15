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
	base := newIndex(head.mods)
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

	var goFiles []diffparse.FileDiff
	for _, f := range files {
		if strings.HasSuffix(f.Path(), ".go") && len(f.Hunks) > 0 {
			goFiles = append(goFiles, f)
		}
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

	byID := map[analyzer.SymbolID]*analyzer.ChangedSymbol{}
	var order []analyzer.SymbolID
	touch := func(d *decl, hunk string) {
		id := d.sym.ID
		c := byID[id]
		if c == nil {
			c = &analyzer.ChangedSymbol{Symbol: d.sym, Change: analyzer.Deleted}
			if h, ok := head.syms[id]; ok {
				c.Symbol, c.Change = h.sym, analyzer.Added
				if _, ok := base.syms[id]; ok {
					c.Change = analyzer.Modified
				}
			}
			byID[id] = c
			order = append(order, id)
		}
		if n := len(c.HunkIDs); n == 0 || c.HunkIDs[n-1] != hunk {
			c.HunkIDs = append(c.HunkIDs, hunk)
		}
	}
	for _, f := range goFiles {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				switch l.Kind {
				case diffparse.KindAdd:
					for _, d := range head.atLine(f.NewPath, l.NewNo) {
						touch(d, h.ID)
					}
				case diffparse.KindDel:
					for _, d := range base.atLine(f.OldPath, l.OldNo) {
						touch(d, h.ID)
					}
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
