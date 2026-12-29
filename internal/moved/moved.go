// Package moved finds a line of an earlier commit in a later one, also when the
// function it is in has been moved to another place or another file, or renamed.
//
// A diff follows lines; it shows moved code as deleted here and added there. This
// package looks for the declaration around the line. It says nothing when it is not
// certain which one that is now.
package moved

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

const (
	// alike is the share of the lines a declaration in another place must have kept:
	// functions of the same name are often different ones.
	alike = 0.5
	// renamedAlike is the same for one with another name, in both directions: only the
	// code says that it is the same one.
	renamedAlike = 0.6
	// apart is how much better it must be than the next one that comes into question.
	apart = 0.1
	// minKept lines must be the same: many short functions look alike.
	minKept = 4
	// minOwn of them must be in no other place of the old file, unless nearly everything
	// is the same: handling errors looks alike everywhere.
	minOwn  = 2
	exactly = 0.9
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
	// Was is the name its declaration had, if it has been renamed.
	Was string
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
		case 0: // it has left the file, or has another name; see below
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
	there, m, found := v.elsewhere(old, d)
	was := ""
	if found == 0 {
		if there, m, found = v.renamed(path, old, d, to); found == 1 {
			was = d.Name
			if p.Same && there == to && holds(m.to, at) {
				p.Was = was
				return p
			}
		}
	}
	if found == 1 {
		p = Place{Path: there, Moved: there != to, Was: was}
		p.Line, p.Same = m.line(line)
	}
	return p
}

// elsewhere finds the declarations that are new in their file and are d by name and
// code. The first is of use only if it is the only one.
func (v Versions) elsewhere(old *File, d analyzer.Symbol) (path string, m match, found int) {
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
	if len(exact) == 0 {
		return "", match{}, 0
	}
	return paths[exact[0].id], exact[0], len(exact)
}

// renamed finds the declaration that has the code of d under a name that is new in its
// file. Another one must not have nearly as much of it, on either side: of similar
// functions one may have been deleted and another one renamed.
func (v Versions) renamed(from string, old *File, d analyzer.Symbol, to string) (path string, m match, found int) {
	code := telling(old.code(d))
	if len(code) < minKept {
		return "", match{}, 0
	}
	next := 0.0
	for _, f := range v.Delta {
		if f.NewPath == "" || f.NewPath != to && !touches(f, code, true) {
			continue
		}
		now, before := v.New(f.NewPath), (*File)(nil)
		if f.OldPath != "" {
			before = v.Old(f.OldPath)
		}
		if now == nil || f.OldPath != "" && before == nil {
			continue
		}
		for _, n := range now.Decls {
			if !similarKind(d, n) || before != nil && len(before.named(n.Name)) > 0 {
				continue
			}
			c, ok := compare(old, d, now, n)
			if !ok || c.both() <= next {
				continue
			}
			if c.both() > m.both() {
				next, m, path = m.both(), c, f.NewPath
			} else {
				next = c.both()
			}
		}
	}
	if m.both() < renamedAlike || m.kept < minKept || m.both()-next < apart {
		return "", match{}, 0
	}
	if m.both() < exactly && m.own(old) < minOwn {
		return "", match{}, 0
	}
	now := v.New(path)
	code = telling(now.code(m.to))
	for _, f := range v.Delta {
		if f.OldPath == "" || f.OldPath != from && f.NewPath != path && !touches(f, code, false) {
			continue
		}
		before, after := v.Old(f.OldPath), (*File)(nil)
		if f.NewPath != "" {
			after = v.New(f.NewPath)
		}
		if before == nil {
			continue
		}
		for _, o := range before.Decls {
			if f.OldPath == from && o.Loc == d.Loc || !similarKind(o, m.to) || after != nil && len(after.named(o.Name)) > 0 {
				continue
			}
			if c, ok := compare(before, o, now, m.to); ok && m.both()-c.both() < apart {
				return "", match{}, 0
			}
		}
	}
	return path, m, 1
}

func similarKind(a, b analyzer.Symbol) bool {
	return callable(a) && callable(b) || a.Kind == analyzer.KindType && b.Kind == analyzer.KindType
}

