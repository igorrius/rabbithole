package syntax

import (
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var javaPromises = &bracesPromises{
	wider: map[string][]string{
		"int": {"short", "byte", "char"}, "long": {"int", "short", "byte", "char"}, "double": {"float", "long", "int"}, "float": {"long", "int"},
		"Integer": {"int"}, "Long": {"long"}, "Double": {"double"}, "Boolean": {"boolean"},
		"List":       {"ArrayList", "LinkedList"},
		"Set":        {"HashSet", "LinkedHashSet", "TreeSet", "EnumSet", "SortedSet"},
		"Collection": {"List", "Set", "ArrayList", "LinkedList", "HashSet", "LinkedHashSet", "TreeSet", "Queue", "Deque"},
		"Iterable":   {"Collection", "List", "Set", "ArrayList", "LinkedList", "HashSet", "LinkedHashSet", "TreeSet", "Queue", "Deque"},
		"Map":        {"HashMap", "LinkedHashMap", "TreeMap", "ConcurrentHashMap", "EnumMap", "SortedMap", "NavigableMap"}, "CharSequence": {"String", "StringBuilder"},
	},
	anything: regexp.MustCompile(`^Object$`),
	spaces:   regexp.MustCompile(`\b(?:[a-z_]\w*\.)+|@\w+ `),
	later:    regexp.MustCompile(`^(?:Mono|Flux)(?:<(.*)>)?$`),
	ends:     of("System.exit", "Runtime.getRuntime().halt"),
}

var (
	// javaPlain are annotations that nobody looks for a declaration by.
	javaPlain = regexp.MustCompile(`^(Override|Deprecated|SuppressWarnings|SafeVarargs|FunctionalInterface|Nullable|NonNull|NotNull|Nonnull|CheckForNull|Contract|Data|Value|Builder|SuperBuilder|Getter|Setter|\w*ArgsConstructor|` +
		`ToString|EqualsAndHashCode|Slf4j|Log|Log4j2?|CommonsLog|Accessors|UtilityClass|With|SneakyThrows|Synchronized|Immutable|ThreadSafe|NotThreadSafe|VisibleForTesting|Json\w+|JacksonXml\w+|Retention|Target|Documented|Inherited|Generated)$`)
	javaBases     = regexp.MustCompile(`(?s)^(?:class|interface|enum|record|@interface)\s+\w+[^{]*?\b(?:extends|implements)\s+([^{]*)`)
	javaBounds    = regexp.MustCompile(`^((?:class|interface|enum|record)\s+\w+)\s*<`)
	javaPlainBase = regexp.MustCompile(`^(\w*Exception|\w*Error|Throwable|Serializable|Comparable|Cloneable|AutoCloseable|Closeable)$`)
	javaMagic     = of("main", "readObject", "writeObject", "readResolve", "writeReplace", "readObjectNoData", "finalize")
)

func outsideJava(_, name, text string) bool {
	annotations, _, rest := headOfDeclaration(text)
	if javaMagic[lastName(name)] || slices.ContainsFunc(annotations, func(a string) bool { return !javaPlain.MatchString(a) }) {
		return true
	}
	if m := javaBounds.FindStringSubmatchIndex(rest); m != nil { // class A<T extends B>
		depth := 0
		for i := m[3]; i < len(rest); i++ {
			switch rest[i] {
			case '<':
				depth++
			case '>':
				depth--
			}
			if depth == 0 && rest[i] == '>' {
				rest = rest[:m[3]] + rest[i+1:]
				break
			}
		}
	}
	m := javaBases.FindStringSubmatch(rest)
	if m == nil {
		return false
	}
	for _, b := range codeindex.Split(strings.ReplaceAll(m[1], " implements ", ","), ",") {
		b, _, _ = strings.Cut(b, "<")
		if b = strings.TrimSpace(b); strings.HasPrefix(b, "permits") {
			continue
		}
		if !javaPlainBase.MatchString(lastName(b)) {
			return true
		}
	}
	return false
}
