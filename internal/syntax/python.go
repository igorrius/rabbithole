package syntax

import (
	"maps"
	"slices"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/python"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func init() {
	register(&Grammar{
		given: func(v *view, call *ts.Node) Given {
			args, byName, all := v.pyArgs(call)
			return Given{len(args), slices.Sorted(maps.Keys(byName)), all}
		},
		id:   "py",
		load: func(string) *ts.Language { return python.Language() },
		decls: map[string]rule{
			"function_definition":  {kind: analyzer.KindFunc},
			"class_definition":     {kind: analyzer.KindType, holds: true},
			"assignment":           {kind: analyzer.KindVar, name: "left", value: "right"},
			"type_alias_statement": {kind: analyzer.KindType, name: "left"},
		},
		// Code may be declared under a condition, such as a version of Python.
		through:    of("expression_statement", "if_statement", "else_clause", "elif_clause", "try_statement", "except_clause", "block"),
		wrappers:   of("decorated_definition"),
		members:    map[string][2]string{"attribute": {"object", "attribute"}},
		calls:      map[string]string{"call": "function"},
		testNames:  []string{"test"},
		effect:     pyEffect,
		protection: protectionPY,
		promises:   promisesPY,
		outside:    outsidePY,
		inner:      innerPY,
		marks:      marksPY,
		lower:      lowerPY,
		found:      (*lowerer).scanPY,
		takes:      (*lowerer).functionPY,
		branches:   of("if_statement", "elif_clause", "for_statement", "while_statement", "except_clause", "case_clause", "conditional_expression"),
	})
}
