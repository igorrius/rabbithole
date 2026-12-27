// Package trail follows values from requests to the SQL they end in. It looks at
// every function once for each thing that can be passed to it, and keeps what becomes
// of it: which results, SQL and checks it reaches. It overlooks global variables and
// whatever is read back from a database, and it runs nothing.
package trail

import (
	"cmp"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Source is a parameter that carries what a client has sent.
type Source struct {
	Param *ssa.Parameter
	// Message: the parameter is a decoded message and not a request to read from.
	Message bool
}

// Flow is the way of one value into one SQL statement.
type Flow struct {
	Name string // as the client calls it, "" for all of what was sent
	Kind string // "number", "date" …; "" if it can be any text
	Text bool   // it becomes a part of the statement, not a value of it
	What string // "writes orders"
	// Steps are places: where the value is read, the calls it is passed to, the statement.
	Steps  []token.Pos
	Checks []Check
	Tagged bool // a tag of its field has a rule
	InPath bool // it is a part of the address
}

// Check is a place that compares the value, or parses it, before it gets there.
type Check struct {
	Pos  token.Pos
	Weak bool // only whether there is something
}

// Limits keep unusual code from taking forever. They count and do not measure time, so
// that the same code always gives the same answer.
const (
	maxSummaries = 150_000
	maxFacts     = 400 // in one function
	maxReached   = 200 // statements from one function
	maxCallees   = 12
	maxSteps     = 12
)

type tracer struct {
	callees func(ssa.CallInstruction) []*ssa.Function
	globals map[*ssa.Global]string
	known   map[question]*summary
}

type question struct {
	root ssa.Value // a parameter or a captured variable
	path string
	raw  bool
}

type summary struct {
	exits  []exit
	sinks  []reached
	checks []check
}

type exit struct {
	result int       // or -1
	root   ssa.Value // then: a parameter or a captured variable
	path   string
	lab    label
}

type reached struct {
	lab    label
	text   bool
	what   string
	steps  []token.Pos
	checks []Check
}

type check struct {
	lab label
	Check
}

type taint struct {
	path string
	lab  label
}

// New prepares for following values. callees resolves calls through interfaces.
func New(prog *ssa.Program, callees func(ssa.CallInstruction) []*ssa.Function) func(Source) []Flow {
	t := &tracer{callees: callees, globals: globalTexts(prog), known: map[question]*summary{}}
	return t.flows
}

func (t *tracer) flows(s Source) []Flow {
	sum := t.ask(question{root: s.Param, raw: !s.Message})
	type key struct {
		name string
		text bool
		at   token.Pos
	}
	at := map[key]int{}
	var out []Flow
	for _, r := range sum.sinks {
		if r.text && r.lab.kind != "" {
			continue // it cannot change the statement
		}
		from := r.lab.pos
		if from == token.NoPos {
			from = s.Param.Pos()
		}
		f := Flow{Name: r.lab.name, Kind: r.lab.kind, Text: r.text, What: r.what, Tagged: r.lab.tagged, InPath: r.lab.inPath, Checks: r.checks,
			Steps: slices.Compact(append([]token.Pos{from}, r.steps...))}
		k := key{f.Name, f.Text, f.Steps[len(f.Steps)-1]}
		if i, ok := at[k]; ok {
			// The way without a check is the one to know about.
			if c := cmp.Compare(len(f.Checks), len(out[i].Checks)); c < 0 || c == 0 && len(f.Steps) < len(out[i].Steps) {
				out[i] = f
			}
			continue
		}
		at[k] = len(out)
		out = append(out, f)
	}
	return out
}

func (t *tracer) ask(q question) *summary {
	if s := t.known[q]; s != nil {
		return s // empty while it is being worked out: recursion adds nothing new
	}
	s := &summary{}
	if len(t.known) >= maxSummaries {
		return s
	}
	t.known[q] = s
	fn := q.root.Parent()
	if fn == nil || len(fn.Blocks) == 0 {
		return s
	}
	f := &function{tracer: t, fn: fn, start: q, facts: map[ssa.Value][]taint{}, seen: map[fact]bool{}, places: map[ssa.Value]place{}, done: map[any]bool{}, joined: map[label]token.Pos{}}
	f.run()
	*s = f.out
	return s
}

type fact struct {
	root ssa.Value
	taint
}

type place struct {
	root ssa.Value
	path string
}

// event is something that happens to a value at an instruction.
type event struct {
	at    ssa.Instruction
	sink  *reached
	check *check
}

type function struct {
	*tracer
	fn     *ssa.Function
	start  question
	facts  map[ssa.Value][]taint
	seen   map[fact]bool
	places map[ssa.Value]place
	done   map[any]bool
	events []event
	joined map[label]token.Pos // where a value is first put together with other text
	out    summary
}

func (f *function) run() {
	f.add(f.start.root, f.start.path, label{raw: f.start.raw})
	for n := -1; n != len(f.seen); {
		n = len(f.seen)
		for _, b := range f.fn.Blocks {
			for _, i := range b.Instrs {
				f.step(i)
			}
		}
	}
	f.finish()
}

func (f *function) add(root ssa.Value, path string, l label) {
	switch root.(type) {
	case nil, *ssa.Global, *ssa.Const, *ssa.Function:
		return
	}
	if silent(root.Type()) && !l.raw || len(f.seen) >= maxFacts {
		return
	}
	x := fact{root, taint{shorten(path), l}}
	if !f.seen[x] {
		f.seen[x] = true
		f.facts[root] = append(f.facts[root], x.taint)
	}
}

// resolve finds the variable a value is a part of, and the fields that lead to it.
func (f *function) resolve(v ssa.Value) place {
	if p, ok := f.places[v]; ok {
		return p
	}
	f.places[v] = place{root: v} // a cycle ends here
	p := f.resolved(v)
	f.places[v] = p
	return p
}

func (f *function) resolved(v ssa.Value) place {
	if types.Identical(v.Type(), errorType) || isNamed(v.Type(), "context", "Context") {
		return place{}
	}
	part := func(x ssa.Value, seg string) place {
		p := f.resolve(x)
		if p.root != nil {
			p.path += seg
		}
		return p
	}
	element := func(m, key ssa.Value) place {
		if s, ok := constText(key); ok {
			return part(m, segment(s, s, false))
		}
		return part(m, "")
	}
	switch x := v.(type) {
	case *ssa.FieldAddr:
		return part(x.X, fieldSegment(x.X.Type(), x.Field))
	case *ssa.Field:
		return part(x.X, fieldSegment(x.X.Type(), x.Field))
	case *ssa.IndexAddr:
		return part(x.X, "")
	case *ssa.Index:
		return part(x.X, "")
	case *ssa.Slice:
		return part(x.X, "")
	case *ssa.UnOp:
		if x.Op == token.MUL || x.Op == token.ARROW {
			return part(x.X, "")
		}
	case *ssa.ChangeType:
		return part(x.X, "")
	case *ssa.Convert:
		return part(x.X, "")
	case *ssa.MultiConvert:
		return part(x.X, "")
	case *ssa.MakeInterface:
		return part(x.X, "")
	case *ssa.ChangeInterface:
		return part(x.X, "")
	case *ssa.TypeAssert:
		return part(x.X, "")
	case *ssa.SliceToArrayPointer:
		return part(x.X, "")
	case *ssa.Lookup:
		return element(x.X, x.Index)
	case *ssa.Range:
		return part(x.X, "")
	case *ssa.Next:
		return part(x.Iter, "")
	case *ssa.Extract:
		switch t := x.Tuple.(type) {
		case *ssa.Next:
			if x.Index > 0 {
				return part(t, "")
			}
		case *ssa.Lookup, *ssa.TypeAssert, *ssa.UnOp:
			if x.Index == 0 {
				return part(x.Tuple, "")
			}
		}
	}
	return place{root: v}
}

// carry tells what of a request is in a value.
func (f *function) carry(v ssa.Value, at ssa.Instruction) []taint {
	if v == nil {
		return nil
	}
	p := f.resolve(v)
	if p.root == nil {
		return nil
	}
	var out []taint
	for _, t := range f.facts[p.root] {
		if rest, ok := strings.CutPrefix(p.path, t.path); ok {
			pos := positioned(v.Pos(), at)
			if pos == token.NoPos {
				pos = nowhere
			}
			if l, ok := t.lab.follow(rest, unwrap(v).Type(), pos); ok {
				out = append(out, taint{lab: l})
			}
		} else if rest, ok := strings.CutPrefix(t.path, p.path); ok {
			if leaf(v.Type()) {
				rest = ""
			}
			out = append(out, taint{rest, t.lab})
		}
	}
	return out
}

// nowhere stands for a place in code the compiler has made up.
const nowhere token.Pos = 1

func (f *function) joins(at token.Pos, values ...[]taint) {
	for _, ts := range values {
		for _, t := range ts {
			if _, ok := f.joined[t.lab]; !ok && at != token.NoPos {
				f.joined[t.lab] = at
			}
		}
	}
}

// into notes that what is in from gets into the variable or field to.
func (f *function) into(to, from ssa.Value, at ssa.Instruction) {
	ts := f.carry(from, at)
	if len(ts) == 0 {
		return
	}
	if p := f.resolve(to); p.root != nil {
		for _, t := range ts {
			f.add(p.root, p.path+t.path, t.lab)
		}
	}
}

func (f *function) step(i ssa.Instruction) {
	switch i := i.(type) {
	case *ssa.Phi:
		for _, e := range i.Edges {
			f.into(i, e, i)
		}
	case *ssa.BinOp:
		switch i.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		default:
			f.joins(i.Pos(), f.carry(i.X, i), f.carry(i.Y, i))
			f.into(i, i.X, i)
			f.into(i, i.Y, i)
		}
	case *ssa.Store:
		f.into(i.Addr, i.Val, i)
		if _, ok := i.Val.Type().Underlying().(*types.Pointer); ok {
			f.into(i.Val, i.Addr, i) // two names of one thing
		}
	case *ssa.MapUpdate:
		p := f.resolve(i.Map)
		if s, ok := constText(i.Key); ok {
			p.path += segment(s, s, false)
		}
		if p.root != nil {
			for _, t := range f.carry(i.Value, i) {
				f.add(p.root, p.path+t.path, t.lab)
			}
		}
	case *ssa.Send:
		f.into(i.Chan, i.X, i)
	case *ssa.MakeClosure:
		f.closure(i)
	case *ssa.If:
		f.condition(i, i.Cond, 0)
	case ssa.CallInstruction:
		f.call(i)
	}
}

