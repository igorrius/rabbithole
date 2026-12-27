package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// What callers of a function in PHP rely on: its parameters, what it returns, and
// whether it throws or ends the program.

func promisesPHP(r *reader, _ string, fn, body *ts.Node) []codeindex.Fact {
	var out []codeindex.Fact
	add := func(kind, text string, at *ts.Node) {
		out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: firstRow(at) + 1})
	}
	for _, p := range named(r.field(fn, "parameters")) {
		name := r.field(p, "name")
		if name == nil {
			continue
		}
		text, typ, value := strings.TrimLeft(r.text(name), "&.$"), codeindex.Unknown, r.field(p, "default_value")
		if value != nil || r.kind(p) == "variadic_parameter" {
			text += "?"
		}
		if t := r.field(p, "type"); t != nil {
			typ = r.phpType(t, true)
			if value != nil && strings.EqualFold(r.text(value), "null") && typ != codeindex.Unknown {
				typ += " | null"
			}
		}
		add(codeindex.FactParam, text+" "+typ, p)
	}

	result := codeindex.Unknown
	if t := r.field(fn, "return_type"); t != nil {
		if result = r.phpType(t, false); result != codeindex.Unknown {
			rest, had := codeindex.WithoutAlternatives(result, "null", "false")
			if rest != "" {
				result = rest
				for _, h := range had {
					add(codeindex.FactNil, h, t)
				}
			}
		}
	}
	add(codeindex.FactResult, result, fn)

	told := map[string]bool{}
	once := func(kind, text string, at *ts.Node) {
		if !told[kind+text] {
			told[kind+text] = true
			add(kind, text, at)
		}
	}
	var null, empty *ts.Node // the first returns without a value
	values := false
	var walk func(n *ts.Node, caught bool)
	walk = func(n *ts.Node, caught bool) {
		if r.function(n) == n || r.g.decls[r.kind(n)].kind != "" {
			return // it runs on its own
		}
		switch r.kind(n) {
		case "throw_expression":
			if !caught {
				once(codeindex.FactStop, "throw an error", n)
			}
		case "function_call_expression", "exit_statement", "name":
			if _, name := r.phpCall(n); name == "abort" {
				if !caught {
					once(codeindex.FactStop, "throw an error", n)
				}
			} else if r.leaves(n) && (r.kind(n) != "name" || r.kind(n.Parent()) == "expression_statement") {
				once(codeindex.FactStop, "end the program", n)
			}
		case "return_statement":
			switch list := named(n); {
			case len(list) == 0:
				empty = cmpNode(empty, n)
			case r.kind(list[0]) == "null":
				null = cmpNode(null, n)
			default:
				values = true
			}
		case "try_statement":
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
	if body != nil {
		walk(body, false)
	}
	if at := cmpNode(null, empty); result == codeindex.Unknown && values && at != nil {
		once(codeindex.FactNil, "null", at)
	}
	return out
}

// phpWider are types that take values of others, too.
var phpWider = map[string]string{"float": "float | int", "bool": "bool | false | true", "callable": "callable | Closure",
	"iterable": "iterable | array | Traversable | Generator | Collection", "object": codeindex.Unknown, "mixed": codeindex.Unknown}

var phpBuiltIn = regexp.MustCompile(`(?i)^(int|float|string|bool|array|callable|iterable|object|mixed|void|never|null|false|true|self|static|parent)$`)

// phpType writes a type the same way however the code does: "Order | null" for ?\App\Order.
// With wider, what else the type takes is in it.
func (v *view) phpType(t *ts.Node, wider bool) string {
	text := strings.Join(strings.Fields(v.text(t)), "")
	if bare, ok := strings.CutPrefix(text, "?"); ok {
		text = bare + "|null"
	}
	var all []string
	for _, x := range strings.Split(text, "|") {
		x = v.phpLast(x)
		if phpBuiltIn.MatchString(x) {
			x = strings.ToLower(x)
		}
		if w, ok := phpWider[x]; ok && (wider || w == codeindex.Unknown) {
			x = w
		}
		switch x {
		case codeindex.Unknown:
			return codeindex.Unknown
		case "self", "static":
			for p := t.Parent(); p != nil; p = p.Parent() {
				if name := v.field(p, "name"); name != nil && v.g.decls[v.kind(p)].holds {
					x = v.text(name)
					break
				}
			}
		}
		all = append(all, x)
	}
	return strings.Join(all, " | ")
}

var (
	// phpFound are places where frameworks look for classes, whoever names them.
	phpFound = regexp.MustCompile(`(^|/)(Policies|Listeners|Observers|Subscribers|Commands|Console|Providers|Events|Jobs|Migrations|migrations|Seeders|seeders|seeds|Factories|factories|Tests|tests|View|Livewire|Filament|Nova)/|\.blade\.php$|(^|/)config/|(^|/)_ide_helper`)
	// phpAnswers are classes something may look for by what they are.
	phpAnswers = regexp.MustCompile(`(?m)^[^\S\n]*(?:(?:abstract|final|readonly)\s+)*(?:class|enum|interface|trait)\s+\w+[^{]*\b(?:extends|implements)\b\s*(\\?[\w\\]*)`)
	phpInner   = regexp.MustCompile(`(?m)^[^\S\n]*(?:(?:final|static)\s+)*private\s+(?:(?:final|static)\s+)*function\b`)
)

func outsidePHP(path, name, text string) bool {
	if strings.Contains(text, "#[") || phpFound.MatchString(path) || strings.HasPrefix(name[strings.LastIndexByte(name, '.')+1:], "__") {
		return true
	}
	m := phpAnswers.FindStringSubmatch(text)
	return m != nil && !strings.HasSuffix(m[1], "Exception")
}

func innerPHP(text, _ string) bool { return phpInner.MatchString(text) }
