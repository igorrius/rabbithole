package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// What callers of a function in Java and C# rely on: its parameters, what it returns, and
// whether it throws or ends the program.

// bracesPromises are the types and calls of one of the languages.
type bracesPromises struct {
	// wider are types that take values of others, too. A result of such a type may become
	// one of the others without harm.
	wider map[string][]string
	// anything takes every value.
	anything *regexp.Regexp
	// spaces are the beginnings of names that say only where a type is.
	spaces *regexp.Regexp
	// later are types of results that come once somebody waits for them.
	later *regexp.Regexp
	ends  set // calls that end the program
	// named: a call may give a parameter by its name.
	named bool
}

var notDone = regexp.MustCompile(`NotImplemented|UnsupportedOperation|NotSupported`)

func promisesBraces(p *bracesPromises) func(r *reader, name string, fn, body *ts.Node) []codeindex.Fact {
	return func(r *reader, _ string, fn, body *ts.Node) []codeindex.Fact {
		var out []codeindex.Fact
		told := map[string]bool{}
		add := func(kind, text string, at *ts.Node) {
			out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: firstRow(at) + 1})
		}
		once := func(kind, text string, at *ts.Node) {
			if !told[kind+text] {
				told[kind+text] = true
				add(kind, text, at)
			}
		}
		list := r.field(fn, "parameters")
		parameters := named(list)
		for i, c := range parameters {
			switch r.kind(c) {
			case "formal_parameter", "parameter":
				id, t := r.field(c, "name"), r.field(c, "type")
				if id == nil || t == nil {
					continue
				}
				text, typ := r.text(id), p.typed(r.view, t)
				inner := named(c)
				optional := !same(inner[len(inner)-1], id) && r.kind(inner[len(inner)-1]) != "dimensions"
				if rest, nullable := strings.CutSuffix(typ, "?"); nullable {
					typ = rest + " | null"
				}
				if p.named {
					add(codeindex.FactKeyword, text, c)
				}
				if optional {
					text += "?"
				}
				add(codeindex.FactParam, text+" "+typ, c)
			case "spread_parameter":
				var t *ts.Node
				for _, x := range named(c) {
					if kind := r.kind(x); kind == "variable_declarator" && t != nil {
						add(codeindex.FactParam, r.text(r.field(x, "name"))+"? "+p.typed(r.view, t), c)
					} else if kind != "modifiers" {
						t = x
					}
				}
			case "array_type": // "params string[] a" has no node of its own
				if i+1 < len(parameters) && r.kind(parameters[i+1]) == "identifier" {
					add(codeindex.FactParam, r.text(parameters[i+1])+"? "+p.typed(r.view, c), c)
				}
			}
		}

		result := codeindex.Unknown
		if t := cmpNode(r.field(fn, "returns"), r.field(fn, "type")); t != nil {
			result = p.typed(r.view, t)
			if m := p.later.FindStringSubmatch(result); m != nil {
				add(codeindex.FactAsync, "", t)
				result = cmpText(m[1], "void")
			}
			if rest, nullable := strings.CutSuffix(result, "?"); nullable {
				result = rest
				once(codeindex.FactNil, "null", t)
			}
		}
		add(codeindex.FactResult, result, fn)
		for _, a := range r.annotations(fn) {
			if a.name == "Nullable" || a.name == "CheckForNull" || a.name == "MaybeNull" {
				once(codeindex.FactNil, "null", a.node)
			}
		}

		var walk func(n *ts.Node, caught bool)
		walk = func(n *ts.Node, caught bool) {
			kind := r.kind(n)
			if bracesFunctions[kind] || bracesTypes[kind] || kind == "class_body" {
				return // it runs on its own
			}
			switch kind {
			case "throw_statement", "throw_expression":
				if !caught && !notDone.MatchString(r.text(n)) {
					once(codeindex.FactStop, "throw an error", n)
				}
			case "method_invocation", "invocation_expression":
				if p.ends[r.called(n)] {
					once(codeindex.FactStop, "end the program", n)
				}
			case "return_statement":
				if list := named(n); len(list) > 0 && r.gives(list[0], "null_literal") {
					once(codeindex.FactNil, "null", n)
				}
			case "try_statement", "try_with_resources_statement":
				catches := false
				for _, c := range named(n) {
					catches = catches || r.kind(c) == "catch_clause"
				}
				for _, c := range named(n) {
					// An error for another one is no news: something could fail before too.
					walk(c, caught || r.kind(c) == "catch_clause" || catches && same(c, r.field(n, "body")))
				}
				return
			}
			for _, c := range named(n) {
				walk(c, caught)
			}
		}
		for _, c := range named(body) {
			walk(c, false)
		}
		return out
	}
}