// closure has a function literal run where it is written: that is where it gets the
// variables around it.
func (f *function) closure(i *ssa.MakeClosure) {
	fn, ok := i.Fn.(*ssa.Function)
	if !ok {
		return
	}
	for k, b := range i.Bindings {
		for _, t := range f.carry(b, i) {
			type once struct {
				at ssa.Instruction
				k  int
				t  taint
			}
			if f.done[once{i, k, t}] {
				continue
			}
			f.done[once{i, k, t}] = true
			f.apply(i, f.ask(question{fn.FreeVars[k], t.path, t.lab.raw}), t.lab, token.NoPos, nil, func(v ssa.Value) ssa.Value {
				if n := slices.IndexFunc(fn.FreeVars, func(x *ssa.FreeVar) bool { return x == v }); n >= 0 {
					return i.Bindings[n]
				}
				return nil
			})
		}
	}
}

// apply does in the calling function what a summary says. at is NoPos where nobody
// would see a call.
func (f *function) apply(i ssa.Instruction, s *summary, of label, at token.Pos, args []ssa.Value, outside func(ssa.Value) ssa.Value) {
	nameOf := func(k int) (string, int) { return f.nameIn(args, k) }
	pos := at
	if pos == token.NoPos {
		pos = positioned(i.Pos(), nil)
	}
	if pos == token.NoPos {
		pos = nowhere
	}
	for _, e := range s.exits {
		l := e.lab.inCaller(of, pos, nameOf)
		if e.result >= 0 {
			if args != nil {
				if v, ok := i.(ssa.Value); ok {
					f.result(v, e.result, e.path, l)
				}
			}
			continue
		}
		if to := outside(e.root); to != nil {
			if p := f.resolve(to); p.root != nil {
				f.add(p.root, p.path+e.path, l)
			}
		}
	}
	for _, r := range s.sinks {
		r.lab = r.lab.inCaller(of, pos, nameOf)
		if at != token.NoPos && len(r.steps) < maxSteps {
			r.steps = append([]token.Pos{at}, r.steps...)
		}
		f.reach(i, r)
	}
	for _, c := range s.checks {
		c.lab = c.lab.inCaller(of, pos, nameOf)
		f.checked(i, c)
	}
}

