package syntax

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// What callers of a function in Python rely on: its parameters and their names, what it
// returns, and whether it raises or ends the program.

func promisesPY(r *reader, name string, fn, body *ts.Node) []codeindex.Fact {
	var out, byName []codeindex.Fact
	add := func(kind, text string, at *ts.Node) {
		out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: firstRow(at) + 1})
	}
	keywords := false // only by name from here
	for i, p := range named(r.field(fn, "parameters")) {
		kind := r.kind(p)
		switch kind {
		case "keyword_separator":
			keywords = true
			continue
		case "positional_separator": // those before can not be given by name
			out = slices.DeleteFunc(out, func(f codeindex.Fact) bool { return f.Kind == codeindex.FactKeyword })
			continue
		}
		id, typ, value := cmpNode(r.field(p, "name"), p), codeindex.Unknown, r.field(p, "value")
		if list := named(p); kind == "typed_parameter" && len(list) > 0 {
			id = list[0]
		}
		if t := r.field(p, "type"); t != nil {
			typ = r.pyType(t, true)
			if value != nil && r.kind(value) == "none" && typ != codeindex.Unknown {
				typ += " | None"
			}
		}
		called := strings.TrimLeft(r.text(id), "*")
		switch splat := r.kind(id); {
		case i == 0 && (called == "self" || called == "cls" || called == "mcs"):
		case splat == "dictionary_splat_pattern":
			add(codeindex.FactKeyword, "**", p)
		case splat == "list_splat_pattern":
			keywords = true
			add(codeindex.FactParam, called+"? "+typ, p)
		default:
			add(codeindex.FactKeyword, called, p)
			switch {
			case !keywords && value != nil:
				add(codeindex.FactParam, called+"? "+typ, p)
			case !keywords:
				add(codeindex.FactParam, called+" "+typ, p)
			case value == nil:
				byName = append(byName, codeindex.Fact{Kind: codeindex.FactParam, Text: called + " " + typ, Line: firstRow(p) + 1})
			}
		}
	}
	// Their order means nothing. Those that may be left out are noted by their names only.
	slices.SortFunc(byName, func(a, b codeindex.Fact) int { return strings.Compare(a.Text, b.Text) })
	out = append(out, byName...)

	result := codeindex.Unknown
	if t := r.field(fn, "return_type"); t != nil {
		result = r.pyType(t, false)
		if rest, had := codeindex.WithoutAlternatives(result, "None"); len(had) > 0 {
			if result = rest; rest == "" {
				result = "void"
			} else {
				add(codeindex.FactNil, "None", t)
			}
		}
	}
	add(codeindex.FactResult, result, fn)

	told := map[string]bool{}
	stops := func(text string, at *ts.Node) {
		if !told[text] {
			told[text] = true
			add(codeindex.FactStop, text, at)
		}
	}
	var none *ts.Node // the first return of nothing
	values, yields := false, false
	var walk func(n *ts.Node, caught bool)
	walk = func(n *ts.Node, caught bool) {
		switch r.kind(n) {
		case "function_definition", "class_definition", "lambda":
			return // it runs on its own
		case "raise_statement":
			if text := r.text(n); !caught && !strings.Contains(text, "NotImplemented") {
				stops("raise an error", n)
			}
		case "call":
			if pyLeaves[r.callee(n)] {
				stops("end the program", n)
			}
		case "yield":
			yields = true
		case "return_statement":
			if list := named(n); len(list) == 0 || r.kind(list[0]) == "none" {
				none = cmpNode(none, n)
			} else {
				values = true
			}
		case "try_statement":
			catches := false
			for _, c := range named(n) {
				catches = catches || r.kind(c) == "except_clause"
			}
			for _, c := range named(n) {
				// An error for another one is no news: something could fail before too.
				walk(c, caught || r.kind(c) == "except_clause" || catches && same(c, r.field(n, "body")))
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
	if result == codeindex.Unknown && values && !yields && none != nil {
		add(codeindex.FactNil, "None", none)
	}
	return out
}

var (
	pyTyping   = regexp.MustCompile(`\b(?:typing|typing_extensions|t|collections\.abc|abc|datetime|decimal|uuid)\.([A-Z]\w*)`)
	pyBuiltIn  = regexp.MustCompile(`\b(List|Dict|Set|FrozenSet|Tuple|Type)\[`)
	pyWhole    = regexp.MustCompile(`^(List|Dict|Set|FrozenSet|Tuple|Type)$`)
	pyOptional = regexp.MustCompile(`^(Optional|Union|Annotated|Final|ClassVar|Required|NotRequired)\[(.*)\]$`)
	pyArgument = regexp.MustCompile(`^(\w+)\[(.*)\]$`)
	// pyWider are types that take values of others, too.
	pyWider = map[string][]string{
		"float": {"int"}, "complex": {"float", "int"},
		"Sequence": {"list", "tuple"}, "Collection": {"list", "tuple", "set", "frozenset", "Sequence"}, "Iterable": {"list", "tuple", "set", "frozenset", "dict", "Sequence", "Collection", "Iterator", "Generator"},
		"Mapping": {"dict", "MutableMapping"}, "MutableMapping": {"dict"}, "MutableSequence": {"list"}, "AbstractSet": {"set", "frozenset"},
	}
)

// pyType writes a type the same way however the code does: "Order | None" for
// Optional["Order"]. With wider, what else the type takes is in it.
func (v *view) pyType(t *ts.Node, wider bool) string {
	text := strings.Join(strings.Fields(v.text(t)), " ")
	text = strings.NewReplacer(`"`, "", `'`, "", ", ", ",").Replace(text)
	text = pyTyping.ReplaceAllString(text, "$1")
	text = pyBuiltIn.ReplaceAllStringFunc(text, strings.ToLower)
	var all []string
	for _, x := range pyAlternatives(text) {
		if pyWhole.MatchString(x) {
			x = strings.ToLower(x)
		}
		if x == "Any" || x == "object" || x == "" {
			return codeindex.Unknown
		}
		all = append(all, x)
		if !wider {
			continue
		}
		name, of := x, ""
		if m := pyArgument.FindStringSubmatch(x); m != nil {
			name, of = m[1], "["+m[2]+"]"
		}
		for _, w := range pyWider[name] {
			all = append(all, w+of)
			if w == "tuple" && of != "" {
				all = append(all, "tuple["+strings.Trim(of, "[]")+",...]")
			}
		}
	}
	return strings.Join(all, " | ")
}

// pyAlternatives splits "A | B", Union[A, B] and Optional[A].
func pyAlternatives(text string) []string {
	var out []string
	for _, x := range codeindex.Split(text, "|") {
		m := pyOptional.FindStringSubmatch(x)
		if m == nil {
			out = append(out, x)
			continue
		}
		parts := codeindex.Split(m[2], ",")
		switch m[1] {
		case "Optional":
			out = append(append(out, pyAlternatives(m[2])...), "None")
		case "Union":
			for _, p := range parts {
				out = append(out, pyAlternatives(p)...)
			}
		default: // only the first one is the type
			out = append(out, pyAlternatives(parts[0])...)
		}
	}
	return out
}

var (
	// pyFound are places where frameworks look for code, whoever names it.
	pyFound = regexp.MustCompile(`(^|/)(migrations|management/commands|templatetags|alembic|versions|plugins|dags|scripts|examples?|docs?)/|(^|/)(settings|config|conf|constants|setup|manage|conftest|noxfile|tasks|fabfile|wsgi|asgi|urls|admin|apps|signals|receivers|gunicorn\w*|\w*settings|\w*config|\w*_conf|__main__)\.py$|(^|/)(settings|config)/`)
	// pyPlainDecorators do not tell anybody of what they decorate.
	pyPlainDecorators = regexp.MustCompile(`^@(staticmethod|classmethod|property|cached_property|functools\.\w+|lru_cache|cache|wraps|contextmanager|asynccontextmanager|contextlib\.\w+|dataclass|dataclasses\.dataclass|final|typing\.final|total_ordering)\b`)
	pyDecorated       = regexp.MustCompile(`(?m)^[^\S\n]*@[\w.]+`)
	pyDeclares        = regexp.MustCompile(`(?m)^[^\S\n]*(?:(?:async\s+)?def|class)\s+\w+`)
	pyClass           = regexp.MustCompile(`\bclass\s+\w+$`)
	pyGeneric         = regexp.MustCompile(`^\[[^\]]*\]`)
	// pyPlainBases are classes that nobody looks for because of them.
	pyPlainBases = regexp.MustCompile(`^(object|ABC|Protocol|Generic|BaseModel|TypedDict|NamedTuple|Enum|StrEnum|IntEnum|Flag|IntFlag|str|int|dict|list|\w*Exception|\w*Error)$`)
	pyNamed      = regexp.MustCompile(`^(main|run|app|application|handler|\w+_handler|setup|teardown|load_tests|pytest_\w+|celery|cli|register|on_\w+|visit_\w+|downgrade|upgrade)$`)
	pyConstant   = regexp.MustCompile(`^_*[A-Z][A-Z0-9_]*$|^_[a-z]\w*$`)
	pyPrivate    = regexp.MustCompile(`(?m)^[^\S\n]*(?:async\s+)?def\s+(_\w*)`)
)

// headPY is the text of a declaration up to its name, with its decorators.
func headPY(text string) string {
	if at := pyDeclares.FindStringIndex(text); at != nil {
		return text[:at[1]]
	}
	return ""
}

func outsidePY(path, name, text string) bool {
	last := lastName(name)
	if pyFound.MatchString(path) || strings.HasPrefix(last, "__") && strings.HasSuffix(last, "__") || pyNamed.MatchString(last) || last == "_" {
		return true
	}
	head := headPY(text)
	if head == "" { // a variable
		return !pyConstant.MatchString(last)
	}
	for _, d := range pyDecorated.FindAllString(head, -1) {
		if !pyPlainDecorators.MatchString(strings.TrimSpace(d)) {
			return true
		}
	}
	return !plainBases(text)
}

// plainBases reports whether a class has only bases that nobody looks for it because of.
// What is no class has none.
func plainBases(text string) bool {
	head := headPY(text)
	rest, isClass := text[len(head):], pyClass.MatchString(head)
	if m := pyGeneric.FindString(rest); m != "" {
		rest = rest[len(m):]
	}
	if !isClass || !strings.HasPrefix(rest, "(") {
		return true
	}
	depth := 0
	for i, c := range rest {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			rest = rest[1:i]
			break
		}
	}
	for _, b := range codeindex.Split(rest, ",") {
		b, _, _ = strings.Cut(b, "[")
		if !strings.Contains(b, "=") && !pyPlainBases.MatchString(lastName(b)) {
			return false
		}
	}
	return true
}

// innerPY reports whether a method is private and nothing its class inherits may ask for it.
func innerPY(text, class string) bool {
	m := pyPrivate.FindStringSubmatch(text)
	return m != nil && !strings.HasSuffix(m[1], "__") && class != "" && plainBases(class)
}

// unwaitedPY is Unwaited for Python: p is around the call, or the parentheses it is in.
func (v *view) unwaitedPY(at, p *ts.Node) bool {
	switch v.kind(p) {
	case "block", "module", "expression_statement", "binary_operator", "comparison_operator", "boolean_operator", "not_operator", "unary_operator",
		"subscript", "attribute", "interpolation", "if_statement", "elif_clause", "while_statement", "list_splat", "dictionary_splat":
		return true
	case "for_statement", "for_in_clause":
		return same(at, v.field(p, "right")) && !v.async(p)
	case "conditional_expression":
		list := named(p)
		return len(list) == 3 && same(at, list[1])
	case "assignment":
		left := v.field(p, "left")
		if left == nil {
			return false
		}
		if kind := v.kind(left); kind == "pattern_list" || kind == "tuple_pattern" || kind == "list_pattern" {
			return true
		}
		// It may be waited for later, or handed on.
		name := regexp.QuoteMeta(v.text(left))
		later := regexp.MustCompile(`\b(await|return|yield)\s+` + name + `\b|\b` + name + `\s*[,)\]}]`)
		return !later.Match(v.src[p.EndByte():])
	}
	return false
}

// Given is what a call gives: how many values in order, and others by their names. All:
// there are no more in *args and **kwargs.
type Given struct {
	Positional int
	Names      []string
	All        bool
}

// Given reads the call with its name at a place, for languages whose calls may name
// parameters.
func (g *Grammar) Given(path string, src []byte, line, col int) (out Given, ok bool) {
	if g.id != "py" {
		return out, false
	}
	_ = g.parse(path, src, func(v *view) { // nothing is said of a file that cannot be read
		call := v.callAt(line, col)
		if call == nil {
			return
		}
		args, byName, all := v.pyArgs(call)
		out, ok = Given{len(args), slices.Sorted(maps.Keys(byName)), all}, true
	})
	return out, ok
}
