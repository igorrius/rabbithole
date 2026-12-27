// Package moved finds a line of an earlier commit in a later one, also when the
// function it is in has been moved to another place or another file.
//
// A diff follows lines; it shows moved code as deleted here and added there. This
// package looks for the declaration around the line. It says nothing when it is not
// certain which one that is now.
package moved

import (
	"slices"
	"strings"
	"unicode"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

const (
	// alike is the share of the lines a declaration in another place must have kept:
	// functions of the same name are often different ones.
	alike = 0.5
	// maxCells limits the comparison of two declarations, lines by lines.
	maxCells = 4_000_000
)

// File is a source with what it declares.
type File struct {
	Lines []string
	Decls []analyzer.Symbol
}

// Versions are two commits. Old and New read a file, or return nil if that is not
// possible or nothing is known of its language.
type Versions struct {
	Delta    []diffparse.FileDiff
	Old, New func(path string) *File
}

// Place is where a line is now.
type Place struct {
	// Path is empty if the file is gone, and what was in it, too.
	Path string
	Line int
	// Same: the line has not changed. Otherwise the place is where it was.
	Same bool
	// Moved: its declaration is in another file now.
	Moved bool
}

// Find follows a line.
func (v Versions) Find(path string, line int) Place {
	to, at, same := diffparse.Follow(v.Delta, path, line)
	p := Place{Path: to, Line: at, Same: same}
	if !slices.ContainsFunc(v.Delta, func(f diffparse.FileDiff) bool { return f.OldPath == path }) {
		return p
	}
	old := v.Old(path)
	if old == nil {
		return p
	}
	d, ok := old.around(line)
	if !ok {
		return p
	}
	if to != "" {
		now := v.New(to)
		if now == nil {
			return p
		}
		switch list := now.named(d.Name); len(list) {
		case 0: // it has left the file, or has another name
		case 1:
			n := list[0]
			if _, name, stays := diffparse.Follow(v.Delta, path, d.Loc.Line); holds(n, at) && (same || stays && name == n.Loc.Line) {
				return p
			}
			if m, ok := compare(old, d, now, n); ok {
				p.Line, p.Same = m.line(line)
			}
			return p
		default:
			return p // which one it was is not certain
		}
	}
	if there, m, ok := v.elsewhere(old, d); ok {
		p = Place{Path: there, Moved: there != to}
		p.Line, p.Same = m.line(line)
	}
	return p
}

// elsewhere finds the only declaration that is new in its file and is d.
func (v Versions) elsewhere(old *File, d analyzer.Symbol) (path string, m match, ok bool) {
	word := last(d.Name)
	var exact, similar []match
	paths := map[int]string{}
	for _, f := range v.Delta {
		if f.NewPath == "" || !adds(f, word) {
			continue
		}
		now := v.New(f.NewPath)
		if now == nil {
			continue
		}
		var before *File
		if f.OldPath != "" {
			if before = v.Old(f.OldPath); before == nil {
				continue
			}
		}
		for _, n := range now.Decls {
			full := n.Name == d.Name
			// A method may have become one of another type, or a function.
			retyped := callable(d) && callable(n) && last(n.Name) == word
			if !full && !retyped || before != nil && len(before.named(n.Name)) > 0 {
				continue
			}
			c, ok := compare(old, d, now, n)
			if !ok || c.share < alike {
				continue
			}
			c.id = len(paths)
			paths[c.id] = f.NewPath
			if full {
				exact = append(exact, c)
			} else {
				similar = append(similar, c)
			}
		}
	}
	if len(exact) == 0 {
		exact = similar
	}
	if len(exact) != 1 {
		return "", match{}, false
	}
	return paths[exact[0].id], exact[0], true
}

// adds reports whether a change of a file adds a line with the text.
func adds(f diffparse.FileDiff, text string) bool {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.OldNo == 0 && strings.Contains(l.Text, text) {
				return true
			}
		}
	}
	return false
}

func last(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

func callable(d analyzer.Symbol) bool {
	return d.Kind == analyzer.KindFunc || d.Kind == analyzer.KindMethod
}

func holds(d analyzer.Symbol, line int) bool { return d.Loc.StartLine <= line && line <= d.Loc.EndLine }

// around returns the innermost declaration with the line.
func (f *File) around(line int) (best analyzer.Symbol, ok bool) {
	for _, d := range f.Decls {
		if holds(d, line) && (!ok || d.Loc.EndLine-d.Loc.StartLine < best.Loc.EndLine-best.Loc.StartLine) {
			best, ok = d, true
		}
	}
	return best, ok
}

func (f *File) named(name string) (out []analyzer.Symbol) {
	for _, d := range f.Decls {
		if d.Name == name {
			out = append(out, d)
		}
	}
	return out
}

// code returns the lines of a declaration without the indentation they share, which
// changes when a function gets into a class or out of it.
func (f *File) code(d analyzer.Symbol) []string {
	from, to := d.Loc.StartLine-1, min(d.Loc.EndLine, len(f.Lines))
	if from < 0 || from >= to {
		return nil
	}
	shared := -1
	out := make([]string, 0, to-from)
	for _, l := range f.Lines[from:to] {
		l = strings.TrimRightFunc(l, unicode.IsSpace)
		out = append(out, l)
		if indent := len(l) - len(strings.TrimLeft(l, " \t")); l != "" && (shared < 0 || indent < shared) {
			shared = indent
		}
	}
	for i, l := range out {
		if l != "" {
			out[i] = l[shared:]
		}
	}
	return out
}

// match says which lines of a declaration are in another version of it.
type match struct {
	id       int
	from, to analyzer.Symbol
	lines    []int   // for each line of from its index in to, or -1
	share    float64 // of the lines that say something
}

// line returns where a line of from is, or was.
func (m match) line(line int) (int, bool) {
	i := line - m.from.Loc.StartLine
	if i < len(m.lines) && m.lines[i] >= 0 {
		return m.to.Loc.StartLine + m.lines[i], true
	}
	next := 0
	for _, at := range m.lines[:min(i, len(m.lines))] {
		if at >= 0 {
			next = at + 1
		}
	}
	return min(m.to.Loc.StartLine+next, m.to.Loc.EndLine), false
}

// compare finds the longest sequence of lines two declarations have in common.
func compare(old *File, d analyzer.Symbol, now *File, n analyzer.Symbol) (match, bool) {
	a, b := old.code(d), now.code(n)
	if len(a) == 0 || len(b) == 0 || (len(a)+1)*(len(b)+1) > maxCells {
		return match{}, false
	}
	w := len(b) + 1
	best := make([]int32, (len(a)+1)*w) // of the rest from i and j on
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				best[i*w+j] = best[(i+1)*w+j+1] + 1
			} else {
				best[i*w+j] = max(best[(i+1)*w+j], best[i*w+j+1])
			}
		}
	}
	m := match{from: d, to: n, lines: make([]int, len(a))}
	kept, all := 0, 0
	for i, j := 0, 0; i < len(a); i++ {
		m.lines[i] = -1
		for j < len(b) && a[i] != b[j] && best[i*w+j] == best[i*w+j+1] {
			j++
		}
		says := strings.ContainsFunc(a[i], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
		if says {
			all++
		}
		if j < len(b) && a[i] == b[j] {
			m.lines[i] = j
			j++
			if says {
				kept++
			}
		}
	}
	if all > 0 {
		m.share = float64(kept) / float64(all)
	}
	return m, true
}