// nameIn is the text of an argument, or 1 + the parameter it comes from.
func (f *function) nameIn(args []ssa.Value, k int) (string, int) {
	if k < 0 || k >= len(args) {
		return "", 0
	}
	if s, ok := constText(args[k]); ok {
		return s, 0
	}
	if p, ok := unwrap(args[k]).(*ssa.Parameter); ok && isText(p.Type()) {
		return "", 1 + slices.Index(f.fn.Params, p)
	}
	return "", 0
}

func (f *function) result(call ssa.Value, n int, path string, l label) {
	if _, ok := call.Type().(*types.Tuple); !ok {
		if n == 0 {
			f.add(call, path, l)
		}
		return
	}
	if call.Referrers() == nil {
		return
	}
	for _, r := range *call.Referrers() {
		if e, ok := r.(*ssa.Extract); ok && e.Index == n {
			f.add(e, path, l)
		}
	}
}

func (f *function) reach(i ssa.Instruction, r reached) {
	type once struct {
		at   ssa.Instruction
		lab  label
		text bool
		pos  token.Pos
	}
	if k := (once{i, r.lab, r.text, r.steps[len(r.steps)-1]}); !f.done[k] && len(f.events) < maxFacts*4 {
		f.done[k] = true
		f.events = append(f.events, event{at: i, sink: &r})
	}
}

