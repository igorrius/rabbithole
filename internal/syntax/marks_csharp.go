package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var csharpWords = &bracesWords{
	harmless: regexp.MustCompile(`^(Close\w*|Cancel(Async)?|Dispose(Async)?|Disconnect\w*|Shutdown\w*|Stop(Async)?|Kill|Delete\w*|Release\w*|Flush(Async)?|Rollback(Async)?|Unregister\w*|Unsubscribe\w*|Join|Exit|Abort)$`),
	reads: regexp.MustCompile(`^(Parse\w*|ChangeType|To(Int16|Int32|Int64|Double|Decimal|DateTime|Boolean)|FromBase64String|GetProcessById|GetHost(Name|Entry|Addresses)\w*|GetType|GetTypes|GetMethod|GetProperty|GetCustomAttributes?|CreateInstance|LoadFrom|` +
		`GetEnvironmentVariable|GetVersionInfo|OpenSubKey|GetFullPath|GetEncoding|GetCultureInfo|FindSystemTimeZoneById|GetRuntimeMethod|MakeGenericType)$`),
	plain: regexp.MustCompile(`^(Get|Set|Add|Append\w*|ToString|Trim\w*|Split|Substring|Replace|Equals|Contains\w*|StartsWith|EndsWith|IsNullOr\w+|ToLower\w*|ToUpper\w*|ToArray|ToList|Select|Where|First\w*|Any|Count|Format|Concat|Join|GetHashCode|IndexOf|GetValue|Combine|ConfigureAwait|nameof|typeof)$`),
	absent: regexp.MustCompile(`^(Format|Overflow|InvalidCast|OperationCanceled|TaskCanceled|ObjectDisposed|PlatformNotSupported|NotSupported|UriFormat|CultureNotFound|TimeZoneNotFound|BadImageFormat|ReflectionTypeLoad|TargetInvocation|ThreadAbort|EndOfStream|Validation|DbUpdateConcurrency|SecurityTokenExpired)(Exception)?$` +
		`|(NotFound|NoSuch|OutOfRange|AlreadyExists|DoesNotExist|Timeout|TimedOut|Expired|Cancell?ed|Closed)\w*$`),
	empty: of("null", "default", `""`, "string.Empty", "String.Empty", "0", "0L", "-1", "[]", "new()", "new List()", "new Dictionary()", "new HashSet()", "Array.Empty()", "Enumerable.Empty()", "null!", "default!"),
	opens: regexp.MustCompile(`^new (FileStream|TcpClient|TcpListener|\w*Sql\w*Connection|OleDbConnection|OdbcConnection)$` +
		`|(^|\.)File\.(Open|OpenRead|OpenWrite|OpenText|Create|CreateText|AppendText)$|(^|\.)ZipFile\.Open(Read)?$`),
	closes:  regexp.MustCompile(`^(Close|Dispose)(Async)?$|^ConfigureAwait$`),
	closing: "using",
	locks:   map[string]string{"Wait": "Release", "WaitAsync": "Release", "WaitOne": "ReleaseMutex", "EnterReadLock": "ExitReadLock", "EnterWriteLock": "ExitWriteLock", "EnterUpgradeableReadLock": "ExitUpgradeableReadLock"},
	services: regexp.MustCompile(`^new (System\.)?Uri$|\.(Get|GetString|GetStream|GetByteArray|Post|Put|Patch|Delete|GetFromJson|PostAsJson|PutAsJson)Async$` +
		`|(^|\.)GrpcChannel\.ForAddress$`),
	leftOver: of("Debugger.Break", "Debugger.Launch", "System.Diagnostics.Debugger.Break", "System.Diagnostics.Debugger.Launch"),
	noError:  regexp.MustCompile(`(?i)smoke|crash|compiles|(no|not|n't|without|never)_?(\w+_?)?(rais|throw|fail|error|exception|break|warn)|does_?nothing|no_?op|(works|parses|loads|runs|starts|succeeds)$|benchmark`),
	skips:    regexp.MustCompile(`^(Ignore|Explicit)$`),
	// Assert.Throws takes an error of this very type only, so there Exception is no mistake.
	anyError: regexp.MustCompile(`^Assert\.(ThrowsAny|ThrowsAnyAsync|Catch|CatchAsync)<(System\.)?Exception>\(|\.Should\(\)\.Throw(Async)?<(System\.)?Exception>\(\)$`),
	alone: func(r *bracesMarks, call *ts.Node, name string) string {
		if !r.statement(call) {
			return ""
		}
		switch last := lastName(name); {
		case last == "Should", last == "Received", last == "DidNotReceive":
			return r.short(call) + " alone checks nothing: it only begins a check"
		case strings.HasPrefix(name, "Assert.Throws") && strings.HasSuffix(last, "Async") && strings.Contains(r.src, "Xunit") || strings.HasSuffix(name, ".ThrowAsync") && strings.Contains(name, ".Should()"):
			return "Nothing waits for this check, so the test passes whatever it finds: await is missing"
		}
		return ""
	},
	call:     csharpCalls,
	declared: csharpDeclared,
}

var (
	// csharpHandler are names and parameters of functions that an event calls: those
	// cannot return a task.
	csharpHandler = regexp.MustCompile(`^On[A-Z]|_[A-Z]\w*$|(Handler|Callback|Changed|Clicked?|Tick|Elapsed)$`)
	csharpEvent   = regexp.MustCompile(`EventArgs\b|\b(object\??\s+(sender|state)|sender)\b`)
	csharpAsync   = regexp.MustCompile(`Async(\(\))?$`)
)

