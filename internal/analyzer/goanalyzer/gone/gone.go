// Package gone finds protection that a change has taken away: checks, locks,
// cleanup and tests. What is not there any more is easily overlooked in a diff.
//
// It compares the syntax of both versions of the changed files, so it also works
// where the code does not compile. It says nothing when the protection may have
// moved or is written in another way.
package gone

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// Found is a place in the new version where something is missing.
type Found struct {
	Path string
	Line int
	Text string
}

// Find compares the changed files with the base, given by old path.
func Find(files []diffparse.FileDiff, base map[string][]byte) []Found {
	c := change{old: map[string]*function{}, now: map[string]*function{}}
	block := 0
	for _, f := range files {
		if !strings.HasSuffix(f.Path(), ".go") || len(f.Hunks) == 0 {
			continue
		}
		src := base[f.OldPath]
		if f.OldPath != "" && src == nil {
			continue
		}
		deleted, added := map[int]int{}, map[int]int{}
		for _, h := range f.Hunks {
			block++
			for _, l := range h.Lines {
				switch l.Kind {
				case diffparse.KindDel:
					deleted[l.OldNo] = block
				case diffparse.KindAdd:
					added[l.NewNo] = block
				default:
					block++
				}
			}
		}
		read(c.old, f.OldPath, path.Dir(f.Path()), src, deleted)
		if f.NewPath != "" {
			read(c.now, f.NewPath, path.Dir(f.Path()), apply(src, f), added)
		}
	}
	for _, f := range c.now {
		for _, t := range f.things {
			if t.block > 0 {
				c.gained = append(c.gained, t)
			}
		}
	}

	var out []Found
	for _, id := range slices.Sorted(maps.Keys(c.old)) {
		was, is := c.old[id], c.now[id]
		if is == nil || is.generated {
			continue
		}
		say := func(line int, format string, args ...any) {
			p, n, _ := diffparse.Follow(files, was.path, line)
			if p != is.path {
				n = is.from // the function has moved to another file
			}
			out = append(out, Found{is.path, min(max(n, is.from), is.to), fmt.Sprintf(format, args...)})
		}
		if was.test {
			c.weakerTest(was, is, say)
		} else {
			c.lost(was, is, say)
		}
	}
	out = append(out, c.lostTests(files)...)
	slices.SortStableFunc(out, func(x, y Found) int { return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line)) })
	return out
}

type change struct {
	old, now map[string]*function // by directory, receiver and name
	gained   []thing              // on added lines
}

// function is a declared function, with the literals in it.
type function struct {
	path, dir, name string
	from, to        int
	test, generated bool
	things          []thing
	names           map[string]bool // every identifier in it
	loops           int
	asserts         int
	givesT          int // calls of other code that get the t of a test
}

type kind int

const (
	check   kind = iota // a condition that ends the function with an error
	call                // of a function that protects, by its name
	lock                // what is locked
	cleanup             // a deferred call
	plain               // any call, to find a cleanup that is not deferred
	rescue              // recover
	limit               // a context with a time limit
	assert              // a check of a test
	branch              // any if or switch
)

type thing struct {
	kind  kind
	text  string
	root  string   // the variable it begins with
	names []string // what a check is about, without the variable
	line  int
	block int // of deleted and added lines without another one between them; 0: the line is the same
}

type saying func(line int, format string, args ...any)

func (f *function) of(k kind) []thing {
	var out []thing
	for _, t := range f.things {
		if t.kind == k {
			out = append(out, t)
		}
	}
	return out
}

func (f *function) has(k kind, text string) bool {
	return slices.ContainsFunc(f.things, func(t thing) bool { return t.kind == k && t.text == text })
}

func (c *change) gains(k kind, same func(thing) bool) bool {
	return slices.ContainsFunc(c.gained, func(t thing) bool { return t.kind == k && same(t) })
}

