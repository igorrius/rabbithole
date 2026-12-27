package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/rust"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// rustTest matches #[test], #[tokio::test(…)], #[rstest] and #[test_case(…)].
var rustTest = regexp.MustCompile(`^#\[\s*(\w+\s*::\s*)*(test|rstest|test_case)\s*[(\]]`)

func init() {
	register(&Grammar{
		id:   "rs",
		load: func(string) *ts.Language { return rust.Language() },
		decls: map[string]rule{
			"function_item":    {kind: analyzer.KindFunc},
			"struct_item":      {kind: analyzer.KindType},
			"enum_item":        {kind: analyzer.KindType},
			"union_item":       {kind: analyzer.KindType},
			"type_item":        {kind: analyzer.KindType},
			"trait_item":       {kind: analyzer.KindType, holds: true},
			"const_item":       {kind: analyzer.KindConst},
			"static_item":      {kind: analyzer.KindVar},
			"macro_definition": {kind: analyzer.KindFunc},
			"impl_item":        {name: "type", holds: true},
			"mod_item":         {name: "-"},
		},
		typed:      true,
		marks:      marksRust,
		protection: protectionRust,
		promises:   promisesRust,
		outside:    outsideRust,
		inner:      innerRust,
		parts:      partsRust,
		exports:    exportsRust,
		leading:    of("attribute_item"),
		members:    map[string][2]string{"field_expression": {"value", "field"}, "scoped_identifier": {"path", "name"}, "scoped_type_identifier": {"path", "name"}},
		calls:      map[string]string{"call_expression": "function", "macro_invocation": "macro"},
		branches:   of("if_expression", "match_arm", "for_expression", "while_expression", "loop_expression"),
		test: func(v *view, lead []*ts.Node) bool {
			for _, n := range lead {
				if v.kind(n) == "attribute_item" {
					if s := v.text(n); strings.Contains(s, "test]") || strings.Contains(s, "cfg(test") {
						return true
					}
				}
			}
			return false
		},
		entry: func(v *view, _ *ts.Node, lead []*ts.Node, name string) string {
			for _, n := range lead {
				if v.kind(n) == "attribute_item" && rustTest.MatchString(v.text(n)) {
					return EntryTest
				}
			}
			if name == "main" {
				return EntryMain
			}
			return ""
		},
	})
}
