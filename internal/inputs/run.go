package inputs

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// dialect is what one language and its libraries mean.
type dialect interface {
	// params are the values a handler is called with.
	params(r *run, fn *Func) []*value
	// read is a field of the request itself.
	read(r *run, name string, at Pos) *value
	// variable is one that is always there, or nil.
	variable(name string, at Pos) *value
	// call is one that leads out of the repository.
	call(r *run, c *call) *value
	// callee finds what a call runs that has another name there, or nil; args are changed
	// to those it gets.
	callee(r *run, c *call) *Func
}

// Follower follows values through the code of one language.
type Follower struct {
	code    Code
	dialect dialect
}

// New returns a follower for a language, or nil for one it does not know.
func New(language string, code Code) *Follower {
	switch language {
	case "ts":
		return &Follower{code, typescript{}}
	case "php":
		return &Follower{code, php{}}
	}
	return nil
}

// Knows reports whether values can be followed in a language.
func Knows(language string) bool { return New(language, nil) != nil }

const (
	maxCalls = 4000 // that one handler leads to
	maxStack = 24
	maxImpls = 4 // of one interface
	maxText  = 4000
)

// Follow returns the ways of what the requests for a handler bring. Ruled: something
// outside of it says what is allowed.
func (f *Follower) Follow(fn *Func, ruled bool) []Flow {
	r := &run{Follower: f, ruled: ruled, been: map[string]*value{}, seen: map[string]bool{}, globals: map[*Node]*value{}, kinds: map[string]string{}}
	this := &value{class: fn.Class}
	r.invoke(fn, this, f.dialect.params(r, fn), nil)
	return r.flows
}

// run is one request.
type run struct {
	*Follower
	ruled   bool
	flows   []Flow
	checks  []noted
	kinds   map[string]string // that rules leave to a value, by part and name
	been    map[string]*value // what calls with the same arguments returned
	seen    map[string]bool   // flows
	globals map[*Node]*value
	stack   []*Func
	calls   int
}

// noted is a check with the value it looks at.
type noted struct {
	label
	Check
}

// call is a call with what it is given.
type call struct {
	n     *Node
	env   *env
	recv  *value // never nil
	args  []*value
	nodes []*Node // of the arguments
	at    Pos
}

func (c *call) arg(i int) *value {
	if i < len(c.args) {
		return c.args[i]
	}
	return &value{}
}

// on is the name of what the function is called on: "db" of this.db.query().
func (c *call) on() string {
	if len(c.n.X) == 0 || c.n.X[0] == nil {
		return ""
	}
	switch x := c.n.X[0]; x.Op {
	case Var, Field, Class:
		return x.Name
	}
	return ""
}

func (r *run) pos(e *env, n *Node) Pos { return Pos{e.fn.Path, n.Line, n.Off} }

// invoke runs a function. named are arguments given by the name of the parameter.
func (r *run) invoke(fn *Func, this *value, args []*value, named map[string]*value) *value {
	var key strings.Builder
	key.WriteString(fn.Path + ":" + strconv.Itoa(fn.Start) + "(")
	this.key(&key, 0)
	for _, a := range args {
		key.WriteByte(',')
		a.key(&key, 0)
	}
	for _, k := range slices.Sorted(maps.Keys(named)) {
		key.WriteString("," + k + "=")
		named[k].key(&key, 0)
	}
	if v, ok := r.been[key.String()]; ok {
		return v
	}
	r.calls++
	if r.calls > maxCalls || len(r.stack) >= maxStack || slices.Contains(r.stack, fn) {
		return &value{}
	}
	r.been[key.String()] = &value{}
	e := &env{vars: map[string]*value{"this": this}, fn: fn, out: &[]*value{}}
	v := r.body(fn, e, args, named)
	r.been[key.String()] = v
	return v
}

// apply runs a function written in place, which sees the variables around it.
func (r *run) apply(c *closure, args ...*value) *value {
	r.calls++
	if c == nil || r.calls > maxCalls || len(r.stack) >= maxStack || slices.Contains(r.stack, c.fn) {
		return &value{}
	}
	return r.body(c.fn, &env{vars: map[string]*value{}, up: c.env, fn: c.fn, out: &[]*value{}}, args, nil)
}