func (c *change) lost(was, is *function, say saying) {
	var calls []string // of functions that protect, and are gone
	seen := map[string]bool{}
	once := func(s string) bool {
		first := !seen[s]
		seen[s] = true
		return first
	}
	for _, t := range was.things {
		if t.block == 0 {
			continue
		}
		switch t.kind {
		case call:
			if is.has(call, t.text) || c.gains(call, func(x thing) bool { return last(x.text) == last(t.text) }) || c.checksNow(is) {
				continue
			}
			if once(t.text) {
				calls = append(calls, t.text)
				say(t.line, "%s does not call %s any more", is.name, t.text)
			}
		case lock:
			if len(is.of(lock)) > 0 || c.gains(lock, func(x thing) bool { return last(x.text) == last(t.text) }) {
				continue
			}
			if once("lock " + t.text) {
				say(t.line, "%s does not lock %s any more", is.name, t.text)
			}
		case cleanup:
			if !is.names[t.root] || is.has(cleanup, t.text) || is.has(plain, t.text) {
				continue
			}
			if once("cleanup " + t.text) {
				say(t.line, "%s does not call %s() at the end any more", is.name, t.text)
			}
		case rescue:
			if len(is.of(rescue)) == 0 && !c.gains(rescue, func(thing) bool { return true }) && once("recover") {
				say(t.line, "%s does not recover from a panic any more", is.name)
			}
		case limit:
			if len(is.of(limit)) == 0 && !c.gains(limit, func(thing) bool { return true }) && once("limit") {
				say(t.line, "%s has no time limit any more: %s is gone", is.name, t.text)
			}
		}
	}
	if !was.generated {
		c.lostChecks(was, is, calls, say)
	}
}

// asksOnly reports whether a condition is nothing but a call of one of the functions.
func asksOnly(cond string, calls []string) bool {
	cond = strings.TrimPrefix(cond, "!")
	return strings.HasSuffix(cond, ")") && !strings.Contains(cond, "&&") && !strings.Contains(cond, "||") &&
		slices.ContainsFunc(calls, func(f string) bool { return strings.HasPrefix(cond, f+"(") })
}

// checksNow reports whether the function has got a call that checks something: the
// old checks may be there.
func (c *change) checksNow(f *function) bool {
	return slices.ContainsFunc(f.things, func(t thing) bool { return t.kind == call && t.block > 0 })
}

// manyChecks in one function are told in one marker.
const manyChecks = 2

// calls are gone and told already.
func (c *change) lostChecks(was, is *function, calls []string, say saying) {
	instead := map[int]int{} // new conditions in place of old ones, by block
	for _, t := range is.of(branch) {
		instead[t.block]++
	}
	var gone []thing
	for _, t := range was.of(check) {
		if t.block == 0 || is.has(check, t.text) || !is.names[t.root] || c.checksNow(is) || asksOnly(t.text, calls) {
			continue
		}
		about := func(x thing) bool {
			return slices.ContainsFunc(x.names, func(n string) bool { return slices.Contains(t.names, n) })
		}
		if c.gains(check, about) {
			continue
		}
		if instead[t.block] > 0 {
			instead[t.block]--
			continue
		}
		gone = append(gone, t)
	}
	if len(gone) <= manyChecks {
		for _, t := range gone {
			say(t.line, "%s does not check %s any more", is.name, t.text)
		}
		return
	}
	var texts []string
	for _, t := range gone {
		texts = append(texts, t.text)
	}
	const shown = 4
	more := ""
	if len(texts) > shown {
		texts, more = texts[:shown], fmt.Sprintf(" and %d more", len(gone)-shown)
	}
	say(gone[0].line, "%s has lost %d checks: %s%s", is.name, len(gone), strings.Join(texts, ", "), more)
}

func (c *change) weakerTest(was, is *function, say saying) {
	if !isTest(was) || is.asserts >= was.asserts || is.loops > was.loops || is.givesT > was.givesT {
		return
	}
	for _, t := range was.of(assert) {
		if t.block > 0 {
			n, are := was.asserts-is.asserts, "are"
			if n == 1 {
				are = "is"
			}
			say(t.line, "%s checks less than before: %d of %d checks %s gone", is.name, n, was.asserts, are)
			return
		}
	}
}

func isTest(f *function) bool {
	return f.test && strings.HasPrefix(f.name, "Test") && f.name != "TestMain"
}

// lostTests finds tests that are gone while the code they tried is still there.
func (c *change) lostTests(files []diffparse.FileDiff) []Found {
	came := map[string]int{} // new tests by directory
	for id, f := range c.now {
		if c.old[id] == nil && isTest(f) {
			came[f.dir]++
		}
	}
	gone := map[string][]*function{}
	code := map[string]bool{} // names of functions that are gone
	for id, f := range c.old {
		switch {
		case c.now[id] != nil:
		case isTest(f):
			gone[f.dir] = append(gone[f.dir], f)
		case !f.test:
			code[last(f.name)] = true
		}
	}
	var out []Found
	for dir, tests := range gone {
		if came[dir] >= len(tests) {
			continue // renamed, or written anew
		}
		slices.SortFunc(tests, func(x, y *function) int { return cmp.Or(cmp.Compare(x.path, y.path), cmp.Compare(x.from, y.from)) })
		at := map[string]int{} // the marker of a file
		others := map[string]int{}
		for _, f := range tests {
			needed := slices.ContainsFunc(slices.Collect(maps.Keys(code)), func(n string) bool { return f.names[n] })
			p, line, _ := diffparse.Follow(files, f.path, f.from)
			if needed || p == "" {
				continue
			}
			if _, again := at[p]; again {
				others[p]++
				continue
			}
			at[p] = len(out)
			out = append(out, Found{p, line, f.name})
		}
		for p, i := range at {
			switch n := others[p]; n {
			case 0:
				out[i].Text += " is gone, and no new test has come for it"
			case 1:
				out[i].Text += " and 1 more test are gone, and fewer new ones have come"
			default:
				out[i].Text += fmt.Sprintf(" and %d more tests are gone, and fewer new ones have come", n)
			}
		}
	}
	return out
}