func (f *function) checked(i ssa.Instruction, c check) {
	type once struct {
		at ssa.Instruction
		c  check
	}
	if k := (once{i, c}); !c.lab.raw && !f.done[k] && len(f.events) < maxFacts*4 {
		f.done[k] = true
		f.events = append(f.events, event{at: i, check: &c})
	}
}

// finish joins statements with the checks before them, and collects what leaves the function.
func (f *function) finish() {
	before := map[[2]*ssa.BasicBlock]bool{}
	for _, s := range f.events {
		if s.sink == nil || len(f.out.sinks) >= maxReached {
			continue
		}
		r := *s.sink
		r.checks = slices.Clone(r.checks)
		if at, ok := f.joined[r.lab]; ok && r.text && len(r.steps) == 1 {
			r.steps = []token.Pos{at, r.steps[0]}
		}
		for _, c := range f.events {
			if c.check != nil && c.at != s.at && c.check.lab.about(r.lab) && !slices.Contains(r.checks, c.check.Check) && precedes(c.at, s.at, before) {
				r.checks = append(r.checks, c.check.Check)
			}
		}
		f.out.sinks = append(f.out.sinks, r)
	}
	for _, e := range f.events {
		if e.check != nil && !slices.Contains(f.out.checks, *e.check) {
			f.out.checks = append(f.out.checks, *e.check)
		}
	}
	for _, b := range f.fn.Blocks {
		if ret, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok {
			for n, v := range ret.Results {
				if silent(v.Type()) {
					continue
				}
				for _, t := range f.carry(v, ret) {
					if e := (exit{result: n, path: t.path, lab: t.lab}); !slices.Contains(f.out.exits, e) {
						f.out.exits = append(f.out.exits, e)
					}
				}
			}
		}
	}
	leaves := func(v ssa.Value) {
		switch v.Type().Underlying().(type) {
		case *types.Pointer, *types.Map, *types.Slice, *types.Interface:
		default:
			return
		}
		for _, t := range f.facts[v] {
			if v == f.start.root && t.path == f.start.path {
				continue
			}
			f.out.exits = append(f.out.exits, exit{result: -1, root: v, path: t.path, lab: t.lab})
		}
	}
	for _, p := range f.fn.Params {
		leaves(p)
	}
	for _, v := range f.fn.FreeVars {
		leaves(v)
	}
}

