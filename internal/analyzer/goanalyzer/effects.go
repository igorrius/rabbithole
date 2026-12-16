package goanalyzer

import (
	"cmp"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// What code does outside of the program is found where it leaves the repository: at
// calls of libraries, and in SQL, which is recognized wherever it is passed. A
// library nobody knows here, such as a wrapper of the team, is named itself if its
// function takes a context: such functions wait for something.

// factEffect is an effect of a function: "kind text".
const factEffect = "effect"

func (a *Analyzer) noteEffects(loads [][]*packages.Package) {
	type key struct {
		d    *decl
		text string
	}
	seen := map[key]bool{}
	for _, pkgs := range loads {
		for _, p := range pkgs {
			if p.TypesInfo == nil {
				continue
			}
			e := effectFinder{info: p.TypesInfo, texts: variableTexts(p), own: func(fn *types.Func) bool { return a.declOf(p.Fset, fn) != nil }}
			for _, f := range p.Syntax {
				path, _ := a.position(p.Fset, f.Package)
				if path == "" || strings.HasSuffix(path, "_test.go") {
					continue
				}
				e.find(f, func(n ast.Node, kind, text string) {
					pos := p.Fset.PositionFor(n.Pos(), false)
					d := a.ix.enclosing(path, pos.Offset)
					if d == nil || seen[key{d, kind + text}] {
						return
					}
					seen[key{d, kind + text}] = true
					d.facts = append(d.facts, fact{factEffect, kind + " " + text, pos.Line})
				})
			}
		}
	}
}

// Effects walks down the calls from a function.
func (a *Analyzer) Effects(id analyzer.SymbolID) []analyzer.Effect {
	a.entryOnce.Do(func() {
		a.isEntry = map[analyzer.SymbolID]bool{}
		for _, e := range a.entries {
			a.isEntry[e.Symbol] = true
		}
	})
	var out []analyzer.Effect
	known := map[string]bool{}
	been := map[analyzer.SymbolID]bool{id: true}
	for queue := []analyzer.SymbolID{id}; len(queue) > 0; queue = queue[1:] {
		d := a.ix.syms[queue[0]]
		if d == nil || d.sym.Test {
			continue
		}
		for _, f := range d.factsOf(factEffect) {
			if !known[f.text] {
				known[f.text] = true
				kind, text, _ := strings.Cut(f.text, " ")
				out = append(out, analyzer.Effect{Kind: kind, Text: text, At: d.sym, Line: f.line})
			}
		}
		for _, e := range a.callees[queue[0]] {
			// A handler that is only registered here runs on its own.
			if been[e.To] || e.Kind == analyzer.EdgeUse || e.Kind == analyzer.EdgeRef && a.isEntry[e.To] {
				continue
			}
			been[e.To] = true
			queue = append(queue, e.To)
		}
	}
	return out
}

type effectFinder struct {
	info  *types.Info
	texts map[types.Object]string
	own   func(*types.Func) bool // whether it belongs to the repository
}

// variableTexts are strings that package variables begin with: SQL is often kept there.
func variableTexts(p *packages.Package) map[types.Object]string {
	out := map[types.Object]string{}
	for _, f := range p.Syntax {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				v, ok := s.(*ast.ValueSpec)
				if !ok || len(v.Names) != len(v.Values) {
					continue
				}
				for i, n := range v.Names {
					if c := p.TypesInfo.Types[v.Values[i]].Value; c != nil && c.Kind() == constant.String {
						out[p.TypesInfo.Defs[n]] = constant.StringVal(c)
					}
				}
			}
		}
	}
	return out
}

func (e *effectFinder) find(f *ast.File, say func(n ast.Node, kind, text string)) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			if g, isVar := d.(*ast.GenDecl); !isVar || g.Tok != token.VAR {
				continue
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				e.call(n, func(kind, text string) { say(n, kind, text) })
			case ast.Expr:
				if s, ok := e.constant(n); ok {
					if fn != nil {
						for _, text := range sqlEffects(s) {
							say(n, "database", text)
						}
					}
					return false // its parts say nothing more
				}
			}
			return true
		})
	}
}

// constant is the text of an expression if it is known.
func (e *effectFinder) constant(x ast.Expr) (string, bool) {
	if v := e.info.Types[x].Value; v != nil && v.Kind() == constant.String {
		return constant.StringVal(v), true
	}
	if id, ok := x.(*ast.Ident); ok {
		s, ok := e.texts[e.info.Uses[id]]
		return s, ok
	}
	return "", false
}

