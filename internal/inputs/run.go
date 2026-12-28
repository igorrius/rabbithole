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

// declared is a dialect of a language in which fields and classes are declared.
type declared interface {
	// member is a field of a value of which the value itself knows nothing, or nil.
	member(r *run, v *value, name string, at Pos) *value
	// put is told of a field that gets a value; true if that was all to do.
	put(r *run, in *value, name string, v *value, at Pos) bool
	// bare: the names of fields stand alone, without what they belong to.
	bare() bool
}

// Follower follows values through the code of one language.
type Follower struct {
	code    Code
	dialect dialect
	// known is what calls return that nothing of a request is given to. They are the same
	// for all handlers, and most of all calls.
	known map[string]*did
	attrs map[string][]Attr // fields of classes
}

// New returns a follower for a language, or nil for one it does not know.
func New(language string, code Code) *Follower {
	var d dialect
	switch language {
	case "ts":
		d = typescript{}
	case "php":
		d = php{}
	case "py":
		d = python{}
	case "java":
		d = java{}
	case "cs":
		d = csharp{}
	default:
		return nil
	}
	return &Follower{code: code, dialect: d, known: map[string]*did{}, attrs: map[string][]Attr{}}
}

// Knows reports whether values can be followed in a language.
func Knows(language string) bool { return New(language, nil) != nil }

const (
	maxCalls = 4000 // that one handler leads to
	maxStack = 24
	maxImpls = 4 // of one interface, with more nothing is followed
	maxIdle  = 4 // calls within calls that are given nothing of the request
	maxText  = 4000
)

// Follow returns the ways of what the requests for a handler bring. The route is as people
// read it: "GET /orders/{id}". Ruled: something outside of it says what is allowed.
func (f *Follower) Follow(fn *Func, route string, ruled bool) []Flow {
	r := &run{Follower: f, route: route, ruled: ruled, been: map[string]*did{}, seen: map[string]bool{}, globals: map[*Node]*value{}, kinds: map[string]string{}, cut: maxStack}
	r.types, _ = f.dialect.(declared)
	r.this = &value{class: fn.Class}
	args := f.dialect.params(r, fn)
	r.invoke(fn, r.this, args, nil)
	return r.flows
}

// run is one request.
type run struct {
	*Follower
	types   declared // nil for languages where they are not
	route   string
	this    *value // what the handler is a method of
	unsaved []unsaved
	ruled   bool
	flows   []Flow
	checks  []noted
	kinds   map[string]string // that rules leave to a value, by part and name
	been    map[string]*did   // what calls with the same arguments did
	seen    map[string]bool   // flows
	globals map[*Node]*value
	stack   []*Func
	calls   int
	idle    int // calls within calls that are given nothing of the request
	around  int // how often the request was found without being given
	cut     int // the outermost function on the stack that was not run again
	sized   int // fields of what the request brings
}

// unsaved is a field of a record that has been changed, which a later call saves.
type unsaved struct {
	row string
	v   *value
	at  Pos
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
	named map[string]*value
	at    Pos
	// declared is a function it calls of which only the head is written.
	declared *Func
}

