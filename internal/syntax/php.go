package syntax

import (
	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/php"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func init() {
	register(&Grammar{
		id:   "php",
		load: func(string) *ts.Language { return php.Language() },
		decls: map[string]rule{
			"function_definition":   {kind: analyzer.KindFunc},
			"method_declaration":    {kind: analyzer.KindFunc},
			"class_declaration":     {kind: analyzer.KindType, holds: true},
			"interface_declaration": {kind: analyzer.KindType, holds: true},
			"trait_declaration":     {kind: analyzer.KindType, holds: true},
			"enum_declaration":      {kind: analyzer.KindType, holds: true},
			"const_declaration":     {kind: analyzer.KindConst, each: "const_element"},
		},
		through:    of("namespace_definition", "compound_statement", "if_statement", "colon_block", "else_clause"),
		members:    map[string][2]string{"member_access_expression": {"object", "name"}, "class_constant_access_expression": {"", ""}},
		calls:      map[string]string{"function_call_expression": "function", "member_call_expression": "name", "nullsafe_member_call_expression": "name", "scoped_call_expression": "name", "object_creation_expression": ""},
		testNames:  []string{"test"},
		protection: protectionPHP,
		promises:   promisesPHP,
		marks:      marksPHP,
		lower:      lowerPHP,
		found:      (*lowerer).scanPHP,
		takes:      (*lowerer).functionPHP,
		outside:    outsidePHP,
		inner:      innerPHP,
		branches:   of("if_statement", "else_if_clause", "for_statement", "foreach_statement", "while_statement", "do_statement", "case_statement", "match_conditional_expression", "catch_clause", "conditional_expression"),
	})
}
