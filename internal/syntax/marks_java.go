package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var javaWords = &bracesWords{
	harmless: regexp.MustCompile(`^(close\w*|cancel|destroy\w*|disconnect|dispose|shutdown\w*|stop|kill|delete\w*|interrupt|release|unlock|flush|rollback|unregister\w*|unsubscribe|remove\w*Listener|join|sleep|exit|setAccessible|setSoTimeout)$`),
	reads: regexp.MustCompile(`^(parse\w*|valueOf|forName|loadClass|findClass|getDeclared\w+|getMethods?|getField|getConstructor|newInstance|invoke|decode|toURI|toURL|getInstance|getProperty|getenv|` +
		`getHostName|getLocalHost|getByName|toRealPath|lookup|available|fromString|isReachable|getResource)$`),
	plain: regexp.MustCompile(`^(get|set|put|add|append|toString|trim|strip|split|substring|replace\w*|equals\w*|compareTo|contains\w*|startsWith|endsWith|size|length|isEmpty|isBlank|toLowerCase|toUpperCase|getName|getClass|` +
		`intValue|longValue|doubleValue|of|asList|ofNullable|map|filter|orElse|format|name|hashCode|charAt|indexOf|getMessage)$`),
	absent: regexp.MustCompile(`^(NumberFormat|ClassCast|ArrayStore|UnsupportedOperation|CloneNotSupported|EOF|MalformedURL|URISyntax|UnsupportedEncoding|MissingResource|Parse|DateTime|DateTimeParse|PatternSyntax|InvalidPath|Cancellation|UnknownHost|ClassNotFound|` +
		`IllegalArgument|IllegalAccess|Instantiation|InvocationTarget|IllegalMonitorState|RejectedExecution|IllegalFormat|InputMismatch|Security|AccessControl|AsynchronousClose|ClosedChannel|DuplicateKey|DataIntegrityViolation|HeadlessException|InaccessibleObject)(Exception)?$` +
		`|(NotFound|NoSuch|OutOfBounds|AlreadyExists|DoesNotExist|FileExists|Timeout|TimedOut|NoResult|EmptyResult|Expired|NotEmpty|Closed|LinkageError|NoClassDef)\w*$`),
	empty: of("null", `""`, "0", "0L", "-1", "Optional.empty()", "List.of()", "Set.of()", "Map.of()", "Collections.emptyList()", "Collections.emptySet()", "Collections.emptyMap()",
		"new ArrayList()", "new HashMap()", "new HashSet()", "Stream.empty()", "Mono.empty()", "Flux.empty()", "new ArrayList", "new HashMap", "new HashSet"),
	opens: regexp.MustCompile(`^new (File(Input|Output)Stream|FileReader|FileWriter|RandomAccessFile|ZipFile|JarFile|Socket|ServerSocket|URLClassLoader)$` +
		`|(^|\.)Files\.(newInputStream|newOutputStream|newBufferedReader|newBufferedWriter|newByteChannel|newDirectoryStream|lines|list|walk|find)$` +
		`|(^|\.)DriverManager\.getConnection$|(?i:data_?source)\.getConnection$|\.(prepareStatement|prepareCall)$|(^|\.)Executors\.new(?:Fixed|Cached|Single|Scheduled|WorkStealing|VirtualThread)\w*$`),
	closes:   regexp.MustCompile(`^(close\w*|shutdown\w*|awaitTermination)$`),
	closing:  "try (…)",
	locks:    map[string]string{"lock": "unlock", "lockInterruptibly": "unlock"},
	services: regexp.MustCompile(`^new (java\.net\.)?(URI|URL)$|(^|\.)URI\.create$|(^|\.)Jsoup\.connect$|\.(baseUrl|rootUri|getForObject|getForEntity|postForObject|postForEntity|exchange)$|Request\.Builder(\(\))?\.url$`),
	leftOver: of(),
	noError:  regexp.MustCompile(`(?i)smoke|crash|contextLoads|compiles|(no|not|n't|without|never)_?(\w+_?)?(rais|throw|fail|error|exception|break|warn)|does_?nothing|no_?op|(works|parses|loads|runs|starts|succeeds)$|benchmark`),
	skips:    regexp.MustCompile(`^(Disabled|Ignore)$`),
	anyError: regexp.MustCompile(`^(\w+\.)?assertThrows\((Exception|Throwable|RuntimeException)\.class,`),
	alone: func(r *bracesMarks, call *ts.Node, name string) string {
		args, _ := r.arguments(call)
		if len(args) == 0 {
			return ""
		}
		switch last := lastName(name); {
		case last == "assertThat" && len(args) == 1 && strings.Contains(r.src, "assertj"),
			(name == "verify" || name == "Mockito.verify") && strings.Contains(r.src, "org.mockito") && len(args) <= 2 && !strings.Contains(r.src, "void verify("):
			return last + "(" + r.short(args[0]) + ") alone checks nothing: it only begins a check"
		case last == "assertThatThrownBy" && len(args) == 1:
			return anyMistake
		}
		return ""
	},
	call:     javaCalls,
	declared: javaDeclared,
}