var (
	sqlStart   = regexp.MustCompile(`(?i)^\s*(with|select|insert|update|delete|merge|replace|create|alter|drop|truncate)\s`)
	sqlComment = regexp.MustCompile(`(?m)--.*$|(?s)/\*.*?\*/`)
	sqlName    = `((?:[\w"` + "`" + `]+\.)?[\w"` + "`" + `%]+)`
	sqlWrites  = regexp.MustCompile(`(?i)\b(?:insert\s+(?:or\s+\w+\s+|ignore\s+)?into|replace\s+into|merge\s+into|truncate(?:\s+table)?|delete\s+from)\s+` + sqlName + `|\bupdate\s+(?:only\s+)?` + sqlName + `(?:\s+(?:as\s+)?\w+)?\s+set\b`)
	sqlReads   = regexp.MustCompile(`(?i)\b(delete\s+)?(?:from|join)\s+(?:only\s+|lateral\s+)?` + sqlName)
	sqlSchema  = regexp.MustCompile(`(?i)^\s*(create|alter|drop)\s+(?:unique\s+)?(table|index|view|type|schema)\b`)
	sqlNamed   = regexp.MustCompile(`(?i)(?:\bwith|,)\s*(?:recursive\s+)?(\w+)\s*(?:\([^)]*\)\s*)?as\s+(?:not\s+)?(?:materialized\s+)?\(`)
)

// sqlEffects tells which tables a statement reads and writes.
func sqlEffects(s string) []string {
	s = strings.TrimSpace(sqlComment.ReplaceAllString(s, " "))
	if !sqlStart.MatchString(s) {
		return nil
	}
	if sqlSchema.MatchString(s) {
		return []string{"changes the schema"}
	}
	named := map[string]bool{}
	for _, m := range sqlNamed.FindAllStringSubmatch(s, -1) {
		named[strings.ToLower(m[1])] = true
	}
	var out []string
	add := func(verb, table string) {
		table = strings.ToLower(strings.NewReplacer(`"`, "", "`", "").Replace(table))
		switch {
		case named[table] || table == "set" || table == "select" || table == "unnest" || table == "generate_series":
			return
		case strings.Contains(table, "%"):
			table = "a table chosen at run time"
		}
		if text := verb + " " + table; !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	for _, m := range sqlWrites.FindAllStringSubmatch(s, -1) {
		add("writes", cmp.Or(m[1], m[2]))
	}
	for _, m := range sqlReads.FindAllStringSubmatch(s, -1) {
		if m[1] == "" {
			add("reads", m[2])
		}
	}
	return out
}

// quiet are parts of paths of packages that only watch the program or help it.
var quiet = regexp.MustCompile(`(^|[/.\-])(otel|opentelemetry|zap|zerolog|logrus|slog|log|logger|logging|trace|tracing|metric|metrics|prometheus|sentry[\w-]*|errgroup|semaphore|x/sync|x/time|backoff|retry|gomega|testify|validator|chi|echo|gin|fiber|mux|cobra|context|ctxutil)($|[/.\-])`)

var (
	messagePackage = regexp.MustCompile(`(?i)(kafka|sarama|franz|nats|rabbit|amqp|pubsub|sqs|sns|pulsar|stan\.go)`)
	messageVerb    = regexp.MustCompile(`^(Send|Publish|Produce|Emit|Enqueue|WriteMessages)`)
	cachePackage   = regexp.MustCompile(`(?i)(redis|valkey|memcache)`)
	sqlPackage     = regexp.MustCompile(`(^database/sql$|jmoiron/sqlx|/pgx|lib/pq|go-sql-driver)`)
	httpVerb       = regexp.MustCompile(`^(Do|Get|Post|PostForm|Head)$`)
)

func (e *effectFinder) call(n *ast.CallExpr, say func(kind, text string)) {
	id := calledIdent(n.Fun)
	if id == nil {
		return
	}
	fn, ok := e.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return
	}
	pkg, name, owner := fn.Pkg().Path(), fn.Name(), ""
	if r := fn.Signature().Recv(); r != nil {
		t := r.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if named, ok := t.(*types.Named); ok {
			owner = named.Obj().Name()
		}
	}
	arg := func(i int) string {
		if i < len(n.Args) {
			s, _ := e.constant(n.Args[i])
			return s
		}
		return ""
	}
	named := func(kind, text, what string) {
		if what != "" {
			text += " " + shortened(what)
		}
		say(kind, text)
	}
	if rpc(fn) {
		say("service", "calls "+strings.TrimSuffix(strings.TrimSuffix(owner, "Client"), "client")+"."+name+" over gRPC")
		return
	}
	switch pkg {
	case "net/http":
		switch {
		case name == "NewRequest" && arg(1) != "":
			named("service", "calls", arg(1))
		case name == "NewRequestWithContext" && arg(2) != "":
			named("service", "calls", arg(2))
		case (owner == "" || owner == "Client") && httpVerb.MatchString(name):
			if u := arg(0); u != "" {
				named("service", "calls", u)
			} else {
				say("service", "calls another service over HTTP")
			}
		}
		return
	case "os":
		switch {
		case owner != "":
		case name == "Getenv" || name == "LookupEnv":
			named("setting", "reads the environment variable", arg(0))
		case slices.Contains([]string{"WriteFile", "Create", "CreateTemp", "Mkdir", "MkdirAll", "MkdirTemp", "Rename", "OpenFile", "Chmod", "Truncate", "Symlink", "Link"}, name):
			say("file", "writes files")
		case name == "Remove" || name == "RemoveAll":
			say("file", "deletes files")
		case name == "ReadFile" || name == "Open" || name == "ReadDir":
			say("file", "reads files")
		case name == "StartProcess":
			say("program", "runs another program")
		}
		return
	case "os/exec":
		if name == "Command" {
			named("program", "runs", cmp.Or(arg(0), "another program"))
		} else if name == "CommandContext" {
			named("program", "runs", cmp.Or(arg(1), "another program"))
		}
		return
	case "net/smtp":
		if name == "SendMail" {
			say("mail", "sends mail")
		}
		return
	}
	if sqlPackage.MatchString(pkg) {
		asks := strings.HasPrefix(name, "Exec") || strings.HasPrefix(name, "Query") || name == "Get" || name == "Select"
		if asks && owner != "Stmt" && !e.knowsSQL(n) {
			say("database", "runs SQL that is put together at run time")
		}
		return
	}
	if messagePackage.MatchString(pkg) && messageVerb.MatchString(name) {
		// Also a wrapper in the repository: the topic is often known only where it is called.
		named("message", "sends messages", toTopic(e.topic(n)))
		return
	}
	if first, _, _ := strings.Cut(pkg, "/"); !strings.Contains(first, ".") || quiet.MatchString(pkg) || e.own(fn) {
		return
	}
	switch {
	case cachePackage.MatchString(pkg):
		if takesContext(fn) && owner != "" {
			say("cache", "Redis: "+name)
		}
	case strings.HasPrefix(pkg, "gorm.io/gorm") && owner == "DB":
		switch name {
		case "Create", "Save", "Update", "Updates", "Delete", "FirstOrCreate":
			named("database", "writes", e.model(n))
		case "Find", "First", "Take", "Last", "Scan", "Pluck", "Count":
			named("database", "reads", e.model(n))
		}
	case takesContext(fn):
		what := name
		if owner != "" {
			what = owner + "." + name
		}
		say("library", "calls "+fn.Pkg().Name()+"."+what)
	}
}

