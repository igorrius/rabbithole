package codeindex

import (
	"sort"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// Changed maps diff lines to declarations: added lines to head, deleted lines to
// base. It looks at the given files only.
func Changed(head, base *Decls, files []diffparse.FileDiff) []analyzer.ChangedSymbol {
	byID := map[analyzer.SymbolID]*analyzer.ChangedSymbol{}
	var order []analyzer.SymbolID
	touch := func(d *Decl, change analyzer.Change, hunk string) {
		id := d.Sym.ID
		c := byID[id]
		if c == nil {
			c = &analyzer.ChangedSymbol{Symbol: d.Sym, Change: change}
			byID[id] = c
			order = append(order, id)
		}
		if n := len(c.HunkIDs); n == 0 || c.HunkIDs[n-1] != hunk {
			c.HunkIDs = append(c.HunkIDs, hunk)
		}
	}
	for _, f := range files {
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
		status := func(d *Decl) analyzer.Change {
			if d.Sym.Kind == analyzer.KindHandler {
				for n := d.Sym.Loc.StartLine; n <= d.Sym.Loc.EndLine; n++ {
					if !added[n] {
						return analyzer.Modified
					}
				}
				return analyzer.Added
			}
			if _, ok := base.Syms[d.Sym.ID]; ok {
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
					for _, d := range head.AtLine(f.NewPath, l.NewNo) {
						touch(d, status(d), h.ID)
					}
				case diffparse.KindDel:
					for _, old := range base.AtLine(f.OldPath, l.OldNo) {
						d := head.In(f.NewPath, old.Sym.ID)
						if d == nil {
							d = head.Syms[old.Sym.ID] // moved to another file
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
	return out
}

// deletedFrom returns the handler a line was deleted from, given the new-side
// line that now follows the place.
func deletedFrom(head *Decls, file string, next int, replaced bool) *Decl {
	if replaced {
		return head.HandlerAt(file, next, next)
	}
	return head.HandlerAt(file, next-1, next)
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
