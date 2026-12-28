package syntax

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/c_sharp"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// csharpTest matches the attributes of xUnit, NUnit and MSTest.
var csharpTest = regexp.MustCompile(`^([\w.]+\.)?(Fact|Theory|Test|TestCase|TestCaseSource|TestMethod|DataTestMethod)(Attribute)?\b`)

func init() {
	register(&Grammar{
		id:   "cs",
		load: func(string) *ts.Language { return c_sharp.Language() },
		decls: map[string]rule{
			"method_declaration":       {kind: analyzer.KindFunc, typed: "returns"},
			"constructor_declaration":  {kind: analyzer.KindFunc},
			"destructor_declaration":   {kind: analyzer.KindFunc},
			"property_declaration":     {kind: analyzer.KindFunc, typed: "type"},
			"local_function_statement": {kind: analyzer.KindFunc, typed: "type"},
			"class_declaration":        {kind: analyzer.KindType, holds: true},
			"interface_declaration":    {kind: analyzer.KindType, holds: true},
			"struct_declaration":       {kind: analyzer.KindType, holds: true},
			"record_declaration":       {kind: analyzer.KindType, holds: true},
			"enum_declaration":         {kind: analyzer.KindType},
			"delegate_declaration":     {kind: analyzer.KindType},
		},
		through:  of("namespace_declaration", "file_scoped_namespace_declaration", "declaration_list", "global_statement"),
		members:  map[string][2]string{"member_access_expression": {"expression", "name"}, "qualified_name": {"qualifier", "name"}, "member_binding_expression": {"", "name"}},
		calls:    map[string]string{"invocation_expression": "function", "object_creation_expression": "type"},
		branches: of("if_statement", "for_statement", "foreach_statement", "while_statement", "do_statement", "switch_section", "switch_expression_arm", "catch_clause", "conditional_expression"),
		entry: func(v *view, n *ts.Node, _ []*ts.Node, name string) string {
			for _, list := range named(n) {
				if v.kind(list) == "attribute_list" && slices.ContainsFunc(named(list), func(a *ts.Node) bool { return csharpTest.MatchString(v.text(a)) }) {
					return EntryTest
				}
			}
			static := slices.ContainsFunc(named(n), func(m *ts.Node) bool { return v.kind(m) == "modifier" && v.text(m) == "static" })
			if static && strings.HasSuffix(name, ".Main") {
				return EntryMain
			}
			return ""
		},
		marks:      marksBraces(csharpWords),
		lower:      lowerCS,
		found:      (*lowerer).scanCS,
		takes:      (*lowerer).functionCS,
		promises:   promisesBraces(csharpPromises),
		protection: protectionBraces(csharpGuards),
		typed:      true,
		outside:    outsideCSharp,
		inner:      innerBraces,
		given: func(v *view, call *ts.Node) Given {
			args, names := v.arguments(call)
			return Given{len(args) - len(names), slices.Sorted(maps.Keys(names)), true}
		},
	})
}
