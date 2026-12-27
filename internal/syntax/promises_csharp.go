package syntax

import (
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var csharpPromises = &bracesPromises{
	wider: map[string][]string{
		"int": {"short", "ushort", "byte", "sbyte", "char"}, "long": {"int", "uint", "short", "ushort", "byte", "sbyte", "char"}, "double": {"float", "long", "int"}, "decimal": {"long", "int"},
		"IList": {"List"}, "ISet": {"HashSet", "SortedSet"}, "IReadOnlyList": {"List"}, "IDictionary": {"Dictionary"}, "IReadOnlyDictionary": {"Dictionary"},
		"ICollection": {"IList", "List", "ISet", "HashSet"}, "IReadOnlyCollection": {"IReadOnlyList", "List", "HashSet"},
		"IEnumerable": {"ICollection", "IReadOnlyCollection", "IList", "IReadOnlyList", "List", "ISet", "HashSet", "IQueryable", "Queue", "Stack"},
	},
	anything: regexp.MustCompile(`^(object|dynamic|T)$`),
	spaces:   regexp.MustCompile(`\bglobal::|\b(?:\w+\.)+`),
	later:    regexp.MustCompile(`^(?:Task|ValueTask)(?:<(.*)>)?$`),
	ends:     of("Environment.Exit", "Environment.FailFast"),
	named:    true,
}

var (
	// csharpPlain are attributes that nobody looks for a declaration by.
	csharpPlain = regexp.MustCompile(`^(Obsolete|Serializable|DebuggerDisplay|DebuggerStepThrough|DebuggerNonUserCode|DebuggerBrowsable|DebuggerTypeProxy|Flags|StructLayout|MethodImpl|SuppressMessage|UnconditionalSuppressMessage|ExcludeFromCodeCoverage|EditorBrowsable|Pure|` +
		`CompilerGenerated|GeneratedCode|MustUseReturnValue|CLSCompliant|AttributeUsage|SkipLocalsInit|NotNull\w*|MaybeNull\w*|DoesNotReturn\w*|SupportedOSPlatform|Description|Json(Converter|Serializable|PropertyName))$`)
	csharpBases     = regexp.MustCompile(`(?s)^(?:class|struct|interface|enum|record(?:\s+(?:class|struct))?)\s+\w+(?:<[^{:]*?>)?\s*(?:\(.*?\))?\s*:\s*([^{;]*)`)
	csharpWhere     = regexp.MustCompile(`\bwhere\s+\w+\s*:`)
	csharpPlainBase = regexp.MustCompile(`^(\w*Exception|IEquatable|IComparable|IDisposable|IAsyncDisposable|ICloneable|IFormattable|ISerializable|s?byte|u?short|u?int|u?long)$`)
	csharpExtends   = regexp.MustCompile(`\(\s*this\s`)
	// csharpMagic are names that .NET or Unity calls without a word in the code.
	csharpMagic = regexp.MustCompile(`^(Main|Program|Startup|Awake|Start|Update|FixedUpdate|LateUpdate|Reset|On[A-Z]\w*)$`)
)

func outsideCSharp(_, name, text string) bool {
	annotations, modifiers, rest := headOfDeclaration(text)
	if csharpMagic.MatchString(lastName(name)) || slices.Contains(modifiers, "partial") || slices.ContainsFunc(annotations, func(a string) bool { return !csharpPlain.MatchString(a) }) {
		return true
	}
	if strings.HasPrefix(rest, "class ") && csharpExtends.MatchString(rest) {
		return true // what it adds to other types is used without its name
	}
	m := csharpBases.FindStringSubmatch(rest)
	if m == nil {
		return false
	}
	bases := m[1]
	if at := csharpWhere.FindStringIndex(bases); at != nil {
		bases = bases[:at[0]]
	}
	return slices.ContainsFunc(codeindex.Split(bases, ","), func(b string) bool {
		b, _, _ = strings.Cut(b, "<")
		b, _, _ = strings.Cut(b, "(")
		return !csharpPlainBase.MatchString(lastName(strings.TrimSpace(b)))
	})
}