func toTopic(t string) string {
	if t == "" {
		return ""
	}
	return "to " + t
}

// shortened keeps an address or a name readable.
func shortened(s string) string {
	s, _, _ = strings.Cut(s, "?")
	const longest = 60
	if r := []rune(s); len(r) > longest {
		return string(r[:longest]) + "…"
	}
	return s
}

// knowsSQL reports whether one of the arguments is SQL that can be read.
func (e *effectFinder) knowsSQL(n *ast.CallExpr) bool {
	for _, a := range n.Args {
		if s, ok := e.constant(a); ok && sqlStart.MatchString(sqlComment.ReplaceAllString(s, " ")) {
			return true
		}
	}
	return false
}

// topic finds where a message goes: a field Topic or Subject of an argument, or a
// text that looks like a name.
func (e *effectFinder) topic(n *ast.CallExpr) string {
	found := ""
	for _, a := range n.Args {
		if s, ok := e.constant(a); ok && found == "" && s != "" && !strings.ContainsAny(s, " \n{") {
			found = s
		}
		ast.Inspect(a, func(x ast.Node) bool {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && (k.Name == "Topic" || k.Name == "Subject" || k.Name == "Queue") {
					if s, ok := e.constant(kv.Value); ok {
						found = s
					}
				}
			}
			return true
		})
	}
	return found
}

// model is the type of the rows gorm is given.
func (e *effectFinder) model(n *ast.CallExpr) string {
	if len(n.Args) == 0 {
		return ""
	}
	t := e.info.TypeOf(n.Args[0])
	for {
		switch x := types.Unalias(t).(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Slice:
			t = x.Elem()
		case *types.Named:
			return x.Obj().Name()
		default:
			return ""
		}
	}
}

// rpc reports whether a method is one of a generated gRPC client.
func rpc(fn *types.Func) bool {
	s := fn.Signature()
	if s.Recv() == nil || !s.Variadic() || s.Params().Len() == 0 {
		return false
	}
	last, ok := s.Params().At(s.Params().Len() - 1).Type().(*types.Slice)
	return ok && isNamed(last.Elem(), "google.golang.org/grpc", "CallOption")
}

func takesContext(fn *types.Func) bool {
	p := fn.Signature().Params()
	return p.Len() > 0 && isNamed(p.At(0).Type(), "context", "Context")
}

func isNamed(t types.Type, pkg, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == name && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg
}