func (r *run) body(fn *Func, e *env, args []*value, named map[string]*value) *value {
	r.stack = append(r.stack, fn)
	defer func() { r.stack = r.stack[:len(r.stack)-1] }()
	for i, p := range fn.Params {
		var v *value
		switch {
		case p.Rest:
			v = &value{}
			for _, a := range args[min(i, len(args)):] {
				v.put(a)
			}
		case i < len(args):
			v = args[i]
		case p.Target.Op == Var && named[p.Target.Name] != nil:
			v = named[p.Target.Name]
		case p.Default != nil:
			v = r.eval(p.Default, e)
		default:
			v = &value{}
		}
		if v == nil {
			v = &value{}
		}
		if v.row == "" && p.Type != "" && len(v.all()) == 0 && r.record(p.Type) {
			v = union(v, &value{row: p.Type})
		}
		if p.Target.Op == Var {
			e.vars[p.Target.Name] = v // never one of the function around it
		} else {
			r.declare(p.Target, e)
			r.assign(p.Target, v, e)
		}
	}
	if fn.Body != nil {
		if v := r.eval(fn.Body, e); fn.Body.Op != Block {
			return v
		}
	}
	return union(*e.out...)
}

// declare makes the names of a pattern those of this function.
func (r *run) declare(n *Node, e *env) {
	if n == nil {
		return
	}
	switch n.Op {
	case Var:
		e.vars[n.Name] = &value{}
	case Pattern:
		for _, x := range n.X {
			if len(x.X) > 0 {
				r.declare(x.X[0], e)
			}
		}
	}
}

// record reports whether a class is that of a database record.
func (r *run) record(class string) bool {
	return r.extends(class, "Model", "Authenticatable", "Pivot", "MorphPivot")
}

// extends reports whether a class is one of some, or made from it.
func (r *run) extends(class string, some ...string) bool {
	for range 6 {
		if slices.Contains(some, class) {
			return true
		}
		up, ok := r.code.Parent(class)
		if !ok {
			return false
		}
		class = up
	}
	return false
}

func (r *run) list(nodes []*Node, e *env) {
	for _, n := range nodes {
		r.eval(n, e)
	}
}

func (r *run) eval(n *Node, e *env) *value {
	if n == nil {
		return &value{}
	}
	switch n.Op {
	case Const:
		return &value{text: n.Text, whole: true}
	case Var:
		return r.variable(n, e)
	case Class:
		return &value{class: n.Name}
	case Field:
		return r.field(r.eval(n.X[0], e), n.Name, r.pos(e, n))
	case Elem:
		return r.elem(n, e)
	case Concat:
		return r.concat(n, e)
	case Math:
		out := &value{}
		for _, x := range n.X {
			for _, l := range r.eval(x, e).labels {
				l.kind = KindNumber
				out.add(l)
			}
		}
		return out
	case Either:
		var list []*value
		for _, x := range n.X {
			list = append(list, r.eval(x, e))
		}
		return union(list...)
	case Compare:
		for _, x := range n.X {
			r.note(r.eval(x, e), r.pos(e, n), n.Text, n.Weak)
		}
		return &value{}
	case Convert:
		return r.eval(n.X[0], e).only(n.Kind)
	case Call, Make:
		return r.call(n, e)
	case Template:
		return r.template(n, e)
	case Object, List:
		return r.object(n, e)
	case Spread, Entry:
		if len(n.X) > 0 {
			return r.eval(n.X[0], e)
		}
	case Function:
		return &value{fn: &closure{n.Fn, e}}
	case Assign:
		v := r.eval(n.X[1], e)
		r.assign(n.X[0], v, e)
		return v
	case If:
		r.eval(n.X[0], e)
		r.branch(n.X[1], n.X[2], e)
	case Loop:
		over := r.eval(n.X[0], e)
		if len(n.X) > 3 && n.X[3] != nil {
			r.assign(n.X[3], &value{labels: over.labels}, e)
		}
		if n.X[1] != nil {
			r.assign(n.X[1], element(over), e)
		}
		r.branch(n.X[2], nil, e)
	case Return:
		v := &value{}
		if len(n.X) > 0 {
			v = r.eval(n.X[0], e)
		}
		*e.out = append(*e.out, v)
		e.ended = true
	case Stop:
		r.list(n.X, e)
		e.ended = true
	case Block:
		for _, x := range n.X {
			if e.ended {
				break
			}
			r.eval(x, e)
		}
	default:
		r.list(n.X, e)
	}
	return &value{}
}

