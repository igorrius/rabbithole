package syntax

import (
	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/c_sharp"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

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
		members:  map[string][2]string{"member_access_expression": {"expression", "name"}, "qualified_name": {"qualifier", "name"}},
		calls:    map[string]string{"invocation_expression": "function", "object_creation_expression": "type"},
		branches: of("if_statement", "for_statement", "foreach_statement", "while_statement", "do_statement", "switch_section", "switch_expression_arm", "catch_clause", "conditional_expression"),
	})
}
