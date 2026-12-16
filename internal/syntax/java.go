package syntax

import (
	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/java"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func init() {
	register(&Grammar{
		id:   "java",
		load: func(string) *ts.Language { return java.Language() },
		decls: map[string]rule{
			"method_declaration":              {kind: analyzer.KindFunc, typed: "type"},
			"constructor_declaration":         {kind: analyzer.KindFunc},
			"compact_constructor_declaration": {kind: analyzer.KindFunc},
			"class_declaration":               {kind: analyzer.KindType, holds: true},
			"interface_declaration":           {kind: analyzer.KindType, holds: true},
			"enum_declaration":                {kind: analyzer.KindType, holds: true},
			"record_declaration":              {kind: analyzer.KindType, holds: true},
			"annotation_type_declaration":     {kind: analyzer.KindType},
		},
		through:  of("enum_body_declarations"),
		members:  map[string][2]string{"field_access": {"object", "field"}},
		calls:    map[string]string{"method_invocation": "name", "object_creation_expression": "type"},
		branches: of("if_statement", "for_statement", "enhanced_for_statement", "while_statement", "do_statement", "switch_label", "catch_clause", "ternary_expression"),
	})
}