// branch runs one or the other: what is known after it holds for either.
func (r *run) branch(a, b *Node, e *env) {
	one := func(n *Node) *env {
		x := &env{vars: maps.Clone(e.vars), up: e.up, fn: e.fn, out: e.out}
		r.eval(n, x)
		return x
	}
	x, y := one(a), one(b)
	switch {
	case x.ended && y.ended:
		e.ended = true
	case x.ended:
		e.vars = y.vars
	case y.ended:
		e.vars = x.vars
	default:
		for k, v := range y.vars {
			x.vars[k] = union(x.vars[k], v)
		}
		e.vars = x.vars
	}
}

func (r *run) variable(n *Node, e *env) *value {
	if v := e.get(n.Name); v != nil {
		return v
	}
	if g := r.code.Global(e.fn.Path, n.Name); g != nil {
		v, ok := r.globals[g]
		if !ok {
			r.globals[g] = &value{}
			v = r.eval(g, &env{vars: map[string]*value{}, fn: e.fn, out: &[]*value{}})
			r.globals[g] = v
		}
		return v
	}
	if v := r.dialect.variable(n.Name, r.pos(e, n)); v != nil {
		return v
	}
	return &value{}
}

// element is any of those in a value.
func element(v *value) *value {
	list := []*value{{labels: v.labels}}
	for _, k := range v.keys() {
		list = append(list, v.fields[k])
	}
	if len(v.labels) == 0 {
		list = list[1:]
	}
	return union(list...)
}

func (r *run) field(v *value, name string, at Pos) *value {
	if v.request {
		if x := r.dialect.read(r, name, at); x != nil {
			return x
		}
		return &value{}
	}
	if v.result {
		if name == "data" || name == "value" || name == "output" {
			return &value{labels: v.labels, fields: v.fields}
		}
		return &value{}
	}
	if x := v.field(name); x != nil {
		return x
	}
	out := &value{}
	if name == "length" {
		for _, l := range v.labels {
			l.kind = KindNumber
			out.add(l)
		}
		return out
	}
	for _, l := range v.labels {
		if name != "searchParams" && !strings.HasPrefix(name, "#") {
			l.name = join(l.name, name)
		}
		out.add(l)
	}
	if strings.HasPrefix(name, "#") {
		return union(out, v.field("[]"))
	}
	return out
}

func (r *run) elem(n *Node, e *env) *value {
	v := r.eval(n.X[0], e)
	if len(n.X) < 2 || n.X[1] == nil {
		return element(v)
	}
	key := r.eval(n.X[1], e)
	if key.whole && len(key.labels) == 0 {
		return r.field(v, keyName(key.text), r.pos(e, n))
	}
	if len(v.labels) == 0 && !v.request { // only what is in there can be chosen
		r.note(key, r.pos(e, n), n.Text, false)
	}
	return element(v)
}

// keyName tells places in a list from names.
func keyName(s string) string {
	if _, err := strconv.Atoi(s); err == nil {
		return "#" + s
	}
	return s
}

func (r *run) concat(n *Node, e *env) *value {
	out := &value{whole: true}
	var b strings.Builder
	for _, x := range n.X {
		v := r.eval(x, e)
		for _, l := range v.all() {
			out.add(l)
		}
		if v.text != "" || v.whole {
			b.WriteString(v.text)
		} else {
			b.WriteString("%s")
		}
		out.whole = out.whole && v.whole
	}
	out.text = b.String()
	if len(out.text) > maxText {
		out.text = out.text[:maxText]
	}
	return out
}

func (r *run) object(n *Node, e *env) *value {
	out := &value{}
	for i, x := range n.X {
		switch {
		case x == nil:
		case x.Op == Spread:
			v := r.eval(x.X[0], e)
			for _, l := range v.labels {
				out.add(l)
			}
			for k, f := range v.fields {
				out.set(k, union(out.field(k), f))
			}
		case x.Op == Entry && x.Name != "":
			out.set(x.Name, r.eval(x.X[0], e))
		case x.Op == Entry:
			out.put(r.eval(x.X[0], e))
		default:
			out.set("#"+strconv.Itoa(i), r.eval(x, e))
		}
	}
	return out
}