// given is an argument by its place, or by its name.
func (c *call) given(i int, names ...string) *value {
	for _, n := range names {
		if v := c.named[n]; v != nil {
			return v
		}
	}
	at := 0
	for j, a := range c.args {
		if j < len(c.nodes) && c.nodes[j].Op == Entry {
			continue
		}
		if at == i {
			return a
		}
		at++
	}
	return &value{}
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

// did is what a function returned, and what it was given, with all it has put into that:
// a constructor returns nothing.
type did struct {
	v, this *value
	args    []*value
}

func (d *did) again(this *value, args []*value) *value {
	if this != nil && d.this != nil {
		back(this, d.this)
	}
	for i, a := range d.args {
		if a != nil && i < len(args) && args[i] != nil {
			back(args[i], a)
		}
	}
	return d.v
}

func (d *did) plain() bool {
	return d.v.plain(0) && d.this.plain(0) && !slices.ContainsFunc(d.args, func(v *value) bool { return !v.plain(0) })
}

func (d *did) copy() *did {
	out := &did{v: d.v.copy(0), this: d.this.copy(0)}
	for _, a := range d.args {
		out.args = append(out.args, a.copy(0))
	}
	return out
}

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
	// A setter does its work each time.
	sets := r.types != nil && r.types.bare() && property(fn.Name, "set", "with") != ""
	i := slices.Index(r.stack, fn)
	if i >= 0 {
		r.cut = min(r.cut, i)
	}
	if d, ok := r.been[key.String()]; ok && !sets {
		return d.again(this, args)
	}
	plain := this.plain(0) && !slices.ContainsFunc(args, func(v *value) bool { return !v.plain(0) })
	for _, v := range named {
		plain = plain && v.plain(0)
	}
	if plain {
		if d, ok := r.known[key.String()]; ok {
			return d.copy().again(this, args)
		}
		if r.idle >= maxIdle && r.types != nil && r.types.bare() {
			// What it returns is known well enough by its type.
			return &value{class: fn.Returns}
		}
		r.idle++
		defer func() { r.idle-- }()
	} else {
		idle := r.idle
		r.idle = 0
		defer func() { r.idle = idle }()
	}
	r.calls++
	if r.calls > maxCalls || len(r.stack) >= maxStack {
		r.cut = -1
		return &value{}
	}
	if i >= 0 {
		return &value{}
	}
	r.been[key.String()] = &did{v: &value{}}
	e := &env{vars: map[string]*value{"this": this}, fn: fn, out: &[]*value{}}
	around, cut, flows, checks, unsaved := r.around, r.cut, len(r.flows), len(r.checks), len(r.unsaved)
	r.cut = maxStack
	v := r.body(fn, e, args, named)
	d := &did{v, this, args}
	r.been[key.String()] = d
	if plain && r.around == around && r.cut >= len(r.stack) && len(r.flows) == flows && len(r.checks) == checks && len(r.unsaved) == unsaved && d.plain() {
		r.known[key.String()] = d.copy()
	}
	r.cut = min(r.cut, cut)
	return v
}

// apply runs a function written in place, which sees the variables around it.
func (r *run) apply(c *closure, args ...*value) *value {
	r.calls++
	if c == nil {
		return &value{}
	}
	if r.calls > maxCalls || len(r.stack) >= maxStack {
		r.cut = -1
		return &value{}
	}
	if i := slices.Index(r.stack, c.fn); i >= 0 {
		r.cut = min(r.cut, i)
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
			args = args[:min(i, len(args))]
		case p.Keys:
			v = others(fn, named)
		case i < len(args):
			v = args[i]
		case p.Target.Op == Var && named[p.Target.Name] != nil:
			v = named[p.Target.Name]
		case p.Target.Op == Var && named["**"] != nil:
			v = r.field(named["**"], p.Target.Name, Pos{fn.Path, p.Target.Line, p.Target.Off})
		case p.Default != nil:
			v = r.eval(p.Default, e)
		default:
			v = &value{}
		}
		if v == nil {
			v = &value{}
		}
		r.typed(v, p.Type)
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
	if len(r.unsaved) > 0 && r.types != nil && r.types.bare() && r.transaction(fn) {
		for _, u := range r.unsaved {
			r.emit(u.v, u.at, false, "writes "+u.row)
		}
		r.unsaved = nil
	}
	return union(*e.out...)
}

// transaction reports whether what has changed in records is saved at the end of a function.
func (r *run) transaction(fn *Func) bool {
	if marked(fn.Marks, "Transactional") != nil {
		return true
	}
	t := r.code.Type(fn.Class)
	return t != nil && marked(t.Marks, "Transactional") != nil
}

// others are the arguments given by names that no parameter has.
func others(fn *Func, named map[string]*value) *value {
	out := &value{}
	for k, v := range named {
		switch {
		case k == "**":
			for _, l := range v.labels {
				out.add(l)
			}
			for n, f := range v.fields {
				out.set(n, f)
			}
		case !slices.ContainsFunc(fn.Params, func(p Param) bool { return p.Target.Name == k }):
			out.set(k, v)
		}
	}
	return out
}