func cmpText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// gives reports whether an expression, or a branch of it, is of a kind.
func (v *view) gives(n *ts.Node, kind string) bool {
	switch v.kind(n) {
	case kind:
		return true
	case "ternary_expression", "conditional_expression":
		return v.gives(v.field(n, "consequence"), kind) || v.gives(v.field(n, "alternative"), kind)
	case "parenthesized_expression":
		if list := named(n); len(list) > 0 {
			return v.gives(list[0], kind)
		}
	}
	return false
}

// typed writes a type the same way however the code does, with what else it takes.
func (p *bracesPromises) typed(v *view, t *ts.Node) string {
	text := strings.Join(strings.Fields(v.text(t)), " ")
	text = strings.NewReplacer(", ", ",", " <", "<", "< ", "<", " >", ">").Replace(text)
	text = p.spaces.ReplaceAllString(text, "")
	bare, nullable := strings.CutSuffix(text, "?")
	if p.anything.MatchString(bare) {
		return codeindex.Unknown
	}
	name, of := bare, ""
	if at := strings.IndexByte(bare, '<'); at > 0 && strings.HasSuffix(bare, ">") {
		name, of = bare[:at], bare[at:]
	}
	all := []string{bare}
	for _, w := range p.wider[name] {
		all = append(all, w+of)
	}
	if out := strings.Join(all, " | "); !nullable {
		return out
	} else if len(all) > 1 {
		return out + " | null"
	}
	return bare + "?"
}

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`(?m)^\s*//.*$`)
	// oneAnnotation is one of Java, or a list of attributes of C#, at the start.
	oneAnnotation = regexp.MustCompile(`^(?:@([\w.]+)\s*(?:\((?:[^()"]|"(?:[^"\\]|\\.)*"|\((?:[^()"]|"(?:[^"\\]|\\.)*")*\))*\))?|\[((?:[^\[\]"]|"(?:[^"\\]|\\.)*"|\[[^\]]*\])*)\])\s*`)
	oneModifier   = regexp.MustCompile(`^(public|protected|private|internal|static|final|abstract|sealed|non-sealed|strictfp|synchronized|native|default|transient|volatile|readonly|partial|unsafe|async|virtual|override|extern|new|file|ref|const)\s+`)
	attributeName = regexp.MustCompile(`(?:^|,)\s*(?:\w+\s*:\s*)?([\w.]+)`)
	insideParens  = regexp.MustCompile(`\([^()]*\)`)
)

// headOfDeclaration splits what stands before a declaration: its annotations by their
// last names, its modifiers, and the rest.
func headOfDeclaration(text string) (annotations, modifiers []string, rest string) {
	rest = strings.TrimSpace(lineComment.ReplaceAllString(blockComment.ReplaceAllString(text, ""), ""))
	for {
		if strings.HasPrefix(rest, "@interface") {
			return annotations, modifiers, rest
		}
		if m := oneAnnotation.FindStringSubmatch(rest); m != nil {
			if m[1] != "" {
				annotations = append(annotations, lastName(m[1]))
			}
			list := m[2]
			for insideParens.MatchString(list) {
				list = insideParens.ReplaceAllString(list, "")
			}
			for _, a := range attributeName.FindAllStringSubmatch(list, -1) {
				annotations = append(annotations, strings.TrimSuffix(lastName(a[1]), "Attribute"))
			}
			rest = rest[len(m[0]):]
			continue
		}
		m := oneModifier.FindStringSubmatch(rest)
		if m == nil {
			return annotations, modifiers, rest
		}
		modifiers = append(modifiers, m[1])
		rest = rest[len(m[0]):]
	}
}

// innerBraces reports whether a method says that it is private.
func innerBraces(text, _ string) bool {
	_, modifiers, _ := headOfDeclaration(text)
	return slices.Contains(modifiers, "private")
}