// async reports whether the function around a node is one that waits with await.
func (r *bracesMarks) async(n *ts.Node) bool {
	fn := r.around(n)
	return fn != nil && r.modified(fn, "async")
}

func (r *bracesMarks) waits(n *ts.Node, how string) {
	r.add(codeindex.ConcurrencyKind.ID, how+" keeps a thread waiting that await would give back, and may lock up for good", n)
}

func csharpCalls(r *bracesMarks, n *ts.Node, name string) {
	if r.explained(n) {
		return
	}
	args, _ := r.arguments(n)
	last := lastName(name)
	on := r.receiver(n)
	lambda := func() bool {
		if len(args) == 0 {
			return false
		}
		for _, a := range args {
			if r.kind(a) == "lambda_expression" && r.modified(a, "async") {
				return true
			}
		}
		return false
	}
	switch {
	case (last == "ForEach" && on != nil || name == "Parallel.For" || name == "Parallel.Invoke") && lambda():
		r.add(codeindex.ConcurrencyKind.ID, last+" does not wait for this async function: what follows runs before it ends, and an error in it ends the program", n)
	case strings.HasSuffix(name, "Factory.StartNew") && lambda() && lastName(r.madeOf(n.Parent())) != "Unwrap":
		r.add(codeindex.ConcurrencyKind.ID, "StartNew gives a task of a task here: who waits for it does not wait for the work. Task.Run does that", n)
	case name == "Thread.Sleep" && r.async(n):
		r.waits(n, "Thread.Sleep()")
	case last == "Wait" && on != nil && csharpAsync.MatchString(r.madeOf(on)) && r.async(n):
		r.waits(n, ".Wait()")
	case last == "GetResult" && on != nil && strings.HasSuffix(r.madeOf(on), ".GetAwaiter()") && r.async(n):
		r.waits(n, ".GetResult()")
	case name == "new HttpClient" && len(args) == 0 && r.inUsing(n):
		r.add(codeindex.ResourcesKind.ID, "A new HttpClient each time: a closed one keeps its connections for minutes, and under load there are none left. One for all, or IHttpClientFactory, does not have that", n)
	case last == "GetValue" && len(args) == 2:
		r.named(args[0], args[1])
	}
}

// inUsing reports whether a value goes into a variable that is closed at the end.
func (r *bracesMarks) inUsing(n *ts.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if r.kind(p) == "variable_declarator" {
			return r.using(p)
		}
		if kind := r.kind(p); kind != "equals_value_clause" {
			return kind == "using_statement"
		}
	}
	return false
}

func csharpDeclared(r *bracesMarks, n *ts.Node) {
	if r.test {
		return
	}
	switch r.kind(n) {
	case "catch_clause":
		_, name := r.caughtIn(n)
		var walk func(n *ts.Node)
		walk = func(n *ts.Node) {
			kind := r.kind(n)
			if bracesFunctions[kind] || kind == "catch_clause" {
				return
			}
			if list := named(n); kind == "throw_statement" && len(list) == 1 && r.kind(list[0]) == "identifier" && r.text(list[0]) == name && !r.explained(n) {
				r.add(codeindex.ErrorsKind.ID, "throw "+name+" forgets where the error comes from: throw alone keeps that", n)
			}
			for _, c := range named(n) {
				walk(c)
			}
		}
		if body := r.field(n, "body"); name != "" && body != nil {
			walk(body)
		}
	case "method_declaration", "local_function_statement":
		name := r.text(r.field(n, "name"))
		if t := cmpNode(r.field(n, "returns"), r.field(n, "type")); t != nil && r.text(t) == "void" && r.modified(n, "async") && !r.modified(n, "override") &&
			!csharpHandler.MatchString(name) && !csharpEvent.MatchString(r.text(r.field(n, "parameters"))) && !r.explained(n) {
			r.add(codeindex.ErrorsKind.ID, "Nobody can wait for "+name+", and an error in it ends the program: async Task has neither problem", r.field(n, "name"))
		}
	case "member_access_expression":
		if on := r.field(n, "expression"); on != nil && r.text(r.field(n, "name")) == "Result" && r.kind(on) == "invocation_expression" && csharpAsync.MatchString(r.madeOf(on)) && r.async(n) && !r.explained(n) {
			r.waits(n, ".Result")
		}
	case "binary_expression": // config["Password"] ?? "…"
		if left := r.field(n, "left"); left != nil && r.operator(n) == "??" {
			if r.kind(left) == "invocation_expression" {
				args, _ := r.arguments(left)
				if len(args) != 1 {
					return
				}
				left = args[0]
			}
			r.named(left, r.field(n, "right"))
		}
	case "field_declaration":
		if d := r.declarator(n); d != nil && r.modified(n, "static") && !strings.Contains(r.src, "lock (") && !strings.Contains(r.text(n), "ThreadLocal") && !r.explained(n) &&
			regexp.MustCompile(`\bRandom\s+\w+\s*=\s*new\b`).MatchString(r.text(n)) {
			r.add(codeindex.ConcurrencyKind.ID, "All threads share this Random, which only one may use at a time: Random.Shared has no such limit", n)
		}
	}
}