// place is the value something is put into; it is made if there is none.
func (r *run) place(n *Node, e *env) *value {
	switch n.Op {
	case Var:
		v := e.get(n.Name)
		if v == nil {
			v = &value{}
			e.set(n.Name, v)
		}
		return v
	case Field, Elem:
		name := n.Name
		if n.Op == Elem {
			name = "[]"
			if len(n.X) > 1 && n.X[1] != nil {
				if k := r.eval(n.X[1], e); k.whole {
					name = keyName(k.text)
				}
			}
		}
		in := r.place(n.X[0], e)
		if in.request {
			return &value{}
		}
		v := in.field(name)
		if v == nil {
			v = &value{labels: r.field(in, name, r.pos(e, n)).labels}
			in.set(name, v)
		}
		return v
	}
	return r.eval(n, e)
}

func (r *run) assign(to *Node, v *value, e *env) {
	if to == nil {
		return
	}
	switch to.Op {
	case Var:
		e.set(to.Name, v)
	case Field:
		if in := r.place(to.X[0], e); !in.request {
			in.set(to.Name, v)
		}
	case Elem:
		in := r.place(to.X[0], e)
		if in.request {
			return
		}
		if len(to.X) > 1 && to.X[1] != nil {
			if k := r.eval(to.X[1], e); k.whole {
				in.set(keyName(k.text), v)
				return
			}
		}
		in.put(v)
	case Pattern:
		for _, x := range to.X {
			if x == nil || len(x.X) == 0 {
				continue
			}
			part := v
			if x.Name != "..." {
				part = r.field(v, x.Name, r.pos(e, x))
			}
			if len(x.X) > 1 && x.X[1] != nil {
				part = union(part, r.eval(x.X[1], e))
			}
			r.assign(x.X[0], part, e)
		}
	}
}

func (r *run) call(n *Node, e *env) *value {
	c := &call{n: n, env: e, recv: &value{}, at: r.pos(e, n)}
	if len(n.X) > 0 && n.X[0] != nil {
		c.recv = r.eval(n.X[0], e)
	}
	var named map[string]*value
	if len(n.X) > 0 {
		for _, x := range n.X[1:] {
			v := r.eval(x, e)
			if x.Op == Entry { // name: value
				if named == nil {
					named = map[string]*value{}
				}
				named[x.Name] = v
			}
			if x.Op == Spread {
				for i := range len(v.fields) {
					if f := v.field("#" + strconv.Itoa(i)); f != nil {
						c.args, c.nodes = append(c.args, f), append(c.nodes, x)
					}
				}
				if len(v.labels) > 0 || v.field("[]") != nil {
					c.args, c.nodes = append(c.args, element(v)), append(c.nodes, x)
				}
				continue
			}
			c.args, c.nodes = append(c.args, v), append(c.nodes, x)
		}
	}
	if c.recv.fn != nil && n.Name == "" { // a function in a variable
		return r.apply(c.recv.fn, c.args...)
	}
	if len(n.X) == 0 || n.X[0] == nil {
		if v := e.get(n.Name); v != nil && v.fn != nil {
			return r.apply(v.fn, c.args...)
		}
	}
	fns := r.code.Callees(e.fn.Path, n.Line, n.Col)
	if len(fns) == 0 {
		if f := r.dialect.callee(r, c); f != nil {
			fns = []*Func{f}
		}
	}
	if len(fns) == 0 {
		return r.dialect.call(r, c)
	}
	pass := func(v *value) *value { return stepped(v, c.at, 0) }
	args := make([]*value, 0, len(c.args))
	for i, a := range c.args {
		if i < len(c.nodes) && c.nodes[i].Op == Entry {
			continue
		}
		args = append(args, pass(a))
	}
	for k, v := range named {
		named[k] = pass(v)
	}
	this := pass(c.recv)
	if n.Op == Make {
		this = &value{class: n.Name}
		if r.record(n.Name) {
			this.row = n.Name
		}
	}
	var out []*value
	for _, f := range fns[:min(len(fns), maxImpls)] {
		if n.Op != Make && f.Class != "" && this.class == "" && !this.request && len(this.all()) == 0 {
			// Of $this in a class nothing is known but the class.
			this = union(this, &value{class: f.Class})
		}
		out = append(out, r.invoke(f, this, args, named))
	}
	if n.Op == Make {
		return this
	}
	return union(out...)
}