// typed notes the declared type of a value that has none yet.
func (r *run) typed(v *value, name string) {
	if r.types != nil && v.class == "" && name != "" && !v.request && v.table == "" && v.statement == "" && v.text == "" && v.fn == nil {
		v.class = name
	}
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
		return &value{class: n.Name, static: true}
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
		return r.compare(n, e)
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
	case Each:
		return r.each(n, e)
	case With:
		v := r.eval(n.X[0], e)
		more := r.eval(n.X[1], e)
		out := *v
		out.fields = maps.Clone(v.fields)
		out.labels = slices.Clip(v.labels)
		for _, l := range more.labels {
			out.add(l)
		}
		for _, k := range more.keys() {
			if r.types == nil || !r.types.put(r, &out, k, more.fields[k], r.pos(e, n)) {
				out.set(k, more.fields[k])
			}
		}
		return &out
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
		// What several conditions of a query compare is one of its parts.
		var parts []*value
		for _, x := range n.X {
			if v := r.eval(x, e); v.column {
				parts = append(parts, v)
			}
		}
		if len(parts) > 0 {
			return union(parts...)
		}
	}
	return &value{}
}

// compare notes that values are looked at, unless it is the database that will do it.
func (r *run) compare(n *Node, e *env) *value {
	list := make([]*value, 0, len(n.X))
	column := false
	for _, x := range n.X {
		v := r.eval(x, e)
		list = append(list, v)
		column = column || v.column
	}
	if column {
		out := &value{column: true}
		for _, v := range list {
			for _, l := range v.all() {
				out.add(l)
			}
		}
		return out
	}
	for _, v := range list {
		r.note(v, r.pos(e, n), n.Text, n.Weak)
	}
	return &value{}
}

// each makes a list from another one, with variables of its own.
func (r *run) each(n *Node, e *env) *value {
	in := &env{vars: map[string]*value{}, up: e, fn: e.fn, out: e.out}
	over := element(r.eval(n.X[0], e))
	r.declare(n.X[1], in)
	r.assign(n.X[1], over, in)
	r.eval(n.X[2], in)
	v := r.eval(n.X[3], in)
	if n.X[3].Op == Each {
		return v
	}
	out := &value{}
	out.put(v)
	return out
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
		if n.Kind == "class" && v.class != "" { // cls of Python
			return &value{class: v.class, static: true}
		}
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
	if r.types != nil && r.types.bare() {
		if this := e.get("this"); this != nil {
			if v := this.field(n.Name); v != nil {
				return v
			}
			if v := r.types.member(r, this, n.Name, r.pos(e, n)); v != nil {
				return v
			}
			if len(this.labels) > 0 {
				return r.field(this, n.Name, r.pos(e, n))
			}
		}
	}
	if v := r.dialect.variable(n.Name, r.pos(e, n)); v != nil {
		r.around++
		return v
	}
	if r.types != nil && IsClass(n.Name) {
		return &value{class: n.Name, static: true}
	}
	return &value{}
}

// IsClass reports whether a name is written like that of a class.
func IsClass(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z' && (len(name) == 1 || strings.ToUpper(name) != name)
}

