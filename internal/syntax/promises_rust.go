package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// What callers of a function in Rust rely on: its parameters, what it returns, whether it
// has to be awaited, and whether it panics or ends the program.

func promisesRust(r *reader, _ string, fn, body *ts.Node) []codeindex.Fact {
	var out []codeindex.Fact
	told := map[string]bool{}
	add := func(kind, text string, at *ts.Node) {
		if kind == codeindex.FactParam || !told[kind+text] {
			told[kind+text] = true
			out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: firstRow(at) + 1})
		}
	}
	generic := map[string]bool{}
	for _, p := range named(r.field(fn, "type_parameters")) {
		if id := r.field(p, "name"); id != nil {
			generic[r.text(id)] = true
		}
	}
	for _, p := range named(r.field(fn, "parameters")) {
		id, t := r.field(p, "pattern"), r.field(p, "type")
		if r.kind(p) != "parameter" || t == nil {
			continue // self is what the method is called of
		}
		name := "_"
		if id != nil && r.kind(id) == "identifier" {
			name = strings.TrimLeft(r.text(id), "_")
		}
		typ := rustTyped(r.text(t))
		if generic[strings.TrimPrefix(typ, "&")] {
			typ = codeindex.Unknown
		} else if wider := rustWider[typ]; wider != "" {
			typ += " | " + wider
		}
		add(codeindex.FactParam, name+" "+typ, p)
	}
	result := "void"
	if t := r.field(fn, "return_type"); t != nil {
		result = rustTyped(r.text(t))
		if m := rustLater.FindStringSubmatch(result); m != nil {
			add(codeindex.FactAsync, "", t)
			result = m[1]
		}
		if m := rustResult.FindStringSubmatch(result); m != nil { // the type of the error is for the compiler
			result = "Result<" + codeindex.Split(m[1], ",")[0] + ">"
		}
	}
	if r.rustAsync(fn) {
		add(codeindex.FactAsync, "", fn)
	}
	add(codeindex.FactResult, result, fn)

	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch kind := r.kind(n); {
		case rustOwn[kind], strings.HasSuffix(kind, "_item"):
			return // it runs on its own
		case kind == "macro_invocation":
			switch rustLast(r.rustCalled(n)) {
			case "panic!", "todo!", "assert!", "assert_eq!", "assert_ne!":
				add(codeindex.FactStop, "panic", n)
			}
			return
		case kind == "call_expression":
			if name := r.rustCalled(n); strings.HasSuffix(name, "process::exit") || strings.HasSuffix(name, "process::abort") {
				add(codeindex.FactStop, "end the program", n)
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	for _, c := range named(body) {
		walk(c)
	}
	return out
}

var (
	rustPaths     = regexp.MustCompile(`(?:\b\w+)?::(?:\w+::)*`)
	rustLifetimes = regexp.MustCompile(`'\w+\s*(,\s*)?`)
	rustLater     = regexp.MustCompile(`^(?:impl |Pin<Box<dyn )?(?:Box|Local)?Future<(?:Output=)?(.*?)>(?:\+.*|>>)?$`)
	rustResult    = regexp.MustCompile(`^Result<(.*)>$`)
	// rustWider are types that take values of others, too.
	rustWider = map[string]string{
		"&str": "&String", "&Path": "&PathBuf", "impl Into<String>": "String | &str", "impl AsRef<str>": "String | &str | &String",
		"impl AsRef<Path>": "&Path | PathBuf | &PathBuf | &str | String | &String", "impl Into<PathBuf>": "PathBuf | &Path | &str | String", "impl ToString": "String | &str",
	}
)

// rustTyped writes a type the same way however the code does.
func rustTyped(text string) string {
	text = strings.Join(strings.Fields(rustLifetimes.ReplaceAllString(text, "")), " ")
	text = strings.NewReplacer("<>", "", ", ", ",", ",>", ">", " = ", "=", " + ", "+").Replace(text)
	return rustPaths.ReplaceAllString(text, "")
}

var (
	rustOneAttribute = regexp.MustCompile(`^#\s*\[\s*([\w:]+)((?:[^\[\]"]|"(?:[^"\\]|\\.)*"|\[[^\]]*\])*)\]\s*`)
	// rustPlain are attributes that nobody looks for a declaration by.
	rustPlain   = regexp.MustCompile(`^(derive|inline|must_use|doc|cold|track_caller|deprecated|non_exhaustive|repr|cfg|cfg_attr|serde|async_trait|error|instrument|expect|warn|deny|async_recursion|default|allow)$`)
	rustPub     = regexp.MustCompile(`^pub\b(\s*\([^)]*\))?\s*`)
	rustPlaces  = regexp.MustCompile(`(^|/)(examples|benches|build|bin|fuzz|migrations|tests)(/|\.rs$)`)
	rustForeign = regexp.MustCompile(`^(?:(?:const|async|unsafe)\s+)*extern\b`)
	rustMacro   = regexp.MustCompile(`^macro_rules!`)
)

// headOfRust splits what stands before a declaration: its attributes, and whether it is
// for others. pub is "pub" or "pub(crate)".
func headOfRust(text string) (attributes [][2]string, pub, rest string) {
	rest = strings.TrimSpace(lineComment.ReplaceAllString(blockComment.ReplaceAllString(text, ""), ""))
	for {
		m := rustOneAttribute.FindStringSubmatch(rest)
		if m == nil {
			break
		}
		attributes = append(attributes, [2]string{rustLast(m[1]), m[2]})
		rest = rest[len(m[0]):]
	}
	pub = strings.TrimSpace(rustPub.FindString(rest))
	return attributes, pub, rest[len(rustPub.FindString(rest)):]
}

func outsideRust(path, name, text string) bool {
	attributes, _, rest := headOfRust(text)
	return rustPlaces.MatchString(path) || lastName(name) == "main" || strings.HasPrefix(lastName(name), "_") || rustForeign.MatchString(rest) || rustMacro.MatchString(rest) ||
		slices.ContainsFunc(attributes, func(a [2]string) bool {
			return !rustPlain.MatchString(a[0]) || (a[0] == "allow" || a[0] == "expect") && regexp.MustCompile(`\b(dead_code|unused)\b`).MatchString(a[1])
		})
}

func partsRust(v *view) Parts {
	out := Parts{Of: map[string][][2]int{}}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		var lead []*ts.Node
		for _, c := range named(n) {
			at := [2]int{int(c.StartByte()), int(c.EndByte())}
			switch kind := v.kind(c); {
			case kind == "attribute_item":
				lead = append(lead, c)
				continue
			case isComment(kind):
				continue
			case v.rustTested(lead):
				out.Tests = append(out.Tests, at)
			case kind == "impl_item":
				if t := v.field(c, "type"); t != nil {
					name, _, _ := strings.Cut(rustTyped(v.text(t)), "<")
					out.Of[name] = append(out.Of[name], at)
				}
				walk(c)
			case kind == "mod_item", kind == "declaration_list":
				walk(c)
			}
			lead = nil
		}
	}
	walk(v.root)
	return out
}

// innerRust reports whether a method is certainly none of a trait: those have no pub.
func innerRust(text, _ string) bool {
	_, pub, _ := headOfRust(text)
	return pub != ""
}

func exportsRust(text string) bool {
	_, pub, _ := headOfRust(text)
	return pub == "pub"
}