// apply makes the new version of a file from the old one.
func apply(src []byte, f diffparse.FileDiff) []byte {
	old := strings.SplitAfter(string(src), "\n")
	var b strings.Builder
	at := 1
	for _, h := range f.Hunks {
		first := h.OldStart
		if h.OldLines == 0 {
			first++ // the hunk comes after this line
		}
		for ; at < first && at <= len(old); at++ {
			b.WriteString(old[at-1])
		}
		for _, l := range h.Lines {
			if l.Kind != diffparse.KindDel {
				b.WriteString(l.Text + "\n")
			}
		}
		at = first + h.OldLines
	}
	for ; at <= len(old); at++ {
		b.WriteString(old[at-1])
	}
	return []byte(b.String())
}

func read(into map[string]*function, p, dir string, src []byte, blocks map[int]int) {
	fset := token.NewFileSet()
	file, _ := parser.ParseFile(fset, p, src, parser.ParseComments|parser.SkipObjectResolution)
	if file == nil {
		return
	}
	for _, d := range file.Decls {
		d, ok := d.(*ast.FuncDecl)
		if !ok || d.Body == nil {
			continue
		}
		name := d.Name.Name
		if d.Recv != nil && len(d.Recv.List) > 0 {
			name = rootOf(d.Recv.List[0].Type) + "." + name
		}
		line := func(n token.Pos) int { return fset.PositionFor(n, false).Line }
		f := &function{path: p, dir: dir, name: name, from: line(d.Pos()), to: line(d.End()), test: strings.HasSuffix(p, "_test.go"), generated: ast.IsGenerated(file), names: map[string]bool{}}
		r := reader{f: f, src: src, offset: func(n token.Pos) int { return fset.PositionFor(n, false).Offset }, line: line, blocks: blocks}
		r.read(d)
		into[dir+" "+name] = f
	}
}

type reader struct {
	f            *function
	src          []byte
	offset, line func(token.Pos) int
	blocks       map[int]int
}

func (r *reader) add(k kind, text, root string, names []string, at ast.Node) {
	n := r.line(at.Pos())
	r.f.things = append(r.f.things, thing{k, text, root, names, n, r.blocks[n]})
}

// protects are names of functions whose call is a check.
var protects = regexp.MustCompile(`^(?i:check|verify|validate|ensure|authori[sz]e|authenticate|sanitize|escape|auth|require)(d|r)?([A-Z_0-9].*)?$`)

// middleware are names of functions that are given to a router to guard it.
var middleware = regexp.MustCompile(`(?i)^(with|require)?(auth|csrf|cors|rate_?limit|permission)`)

// library functions with such names build something instead.
var builders = regexp.MustCompile(`^(regexp|errors|require|assert|template|url|html|strconv|json)\.`)

func (r *reader) read(d *ast.FuncDecl) {
	ast.Inspect(d, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n != d.Name {
				r.f.names[n.Name] = true
			}
		case *ast.ForStmt, *ast.RangeStmt:
			r.f.loops++
		case *ast.IfStmt:
			r.add(branch, "", "", nil, n)
			r.check(n)
		case *ast.SwitchStmt:
			r.add(branch, "", "", nil, n)
		case *ast.DeferStmt:
			if sel, ok := n.Call.Fun.(*ast.SelectorExpr); ok && len(n.Call.Args) == 0 && !strings.HasSuffix(sel.Sel.Name, "nlock") {
				if root := rootOf(sel.X); root != "" {
					r.add(cleanup, r.text(sel), root, nil, n)
				}
			}
		case *ast.CallExpr:
			r.call(n)
		}
		return true
	})
}