// precedes reports whether b can run after a.
func precedes(a, b ssa.Instruction, known map[[2]*ssa.BasicBlock]bool) bool {
	from, to := a.Block(), b.Block()
	if from == to && slices.Index(from.Instrs, a) < slices.Index(from.Instrs, b) {
		return true
	}
	k := [2]*ssa.BasicBlock{from, to}
	if r, ok := known[k]; ok {
		return r
	}
	been := map[*ssa.BasicBlock]bool{}
	var walk func(*ssa.BasicBlock) bool
	walk = func(x *ssa.BasicBlock) bool {
		for _, s := range x.Succs {
			if s == to {
				return true
			}
			if !been[s] {
				been[s] = true
				if walk(s) {
					return true
				}
			}
		}
		return false
	}
	known[k] = walk(from)
	return known[k]
}

// condition notes which values an if looks at.
func (f *function) condition(i *ssa.If, v ssa.Value, depth int) {
	if depth > 6 {
		return
	}
	note := func(x ssa.Value, pos token.Pos, weak bool) {
		for _, t := range f.carry(x, i) {
			if pos != token.NoPos && t.path == "" { // not something that only contains it
				f.checked(i, check{t.lab, Check{pos, weak}})
			}
		}
	}
	switch x := v.(type) {
	case *ssa.UnOp:
		if x.Op == token.NOT {
			f.condition(i, x.X, depth+1)
		}
	case *ssa.Phi:
		for _, e := range x.Edges {
			f.condition(i, e, depth+1)
		}
	case *ssa.BinOp:
		weak := empty(x.X) || empty(x.Y)
		for _, o := range []ssa.Value{x.X, x.Y} {
			if c, ok := o.(*ssa.Call); ok {
				if b, ok := c.Call.Value.(*ssa.Builtin); ok && b.Name() == "len" {
					o = c.Call.Args[0]
				}
			}
			note(o, x.Pos(), weak)
		}
	case *ssa.Call:
		f.asked(x, note)
	case *ssa.Lookup:
		note(x.Index, x.Pos(), false)
	case *ssa.Extract:
		switch t := x.Tuple.(type) {
		case *ssa.Lookup:
			note(t.Index, t.Pos(), false)
		case *ssa.Call:
			f.asked(t, note)
		}
	}
}

var reads = regexp.MustCompile(`(?i)^(decode|read|bind|unmarshal|scan)`)

// asked notes a call whose answer decides, unless it only reports that reading failed.
func (f *function) asked(c *ssa.Call, note func(ssa.Value, token.Pos, bool)) {
	if fn := called(&c.Call); fn != nil && reads.MatchString(fn.Name()) {
		return
	}
	for _, a := range operands(&c.Call) {
		note(a, c.Pos(), false)
	}
}

// empty are things one compares with to learn whether there is anything.
func empty(v ssa.Value) bool {
	c, ok := unwrap(v).(*ssa.Const)
	if !ok {
		return false
	}
	if c.Value == nil {
		return true
	}
	s := c.Value.ExactString()
	return s == `""` || s == "0" || s == "1"
}

// operands are the arguments of a call with the receiver, as its function gets them.
func operands(c *ssa.CallCommon) []ssa.Value {
	if c.IsInvoke() {
		return append([]ssa.Value{c.Value}, c.Args...)
	}
	return c.Args
}

