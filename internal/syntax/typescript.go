package syntax

import (
	"path"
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
		protection: protectionTS,
		marks:      marksTS,
		hooks:      of("useEffect", "useLayoutEffect"),
		starts:     of("addEventListener", "setInterval", "subscribe", "observe", "connect", "WebSocket", "EventSource", "BroadcastChannel"),
		suites:     of("describe", "suite", "context"),
		tests:      of("it", "test", "specify"),
		branches:   of("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement", "switch_case", "catch_clause", "ternary_expression"),
	})
}