// telling returns the lines that are more than punctuation, without indentation.
func telling(code []string) (out []string) {
	for _, l := range code {
		if says(l) {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

func says(line string) bool {
	return strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// touches reports whether a change of a file adds, or deletes, a good part of the code.
// It saves reading files that have nothing to do with it. Lines git has taken for
// others are missing, so it asks for less than has to be the same in the end.
func touches(f diffparse.FileDiff, code []string, added bool) bool {
	lines := map[string]bool{}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if added && l.OldNo == 0 || !added && l.NewNo == 0 {
				lines[strings.TrimSpace(l.Text)] = true
			}
		}
	}
	n := 0
	for _, l := range code {
		if lines[l] {
			n++
		}
	}
	return float64(n) >= renamedAlike/2*float64(len(code))
}

// replaceWord replaces a name where it stands alone.
func replaceWord(line, name, with string) string {
	if name == "" || name == with || !strings.Contains(line, name) {
		return line
	}
	part := func(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	var out strings.Builder
	rest, before := line, rune(0)
	for {
		i := strings.Index(rest, name)
		if i < 0 {
			out.WriteString(rest)
			return out.String()
		}
		if i > 0 {
			before, _ = utf8.DecodeLastRuneInString(rest[:i])
		}
		after, _ := utf8.DecodeRuneInString(rest[i+len(name):])
		out.WriteString(rest[:i])
		if part(before) || part(after) {
			out.WriteString(name)
		} else {
			out.WriteString(with)
		}
		before, _ = utf8.DecodeLastRuneInString(name)
		rest = rest[i+len(name):]
	}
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
	same     []bool  // whether it is the same but for the name of the declaration
	kept     int     // lines that say something and are in both
	share    float64 // of those of from
	covers   float64 // of those of to
}

// both is the share in the version that has more besides.
func (m match) both() float64 { return min(m.share, m.covers) }

// own counts the lines in both versions that are nowhere else in the old file.
func (m match) own(old *File) (n int) {
	times := map[string]int{}
	for _, l := range old.Lines {
		times[strings.TrimSpace(l)]++
	}
	for i, at := range m.lines {
		if l := strings.TrimSpace(old.Lines[m.from.Loc.StartLine-1+i]); at >= 0 && says(l) && times[l] == 1 {
			n++
		}
	}
	return n
}

// line returns where a line of from is, or was.
func (m match) line(line int) (int, bool) {
	i := line - m.from.Loc.StartLine
	if i < len(m.lines) && m.lines[i] >= 0 {
		return m.to.Loc.StartLine + m.lines[i], m.same[i]
	}
	next := 0
	for _, at := range m.lines[:min(i, len(m.lines))] {
		if at >= 0 {
			next = at + 1
		}
	}
	return min(m.to.Loc.StartLine+next, m.to.Loc.EndLine), false
}

// compare finds the longest sequence of lines two declarations have in common. Where
// they name themselves, another name makes no difference.
func compare(old *File, d analyzer.Symbol, now *File, n analyzer.Symbol) (match, bool) {
	a, b := old.code(d), now.code(n)
	if len(a) == 0 || len(b) == 0 || (len(a)+1)*(len(b)+1) > maxCells {
		return match{}, false
	}
	raw := slices.Clone(a)
	for i, l := range a {
		a[i] = replaceWord(l, last(d.Name), last(n.Name))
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
	m := match{from: d, to: n, lines: make([]int, len(a)), same: make([]bool, len(a))}
	all := 0
	for i, j := 0, 0; i < len(a); i++ {
		m.lines[i] = -1
		for j < len(b) && a[i] != b[j] && best[i*w+j] == best[i*w+j+1] {
			j++
		}
		if says(a[i]) {
			all++
		}
		if j < len(b) && a[i] == b[j] {
			m.lines[i], m.same[i] = j, raw[i] == b[j]
			j++
			if says(a[i]) {
				m.kept++
			}
		}
	}
	if all > 0 {
		m.share = float64(m.kept) / float64(all)
	}
	if n := len(telling(b)); n > 0 {
		m.covers = float64(m.kept) / float64(n)
	}
	return m, true
}