func (f *function) call(i ssa.CallInstruction) {
	c := i.Common()
	if b, ok := c.Value.(*ssa.Builtin); ok {
		switch b.Name() {
		case "append", "min", "max":
			for _, a := range c.Args {
				if v, ok := i.(ssa.Value); ok {
					f.into(v, a, i)
				}
			}
		case "copy":
			f.into(c.Args[0], c.Args[1], i)
		}
		return
	}
	args := operands(c)
	carried := make([][]taint, len(args))
	any := false
	for k, a := range args {
		carried[k] = f.carry(a, i)
		any = any || len(carried[k]) > 0
	}
	if !any {
		return
	}
	var own []*ssa.Function
	if s := c.StaticCallee(); s != nil {
		if len(s.Blocks) > 0 {
			own = append(own, s)
		}
	} else {
		for _, x := range f.callees(i) {
			if len(x.Blocks) > 0 && len(own) < maxCallees {
				own = append(own, x)
			}
		}
	}
	if s := f.sinkOf(c, len(own) > 0); s != nil {
		f.sink(i, s)
		return
	}
	if len(own) == 0 {
		f.library(i, c, args, carried)
		return
	}
	for _, fn := range own {
		if len(fn.Params) != len(args) {
			continue
		}
		for k, ts := range carried {
			for _, t := range ts {
				type once struct {
					at ssa.Instruction
					p  *ssa.Parameter
					t  taint
				}
				if f.done[once{i, fn.Params[k], t}] {
					continue
				}
				f.done[once{i, fn.Params[k], t}] = true
				f.apply(i, f.ask(question{fn.Params[k], t.path, t.lab.raw}), t.lab, i.Pos(), args, func(v ssa.Value) ssa.Value {
					if n := slices.IndexFunc(fn.Params, func(p *ssa.Parameter) bool { return p == v }); n >= 0 {
						return args[n]
					}
					return nil
				})
			}
		}
	}
}

func (f *function) sink(i ssa.CallInstruction, s *sink) {
	pos := i.Pos()
	if pos == token.NoPos {
		pos = nowhere
	}
	note := func(v ssa.Value, text bool) {
		for _, t := range f.carry(v, i) {
			f.reach(i, reached{lab: t.lab, text: text, what: s.what, steps: []token.Pos{pos}})
		}
	}
	if s.text != nil {
		note(s.text, true)
	}
	for _, v := range s.values {
		note(v, false)
	}
}

var (
	fills    = regexp.MustCompile(`(?i)(decode|unmarshal|bind|scan|parse|^read|copy|body|^as$)`)
	collects = regexp.MustCompile(`^(Write|Add|Set|Append|Push|Put)`)
	quotes   = regexp.MustCompile(`(?i)^(quote|sanitize)`)
	tests    = regexp.MustCompile(`(?i)(parse|valid|check|verify|match|^ato)`)
	byTags   = regexp.MustCompile(`^(Struct|StructCtx|Validate|ValidateStruct)$`)
	kept     = regexp.MustCompile(`^((Must)?Get(String|Int|Int64|Uint|Uint64|Float64|Bool|Time|Duration|StringSlice|StringMap)?|Set|Value|Locals|Context|UserContext)$`)
	inPath   = regexp.MustCompile(`^(PathValue|URLParam|Params?|ParamsInt)$`)
	sqlParts = regexp.MustCompile(`^(ToSql|ToSQL|Build|MustSql)$`)
)