// constant is that of a class.
func (r *run) constant(class, name string, at Pos) *value {
	g := r.code.Global(at.Path, class+"::"+name)
	if g == nil {
		return nil
	}
	v, ok := r.globals[g]
	if !ok {
		r.globals[g] = &value{}
		v = r.eval(g, &env{vars: map[string]*value{}, fn: &Func{Path: at.Path, Class: class}, out: &[]*value{}})
		r.globals[g] = v
	}
	return v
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
	if v.table != "" && v.static && len(list) == 0 {
		return &value{class: v.table, row: v.table, loaded: true}
	}
	if v.loaded && len(list) == 0 {
		return &value{row: v.row, loaded: true}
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
		if name == "data" || name == "value" || name == "output" || name == "validated_data" || name == "cleaned_data" {
			return &value{labels: v.labels, fields: v.fields}
		}
		if r.types != nil {
			if x := r.types.member(r, v, name, at); x != nil {
				return x
			}
		}
		return &value{}
	}
	if x := v.field(name); x != nil {
		return x
	}
	if r.types != nil {
		if x := r.types.member(r, v, name, at); x != nil {
			return x
		}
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
		if v == nil && r.types != nil {
			return r.eval(n, e)
		}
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
			x := r.field(in, name, r.pos(e, n))
			if r.types != nil && (x.class != "" || x.table != "" || x.statement != "" || x.loaded) {
				return x
			}
			v = &value{labels: x.labels}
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
		if to.New {
			r.typed(v, to.Text)
			e.vars[to.Name] = v
			return
		}
		if this := e.get("this"); r.types != nil && r.types.bare() && this != nil && e.get(to.Name) == nil { // a field
			if !r.types.put(r, this, to.Name, v, r.pos(e, to)) {
				this.set(to.Name, v)
			}
			return
		}
		e.set(to.Name, v)
	case Field:
		if in := r.place(to.X[0], e); !in.request && (r.types == nil || !r.types.put(r, in, to.Name, v, r.pos(e, to))) {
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
	} else if this := e.get("this"); r.types != nil && r.types.bare() && n.Op == Call && this != nil {
		c.recv = this
	}
	var named map[string]*value
	if len(n.X) > 0 {
		for _, x := range n.X[1:] {
			v := r.eval(x, e)
			if x.Op == Var && x.New { // out var n
				v = &value{}
				e.vars[x.Name] = v
			}
			if x.Op == Entry { // name: value
				if named == nil {
					named = map[string]*value{}
				}
				named[x.Name] = v
			}
			if x.Op == Spread && x.Name == "**" {
				if named == nil {
					named = map[string]*value{}
				}
				named["**"] = v
				c.args, c.nodes = append(c.args, v), append(c.nodes, &Node{Op: Entry, Name: "**"})
				continue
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
	c.named = maps.Clone(named)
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
	if r.types != nil {
		// What a library writes for an interface is not in the code.
		fns = slices.DeleteFunc(slices.Clone(fns), func(f *Func) bool {
			if f.Body == nil && c.declared == nil {
				c.declared = f
			}
			return f.Body == nil
		})
	}
	if len(fns) == 0 {
		return r.dialect.call(r, c)
	}
	if n.Op != Make && kinds(fns) > maxImpls {
		// Which one it is, as in a bus of commands, is not known, and all others would
		// be wrong. What the others are made from is what the call names.
		if fns = r.named(c.recv.class, fns); len(fns) == 0 {
			return &value{}
		}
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
		this := this
		if r.types != nil && n.Op != Make && f.Class != "" && (!this.static || this.class == "" || r.types.bare()) && !this.request && len(this.all()) == 0 && len(this.fields) == 0 && !r.extends(this.class, f.Class) {
			this = &value{class: f.Class} // what is declared may be an interface
		}
		if n.Op != Make && f.Class != "" && this.class == "" && !this.request && len(this.all()) == 0 {
			// Of $this in a class nothing is known but the class.
			this = union(this, &value{class: f.Class})
		}
		args := args
		if f.Extends && (!c.recv.static || c.recv.table != "") {
			args = append([]*value{pass(c.recv)}, args...)
		}
		out = append(out, r.invoke(f, this, args, named))
	}
	if n.Op == Make {
		return this
	}
	if r.types != nil {
		back(c.recv, this)
		i := 0
		for j, a := range c.args {
			if j < len(c.nodes) && c.nodes[j].Op == Entry {
				continue
			}
			back(a, args[i])
			i++
		}
	}
	return union(out...)
}

// named returns the method of a class, or the one that all others replace.
func (r *run) named(class string, fns []*Func) []*Func {
	for range 6 {
		if class == "" {
			break
		}
		if i := slices.IndexFunc(fns, func(f *Func) bool { return f.Class == class }); i >= 0 {
			return fns[i : i+1]
		}
		class, _ = r.code.Parent(class)
	}
	for i, f := range fns {
		if f.Class != "" && !slices.ContainsFunc(fns, func(o *Func) bool { return !r.extends(o.Class, f.Class) }) {
			return fns[i : i+1]
		}
	}
	return nil
}

// kinds counts the classes functions are of.
func kinds(fns []*Func) int {
	seen := map[string]bool{}
	for _, f := range fns {
		seen[f.Path+"#"+f.Class] = true
	}
	return len(seen)
}

// back gives a value what a function has put into its copy.
func back(v, passed *value) {
	if v == passed || v.request {
		return
	}
	for k, f := range passed.fields {
		if v.field(k) == nil {
			v.set(k, f)
		}
	}
	if v.grows && len(passed.text) > len(v.text) {
		v.text = passed.text
		for _, l := range passed.labels {
			v.add(l)
		}
	}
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
