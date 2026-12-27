package syntax

import (
	"bytes"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Fragments returns the whole pieces of syntax around a place or a selection, the
// smallest first; see analyzer.Analyzer.
func (g *Grammar) Fragments(path string, src []byte, from, to analyzer.Place) []analyzer.Fragment {
	var out []analyzer.Fragment
	if err := g.parse(path, src, func(v *view) { out = v.fragments(from, to) }); err != nil {
		return nil
	}
	return out
}

func (v *view) fragments(from, to analyzer.Place) []analyzer.Fragment {
	lo, ok1 := offset(v.src, from)
	hi, ok2 := offset(v.src, to)
	if !ok1 || !ok2 {
		return nil
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo == hi {
		lo, hi, ok1 = wordAt(v.src, lo)
	} else {
		lo, hi, ok1 = trim(v.src, lo, hi)
	}
	if !ok1 {
		return nil
	}
	var out []analyzer.Fragment // outermost first
	add := func(kind string, first, last, name *ts.Node) {
		f := analyzer.Fragment{Kind: kind, From: placeOf(first.StartPoint()), To: placeOf(last.EndPoint())}
		if name != nil {
			f.Name = placeOf(name.StartPoint())
		}
		if n := len(out); n > 0 && out[n-1].From == f.From && out[n-1].To == f.To {
			out = out[:n-1] // the inner one knows better what it is
		}
		out = append(out, f)
	}
	n, wrapped := v.root, false
	for n != nil {
		kind := v.kind(n)
		if isComment(kind) {
			return nil
		}
		member, isMember := v.g.members[kind]
		switch {
		case n == v.root || isList(kind):
			v.statements(kind, named(n), lo, hi, add)
		case isMember:
			add("name", n, n, v.field(n, member[1]))
			if before := v.field(n, member[0]); before != nil && int(before.EndByte()) < hi {
				slices.Reverse(out) // the name alone is less than what is meant
				return out
			}
		case v.g.wrappers[kind]:
			if d := v.wrappedIn(n); d != nil {
				add(v.pieceOf(d), n, n, v.nameOf(d))
			}
		case n.IsError() || wrapped || isPart(kind):
		default:
			add(v.pieceOf(n), n, n, v.nameOf(n))
		}
		wrapped = v.g.wrappers[kind] && v.wrappedIn(n) != nil
		var next *ts.Node
		for _, c := range named(n) {
			if int(c.StartByte()) <= lo && hi <= int(c.EndByte()) {
				next = c
				break
			}
		}
		if wrapped && next != nil && v.g.decls[v.kind(next)].kind == "" {
			wrapped = false // a decorator
		}
		n = next
	}
	slices.Reverse(out)
	return out
}

// wrappedIn returns the declaration in "export …" and the like.
func (v *view) wrappedIn(n *ts.Node) *ts.Node {
	for _, c := range named(n) {
		if _, ok := v.g.decls[v.kind(c)]; ok {
			return c
		}
	}
	return nil
}

// statements adds the run of statements a selection touches, if there are several.
func (v *view) statements(kind string, list []*ts.Node, lo, hi int, add func(kind string, first, last, name *ts.Node)) {
	if strings.Contains(kind, "arguments") || strings.Contains(kind, "parameter") || strings.HasSuffix(kind, "_list") {
		return
	}
	var first, last *ts.Node
	for _, s := range list {
		if int(s.EndByte()) > lo && int(s.StartByte()) < hi && !isComment(v.kind(s)) {
			if first == nil {
				first = s
			}
			last = s
		}
	}
	if first != last {
		add("statements", first, last, nil)
	}
}

// isList reports whether a node only holds others.
func isList(kind string) bool {
	switch kind {
	case "block", "compound_statement", "parameters", "arguments", "token_tree":
		return true
	}
	for _, end := range []string{"_block", "_body", "_list", "_parameters", "_arguments"} {
		if strings.HasSuffix(kind, end) {
			return true
		}
	}
	return false
}

// isPart reports whether a node is no piece of code by itself, such as the text
// within quotes.
func isPart(kind string) bool {
	switch kind {
	case "string_fragment", "string_content", "string_literal_content", "string_start", "string_end", "escape_sequence", "type_annotation", "argument":
		return true
	}
	return false
}

func (v *view) pieceOf(n *ts.Node) string {
	kind := v.kind(n)
	if d, ok := v.g.decls[kind]; ok {
		if d.kind == analyzer.KindFunc && d.value == "" {
			return "function"
		}
		return "declaration"
	}
	switch {
	case v.g.calls[kind] != "":
		return "call"
	case kind == "name" || strings.HasSuffix(kind, "identifier") || kind == "variable_name" || kind == "this" || kind == "self":
		return "name"
	case strings.HasSuffix(kind, "_statement"):
		return "statement"
	case strings.HasSuffix(kind, "_declaration") || strings.HasSuffix(kind, "_item") || strings.HasSuffix(kind, "_declarator") || strings.HasSuffix(kind, "parameter") || strings.HasSuffix(kind, "_definition"):
		return "declaration"
	}
	return "expression"
}

// nameOf returns the name a piece of code is about, or nil.
func (v *view) nameOf(n *ts.Node) *ts.Node {
	if n == nil {
		return nil
	}
	kind := v.kind(n)
	if m, ok := v.g.members[kind]; ok {
		return v.field(n, m[1])
	}
	if f, ok := v.g.calls[kind]; ok {
		return v.nameOf(v.field(n, f))
	}
	if v.pieceOf(n) == "name" {
		return n
	}
	if id := v.field(n, "name"); id != nil {
		return id
	}
	if rl := v.g.decls[kind]; rl.name != "" && rl.name != "-" {
		return v.field(n, rl.name)
	}
	if list := named(n); len(list) > 0 && (kind == "expression_statement" || kind == "await_expression" || strings.HasPrefix(kind, "parenthesized") || v.g.decls[kind].each != "") {
		return v.nameOf(list[0])
	}
	return nil
}

// Declared finds the declaration whose name is on a line of a source.
func (g *Grammar) Declared(path string, src []byte, line int) (analyzer.Declared, bool) {
	f, err := g.Read(path, path, src)
	if err != nil {
		return analyzer.Declared{}, false
	}
	for _, d := range f.Decls {
		if l := d.Sym.Loc; l.Line == line {
			return analyzer.Declared{From: l.StartLine, To: l.EndLine, Doc: commentOf(src[d.Start:d.End])}, true
		}
	}
	return analyzer.Declared{}, false
}

// Outline lists the declarations of a source.
func (g *Grammar) Outline(path string, src []byte) []analyzer.Symbol {
	f, err := g.Read(path, path, src)
	if err != nil {
		return nil
	}
	return f.Symbols()
}

// commentOf returns the text of the comment code starts with.
func commentOf(code []byte) string {
	var out []string
	block := false
	for _, line := range strings.Split(string(code), "\n") {
		line = strings.TrimSpace(line)
		begins := strings.HasPrefix(line, "/*")
		if !block && !begins && !strings.HasPrefix(line, "//") && (!strings.HasPrefix(line, "#") || strings.HasPrefix(line, "#[")) {
			break
		}
		if begins {
			block = true
		}
		ends := block && strings.HasSuffix(line, "*/")
		line = strings.TrimSuffix(line, "*/")
		out = append(out, strings.TrimSpace(strings.TrimLeft(line, "/*#!")))
		block = block && !ends
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func offset(src []byte, p analyzer.Place) (int, bool) {
	if p.Line < 1 || p.Col < 1 {
		return 0, false
	}
	off := 0
	for range p.Line - 1 {
		i := bytes.IndexByte(src[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	off += p.Col - 1
	return off, off <= len(src)
}

func word(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordAt returns the word that contains or touches a position, otherwise the
// character after or before it. False means there is only space.
func wordAt(src []byte, at int) (from, to int, ok bool) {
	from, to = at, at
	for from > 0 {
		r, n := utf8.DecodeLastRune(src[:from])
		if !word(r) {
			break
		}
		from -= n
	}
	for to < len(src) {
		r, n := utf8.DecodeRune(src[to:])
		if !word(r) {
			break
		}
		to += n
	}
	if from < to {
		return from, to, true
	}
	if r, n := utf8.DecodeRune(src[at:]); n > 0 && !unicode.IsSpace(r) {
		return at, at + n, true
	}
	if r, n := utf8.DecodeLastRune(src[:at]); n > 0 && !unicode.IsSpace(r) {
		return at - n, at, true
	}
	return 0, 0, false
}

func trim(src []byte, from, to int) (int, int, bool) {
	s := src[from:to]
	from += len(s) - len(bytes.TrimLeftFunc(s, unicode.IsSpace))
	to -= len(s) - len(bytes.TrimRightFunc(s, unicode.IsSpace))
	return from, to, from < to
}
