package syntax

import (
	"path"
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func init() {
	register(&Grammar{
		id: "ts",
		load: func(p string) *ts.Language {
			// "<T>x" is a conversion in TypeScript and an element everywhere else.
			if ext := path.Ext(p); strings.HasSuffix(ext, "ts") {
				return typescript.Language()
			}
			return tsx.Language()
		},
		decls: map[string]rule{
			"function_declaration":           {kind: analyzer.KindFunc},
			"generator_function_declaration": {kind: analyzer.KindFunc},
			"method_definition":              {kind: analyzer.KindFunc},
			"class_declaration":              {kind: analyzer.KindType, holds: true},
			"abstract_class_declaration":     {kind: analyzer.KindType, holds: true},
			"interface_declaration":          {kind: analyzer.KindType},
			"type_alias_declaration":         {kind: analyzer.KindType},
			"enum_declaration":               {kind: analyzer.KindType},
			"lexical_declaration":            {kind: analyzer.KindVar, each: "variable_declarator", value: "value"},
			"variable_declaration":           {kind: analyzer.KindVar, each: "variable_declarator", value: "value"},
			"public_field_definition":        {kind: analyzer.KindVar, value: "value", only: true},
			"field_definition":               {kind: analyzer.KindVar, name: "property", value: "value", only: true},
			"pair":                           {kind: analyzer.KindVar, name: "key", value: "value", only: true},
			"internal_module":                {name: "-"},
			"module":                         {name: "-"},
		},
		through:  of("expression_statement", "statement_block", "ambient_declaration"),
		wrappers: of("export_statement"),
		leading:  of("decorator"),
		members:  map[string][2]string{"member_expression": {"object", "property"}, "nested_type_identifier": {"module", "name"}},
		calls: map[string]string{"call_expression": "function", "new_expression": "constructor",
			"jsx_opening_element": "name", "jsx_self_closing_element": "name"},
		effect:     tsEffect,
		promises:   promisesTS,
		protection: protectionTS,
		marks:      marksTS,
		lower:      lowerTS,
		found:      (*lowerer).scanTS,
		takes:      (*lowerer).functionTS,
		outside:    outsideTS,
		hooks:      of("useEffect", "useLayoutEffect"),
		starts:     of("addEventListener", "setInterval", "subscribe", "observe", "connect", "WebSocket", "EventSource", "BroadcastChannel"),
		suites:     of("describe", "suite", "context"),
		tests:      of("it", "test", "specify"),
		branches:   of("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement", "switch_case", "catch_clause", "ternary_expression"),
	})
}

// byConvention are files a tool reads, and names a framework looks for in any file.
var (
	byConvention = regexp.MustCompile(`\.(config|setup|stories|d)\.\w+$|(^|/)(middleware|instrumentation|sw|service-worker|worker)\.\w+$`)
	wellKnown    = regexp.MustCompile(`^(loader|action|clientLoader|clientAction|meta|links|headers|handle|shouldRevalidate|middleware|config|metadata|viewport|generate[A-Z]\w*|get(Static|ServerSide)\w+|revalidate|dynamic|dynamicParams|runtime|prerender|partial|GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|ALL|handler|onRequest\w*|up|down)$`)
)

// statement is a constant that only makes the compiler check a type, as in
// "const same: Same<A, B> = true".
var statement = regexp.MustCompile(`(?s)^[^=]*\b(?:const|let)?\s*[\w$]+\s*:.*=\s*true\s*;?\s*$`)

func outsideTS(path, name, text string) bool {
	return statement.MatchString(text) || strings.Contains(text, "export default") || strings.Contains(text, "declare ") || byConvention.MatchString(path) || strings.Contains(text, "export") && wellKnown.MatchString(name)
}

// Judges reports whether something can be said of declarations nothing uses, and
// Outside whether something that is not in the code may use one.
func (g *Grammar) Judges() bool                         { return g.outside != nil }
func (g *Grammar) Outside(path, name, text string) bool { return g.outside(path, name, text) }

// Exports reports whether a declaration is there for other packages, as far as the language
// says so.
func (g *Grammar) Exports(text string) bool { return g.exports != nil && g.exports(text) }

// Parts are places in a file, as the offsets of their start and end.
type Parts struct {
	Tests [][2]int            // for the tests of the file only, next to its code
	Of    map[string][][2]int // code of a type, outside of its declaration
}

// Parts finds them, where a language has any.
func (g *Grammar) Parts(path string, src []byte) (out Parts) {
	if g.parts == nil {
		return out
	}
	_ = g.parse(path, src, func(v *view) { out = g.parts(v) }) // a file that cannot be read has none
	return out
}

// Inner reports whether a method can be used within its class only, as far as the
// language has such methods.
func (g *Grammar) Inner(text, class string) bool { return g.inner != nil && g.inner(text, class) }