// stepped is a value that has passed a place. One without labels stays the same, so that
// a function can change what it is given.
func stepped(v *value, at Pos, depth int) *value {
	if v == nil || depth > maxNested || len(v.all()) == 0 {
		return v
	}
	out := *v
	out.labels = make([]label, len(v.labels))
	for i, l := range v.labels {
		out.labels[i] = l.step(at)
	}
	out.fields = nil
	for k, f := range v.fields {
		out.set(k, stepped(f, at, depth+1))
	}
	return &out
}

// template is a text with a function before it. That of a library for SQL gives the
// values along with the statement.
func (r *run) template(n *Node, e *env) *value {
	var vals []*value
	for _, x := range n.X {
		vals = append(vals, r.eval(x, e))
	}
	what := effects(n.Text)
	if what == "" && !sqlTag.MatchString(n.Name) {
		return &value{}
	}
	if what == "" {
		what = unknownSQL
	}
	for _, v := range vals {
		if v.statement == "" {
			r.emit(v, r.pos(e, n), false, what)
		}
	}
	return &value{statement: what}
}

// note remembers that something looks at a value.
func (r *run) note(v *value, at Pos, text string, weak bool) {
	for _, l := range v.labels {
		x := noted{label{part: l.part, name: l.name}, Check{at, text, weak}}
		if !slices.ContainsFunc(r.checks, func(o noted) bool { return o.part == x.part && o.name == x.name && o.Check == x.Check }) {
			r.checks = append(r.checks, x)
		}
	}
}

var (
	sqlTag      = regexp.MustCompile(`(?i)^(sql|\$queryRaw|\$executeRaw)$`)
	sqlFragment = regexp.MustCompile(`(?i)\b(where|order by|group by|having|limit|set|values|and|join)\b[^%]*%s`)
)

const unknownSQL = "runs SQL"

// effects says what a statement does, "" for a text that is none.
func effects(text string) string {
	if !codeindex.IsSQL(text) {
		return ""
	}
	does := codeindex.SQLEffects(text)
	if len(does) == 0 {
		return unknownSQL
	}
	return strings.Join(does[:min(len(does), 2)], ", ")
}

// statement handles a call that hands a text to a database, and values with it. Unless it
// is sure, the text must look like SQL.
func (r *run) statement(c *call, text *value, values []*value, sure bool) (*value, bool) {
	what := effects(text.text)
	if what == "" {
		if !sure && !sqlFragment.MatchString(text.text) {
			return nil, false
		}
		what = unknownSQL
	}
	r.emit(text, c.at, true, what)
	for _, v := range values {
		r.emit(v, c.at, false, what)
	}
	return &value{statement: what}, true
}

// emit ends the ways of all that is in a value.
func (r *run) emit(v *value, at Pos, text bool, what string) {
	for _, l := range v.all() {
		l = l.step(at)
		if k := r.kinds[l.part+":"+l.name]; k != "" && l.kind == "" {
			l.kind = k
		}
		key := l.name + "\x00" + strconv.FormatBool(text) + "\x00" + at.Path + ":" + strconv.Itoa(at.Off)
		if r.seen[key] {
			continue
		}
		r.seen[key] = true
		f := Flow{Name: l.name, Kind: l.kind, SQL: what, Text: text, Ruled: r.ruled, InPath: l.inPath, Steps: l.steps}
		for _, c := range r.checks {
			if c.about(l) && !slices.Contains(f.Checks, c.Check) {
				f.Checks = append(f.Checks, c.Check)
			}
		}
		r.flows = append(r.flows, f)
	}
}

// fresh is a value just read from the request.
func fresh(part, name string, at Pos) *value {
	return &value{labels: []label{{part: part, name: name, steps: []Pos{at}}}}
}