func (r *reader) call(n *ast.CallExpr) {
	text := r.text(n.Fun)
	name := last(text)
	if x, ok := n.Fun.(*ast.Ident); ok && x.Name == "recover" {
		r.add(rescue, text, "", nil, n)
	}
	sel, method := n.Fun.(*ast.SelectorExpr)
	switch {
	case method && (name == "Lock" || name == "RLock") && len(n.Args) == 0:
		r.add(lock, r.text(sel.X), rootOf(sel.X), nil, n)
	case text == "context.WithTimeout" || text == "context.WithDeadline":
		r.add(limit, text, "", nil, n)
	}
	if r.f.test {
		r.assertion(n, sel)
		return
	}
	if method {
		r.add(plain, text, rootOf(sel.X), nil, n)
	}
	if protects.MatchString(name) && !builders.MatchString(text) {
		r.add(call, text, "", nil, n)
	}
	for _, a := range n.Args {
		switch a.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			if t := r.text(a); middleware.MatchString(last(t)) && (name == "Use" || name == "With" || name == "Group") {
				r.add(call, t, "", nil, n)
			}
		}
	}
}

var failing = map[string]bool{"Error": true, "Errorf": true, "Fatal": true, "Fatalf": true, "Fail": true, "FailNow": true}

func (r *reader) assertion(n *ast.CallExpr, sel *ast.SelectorExpr) {
	if sel != nil {
		x := rootOf(sel.X)
		if x == "t" && failing[sel.Sel.Name] || x == "assert" || x == "require" {
			r.f.asserts++
			r.add(assert, "", "", nil, n)
			return
		}
	}
	for _, a := range n.Args {
		if id, ok := a.(*ast.Ident); ok && id.Name == "t" {
			r.f.givesT++
		}
	}
}

// check notes a condition after which the function ends with an error.
func (r *reader) check(n *ast.IfStmt) {
	if len(n.Body.List) == 0 || !fails(n.Body.List, n.Cond) {
		return
	}
	names, root := operands(n.Cond)
	if len(names) > 0 {
		r.add(check, r.text(n.Cond), root, names, n)
	}
}

var (
	errorName = regexp.MustCompile(`^(?i:e|err\w*|\w*err|\w*error)$`)
	tellsFail = regexp.MustCompile(`(?i)err|fail|abort|reject|forbid|denied|unauthori[sz]ed|notfound|badrequest|panic|fatal|^exit$|writeheader`)
)

// fails reports whether a block leaves the function and says that something is wrong.
func fails(list []ast.Stmt, cond ast.Expr) bool {
	tells := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && tellsFail.MatchString(id.Name) {
				found = true
			}
			return !found
		})
		return found
	}
	switch s := list[len(list)-1].(type) {
	case *ast.ReturnStmt:
		for _, x := range s.Results {
			if id, ok := x.(*ast.Ident); ok && id.Name == "false" || tells(x) {
				return true
			}
		}
		if len(s.Results) > 0 {
			return false
		}
		if len(list) == 1 {
			return asksNil(cond)
		}
		return slices.ContainsFunc(list[:len(list)-1], func(s ast.Stmt) bool { return tells(s) })
	case *ast.ExprStmt:
		x, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch f := x.Fun.(type) {
		case *ast.Ident:
			return f.Name == "panic"
		case *ast.SelectorExpr:
			return f.Sel.Name == "Exit" || strings.HasPrefix(f.Sel.Name, "Fatal")
		}
	}
	return false
}

func asksNil(cond ast.Expr) bool {
	b, ok := cond.(*ast.BinaryExpr)
	if !ok || b.Op != token.EQL {
		return false
	}
	id, ok := b.Y.(*ast.Ident)
	return ok && id.Name == "nil"
}

// operands lists what a condition is about, and the first variable in it. Errors of
// calls are left out: such a condition belongs to its call.
func operands(cond ast.Expr) (names []string, root string) {
	ast.Inspect(cond, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			names = append(names, n.Sel.Name)
			if root == "" {
				root = rootOf(n)
			}
			if _, plain := n.X.(*ast.Ident); plain {
				return false
			}
		case *ast.Ident:
			switch n.Name {
			case "nil", "true", "false", "len", "cap", "string", "int":
				return true
			}
			if errorName.MatchString(n.Name) {
				return true
			}
			names = append(names, n.Name)
			if root == "" {
				root = n.Name
			}
		}
		return true
	})
	return names, root
}

func (r *reader) text(n ast.Node) string {
	lo, hi := r.offset(n.Pos()), r.offset(n.End())
	if lo < 0 || hi > len(r.src) || lo >= hi {
		return ""
	}
	const longest = 80
	s := []rune(strings.Join(strings.Fields(string(r.src[lo:hi])), " "))
	if len(s) > longest {
		return string(s[:longest]) + "…"
	}
	return string(s)
}

// rootOf is the variable or package an expression begins with.
func rootOf(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			e = x.X
		case *ast.CallExpr:
			e = x.Fun
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return ""
		}
	}
}

// last is the last name of "a.b.C".
func last(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }
