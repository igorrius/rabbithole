package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/java"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// javaTest matches the annotations of JUnit and TestNG.
var javaTest = regexp.MustCompile(`^@([\w.]+\.)?(Test|ParameterizedTest|RepeatedTest|TestFactory|TestTemplate)\b`)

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
		entry: func(v *view, n *ts.Node, _ []*ts.Node, name string) string {
			var modifiers *ts.Node
			for _, c := range named(n) {
				if v.kind(c) == "modifiers" {
					modifiers = c
				}
			}
			for _, a := range named(modifiers) {
				if javaTest.MatchString(v.text(a)) {
					return EntryTest
				}
			}
			if modifiers != nil && strings.HasSuffix(name, ".main") && strings.Contains(v.text(modifiers), "static") && strings.Contains(v.text(v.field(n, "parameters")), "String") {
				return EntryMain
			}
			return ""
		},
		marks:      marksBraces(javaWords),
		lower:      lowerJava,
		found:      (*lowerer).scanJava,
		takes:      (*lowerer).functionJava,
		promises:   promisesBraces(javaPromises),
		protection: protectionBraces(javaGuards),
		typed:      true,
		outside:    outsideJava,
		inner:      innerBraces,
	})
}