// library guesses what a function without source does: its results are made of its
// arguments, and what reads something fills the pointers it is given.
func (f *function) library(i ssa.CallInstruction, c *ssa.CallCommon, args []ssa.Value, carried [][]taint) {
	fn := called(c)
	if fn == nil {
		return
	}
	name, sig := fn.Name(), c.Signature()
	pkg := ""
	if fn.Pkg() != nil {
		pkg = fn.Pkg().Path()
	}
	if len(carried[0]) > 0 && carried[0][0].lab.raw && isRequest(args[0].Type()) && kept.MatchString(name) {
		return // what the server has put there
	}
	if p := sig.Params(); p.Len() > 0 && isNamed(p.At(0).Type(), "context", "Context") && !fills.MatchString(name) {
		return // it asks somebody else; the answer is not what was sent
	}
	if pkg == "fmt" || collects.MatchString(name) {
		f.joins(i.Pos(), carried...)
	}
	what, key := "", 0
	for k := range args {
		if k == 0 && (c.IsInvoke() || sig.Recv() != nil) {
			continue
		}
		if s, n := f.nameIn(args, k); s != "" || n > 0 {
			what, key = s, n
			break
		}
	}
	pos := i.Pos()
	if pos == token.NoPos {
		pos = nowhere
	}
	read := label{pos: pos, name: what, key: key, inPath: inPath.MatchString(name)}

	var from []label
	for _, ts := range carried {
		for _, t := range ts {
			if !slices.Contains(from, t.lab) {
				from = append(from, t.lab)
			}
		}
	}
	if v, ok := i.(ssa.Value); ok {
		res := sig.Results()
		for n := range res.Len() {
			t := res.At(n).Type()
			if silent(t) || n == 0 && sqlParts.MatchString(name) && res.Len() > 1 {
				continue
			}
			for _, l := range from {
				if l.raw {
					if leaf(t) || what != "" || key > 0 {
						l = read
						if what == "" && key == 0 {
							l.name = plainName(name)
						}
					}
				} else if kindOf(t) == kindBool {
					continue
				}
				if !l.raw {
					if g, ok := strings.CutPrefix(name, "Get"); ok && g != "" && len(args) == 1 {
						l.name = join(l.name, lowerFirst(g))
					}
					if k := kindOf(t); k != "" {
						l.kind = k
					}
					if quotes.MatchString(name) && !strings.HasPrefix(pkg, "strconv") {
						l.kind = kindQuoted
					}
				}
				f.result(v, n, "", l)
			}
		}
		returnsError := res.Len() > 0 && types.Identical(res.At(res.Len()-1).Type(), errorType)
		if returnsError && tests.MatchString(name) && !byTags.MatchString(name) && !strings.HasPrefix(pkg, "encoding") {
			for _, l := range from {
				if !l.raw {
					f.checked(i, check{l, Check{pos, false}})
				}
			}
		}
	}
	give := func(to ssa.Value) {
		p := f.resolve(to)
		if p.root == nil {
			return
		}
		for _, l := range from {
			if l.raw {
				l = label{pos: pos}
			}
			f.add(p.root, p.path, l)
		}
	}
	if fills.MatchString(name) {
		for k, a := range args {
			if len(carried[k]) > 0 {
				continue
			}
			switch u := unwrap(a).Type().Underlying().(type) {
			case *types.Pointer:
				give(a)
			case *types.Interface: // func decode(r *http.Request, to any)
				if u.Empty() {
					give(a)
				}
			}
		}
	}
	collector := func(t types.Type) bool {
		p, n := named(t)
		return p == "strings" && n == "Builder" || p == "bytes" && n == "Buffer" || p == "net/url" && n == "Values" || strings.HasSuffix(n, "Args")
	}
	if len(args) > 0 && (collects.MatchString(name) || strings.HasPrefix(name, "Fprint")) && collector(unwrap(args[0]).Type()) {
		give(args[0])
	}
}

// plainName is what to call something read with a method such as UserAgent.
func plainName(method string) string {
	switch method {
	case "ReadAll", "Body", "BodyRaw", "GetRawData", "PostBody":
		return ""
	}
	return lowerFirst(method)
}

func isRequest(t types.Type) bool {
	pkg, name := named(t)
	switch {
	case pkg == "net/http" && name == "Request",
		pkg == "github.com/gin-gonic/gin" && name == "Context",
		strings.HasPrefix(pkg, "github.com/labstack/echo") && name == "Context",
		strings.HasPrefix(pkg, "github.com/gofiber/fiber") && name == "Ctx":
		return true
	}
	return false
}

// SourcesOf finds the parameters of a handler that carry what a client has sent. rpc
// says that its messages are decoded already.
func SourcesOf(fn *ssa.Function, rpc bool) []Source {
	var out []Source
	for k, p := range fn.Params {
		if isRequest(p.Type()) {
			out = append(out, Source{Param: p})
			continue
		}
		_, ptr := types.Unalias(p.Type()).(*types.Pointer)
		if !ptr || k == 0 && fn.Signature.Recv() != nil {
			continue
		}
		if isNamed(p.Type(), "connectrpc.com/connect", "Request") || rpc && !silent(p.Type()) {
			out = append(out, Source{Param: p, Message: true})
		}
	}
	return out
}