var (
	javaExecutor = regexp.MustCompile(`(?i)(executor|pool|scheduler)\w*(\(\))?$`)
	javaStreams  = regexp.MustCompile(`(^|\.)Files\.(lines|list|walk|find)$`)
	javaReactive = regexp.MustCompile(`^(Mono|Flux)\b`)
	// javaProxied are annotations that Spring acts on where the call comes through its proxy.
	javaProxied = of("Transactional", "Async", "Cacheable", "CacheEvict", "CachePut", "Retryable")
	javaLimit   = regexp.MustCompile(`(?i)timeout\w*\(|RequestFactory\(`)
)

func javaCalls(r *bracesMarks, n *ts.Node, name string) {
	args, _ := r.arguments(n)
	on := r.receiver(n)
	last := lastName(name)
	switch {
	case r.explained(n):
	case last == "submit" && on != nil && len(args) > 0 && r.statement(n) && javaExecutor.MatchString(r.madeOf(on)) && r.kind(args[0]) == "lambda_expression" &&
		!r.contains(args[0], "try_statement", "try_with_resources_statement"):
		r.add(codeindex.ErrorsKind.ID, "What goes wrong in this task is lost: submit keeps the error in a Future that nobody looks at, execute tells it", n)
	case name == "wait" || name == "this.wait":
		for p := n.Parent(); p != nil && !bracesFunctions[r.kind(p)]; p = p.Parent() {
			if kind := r.kind(p); kind == "while_statement" || kind == "do_statement" || kind == "for_statement" {
				return
			}
		}
		r.add(codeindex.ConcurrencyKind.ID, "wait() can return although nothing has happened: it belongs into a loop that asks again", n)
	case (last == "block" && on != nil && len(args) == 0 || name == "Thread.sleep") && r.reactive(n):
		r.add(codeindex.ConcurrencyKind.ID, last+"() stops a thread that serves many requests at once: this function is reactive", n)
	case (name == "HttpClient.newHttpClient" || name == "new RestTemplate" && len(args) == 0 || name == "new Socket" && len(args) > 1) && !javaLimit.MatchString(r.src):
		r.add(codeindex.ResourcesKind.ID, "This has no time limit: "+name+"() may wait forever", n)
	case javaStreams.MatchString(name) && r.kind(n.Parent()) == "method_invocation" && same(r.field(n.Parent(), "object"), n) && !strings.HasPrefix(r.kind(chainEnd(r.view, n).Parent()), "resource"):
		if !strings.Contains(r.text(chainEnd(r.view, n)), ".onClose(") {
			r.add(codeindex.ResourcesKind.ID, name+" keeps its file open until it is closed: try (…) closes it in any case", n)
		}
	case (last == "getOrDefault" || last == "getProperty") && len(args) == 2:
		r.named(args[0], args[1])
	}
}

// chainEnd is the last call of those made on the result of a call.
func chainEnd(v *view, n *ts.Node) *ts.Node {
	for p := n.Parent(); p != nil && v.kind(p) == "method_invocation" && same(v.field(p, "object"), n); p = p.Parent() {
		n = p
	}
	return n
}

// reactive reports whether the function around a node returns a Mono or Flux.
func (r *bracesMarks) reactive(n *ts.Node) bool {
	// Something may run a lambda elsewhere, as fromCallable(…).subscribeOn(…).
	fn := r.around(n)
	return fn != nil && r.kind(fn) == "method_declaration" && r.field(fn, "type") != nil && javaReactive.MatchString(r.text(r.field(fn, "type")))
}

func javaDeclared(r *bracesMarks, n *ts.Node) {
	switch r.kind(n) {
	case "method_declaration":
		if r.test || !r.modified(n, "private") || !strings.Contains(r.src, "org.springframework.") {
			return
		}
		for _, a := range r.annotations(n) {
			if javaProxied[a.name] {
				r.add(codeindex.ErrorsKind.ID, "@"+a.name+" does nothing on a private method: Spring never sees its calls", a.node)
			}
		}
	case "field_declaration":
		if t := r.field(n, "type"); t != nil && r.modified(n, "static") && !r.test && !r.explained(n) && !strings.Contains(r.src, "synchronized") {
			if text := r.text(t); text == "SimpleDateFormat" || text == "DateFormat" {
				r.add(codeindex.ConcurrencyKind.ID, "All threads share this "+text+", which only one may use at a time: DateTimeFormatter has no such limit", n)
			}
		}
	}
}
