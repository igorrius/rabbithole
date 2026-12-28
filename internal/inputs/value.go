package inputs

import (
	"slices"
	"strconv"
	"strings"
)

// label says which value of a request something is.
type label struct {
	part   string // of the request: "body", "query"
	name   string // "address.city"; "" for all of the part
	kind   string
	inPath bool
	steps  []Pos // never changed, only replaced
}

const (
	maxDepth  = 4 // of names
	maxNested = 6 // values within values
	maxSteps  = 12
)

func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	if strings.Count(a, ".") >= maxDepth-1 {
		return a
	}
	return a + "." + b
}

// about reports whether what is known of one value says something about the other.
func (l label) about(o label) bool {
	if l.name != "" && l.name == o.name {
		return true
	}
	within := func(a, b string) bool { return a == "" || strings.HasPrefix(b, a+".") }
	return l.part == o.part && (l.name == o.name || within(l.name, o.name) || within(o.name, l.name))
}

func (l label) step(p Pos) label {
	if n := len(l.steps); n > 0 && (l.steps[n-1] == p || n >= maxSteps) {
		return l
	}
	l.steps = append(slices.Clip(l.steps), p)
	return l
}

// value is what is known of the value of an expression.
type value struct {
	labels []label
	fields map[string]*value // those that are known; "[]" is any element
	// request: it is the request itself, from which nothing has been read yet.
	request bool
	// text is a constant, or the constant parts of a text with %s between them.
	text  string
	whole bool // text is all of it
	// row is the type of a database record, table where records are put, and statement what a
	// prepared statement does.
	row, table, statement string
	verb                  string // what a builder is about to do with the table
	// result: its field data is what has been checked, as with safeParse of zod.
	result bool
	class  string // it is this type
	fn     *closure
	// static: it is the class itself, not something made from it.
	static bool
	// loaded: the row was read from the database, so what is put into it can be saved.
	loaded bool
	// column: it stands for one of a table, in a condition that the database checks.
	column bool
	grows  bool // it is a text that is put together by calls
}

type closure struct {
	fn  *Func
	env *env
}

func (v *value) field(name string) *value {
	if v.fields == nil {
		return nil
	}
	return v.fields[name]
}

func (v *value) set(name string, x *value) {
	if v.fields == nil {
		v.fields = map[string]*value{}
	}
	v.fields[name] = x
}

// put adds an element.
func (v *value) put(x *value) { v.set("[]", union(v.field("[]"), x)) }

// all lists the labels of a value and of what is in it.
func (v *value) all() []label {
	var out []label
	var walk func(v *value, depth int)
	walk = func(v *value, depth int) {
		if v == nil || depth > maxNested {
			return
		}
		out = append(out, v.labels...)
		for _, k := range v.keys() {
			walk(v.fields[k], depth+1)
		}
	}
	walk(v, 0)
	return out
}

func (v *value) keys() []string {
	out := make([]string, 0, len(v.fields))
	for k := range v.fields {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// only keeps the labels, for what has been made of a value.
func (v *value) only(kind string) *value {
	out := &value{}
	if v == nil {
		return out
	}
	for _, l := range v.all() {
		if kind != "" {
			l.kind = kind
		}
		out.add(l)
	}
	return out
}

func (v *value) add(l label) {
	if !slices.ContainsFunc(v.labels, func(o label) bool {
		return o.part == l.part && o.name == l.name && o.kind == l.kind
	}) {
		v.labels = append(v.labels, l)
	}
}

// union is one of the values. A single one stays the same, so that what is put into it
// later is seen by all who have it.
func union(list ...*value) *value { return unite(0, list...) }

func unite(depth int, list ...*value) *value {
	list = slices.DeleteFunc(slices.Clone(list), func(v *value) bool { return v == nil })
	switch {
	case len(list) == 0:
		return &value{}
	case len(list) == 1, depth > maxNested:
		return list[0]
	case !slices.ContainsFunc(list, func(v *value) bool { return v != list[0] }):
		return list[0]
	}
	out := &value{}
	names := map[string][]*value{}
	for _, v := range list {
		for _, l := range v.labels {
			out.add(l)
		}
		for k, x := range v.fields {
			names[k] = append(names[k], x)
		}
		out.request = out.request || v.request
		out.result = out.result || v.result
		out.loaded = out.loaded || v.loaded
		out.column = out.column || v.column
		out.grows = out.grows || v.grows
		if len(v.text) > len(out.text) {
			out.text = v.text
		}
		pick(&out.row, v.row)
		pick(&out.table, v.table)
		pick(&out.verb, v.verb)
		pick(&out.statement, v.statement)
		pick(&out.class, v.class)
		if out.fn == nil {
			out.fn = v.fn
		}
	}
	for k, vs := range names {
		out.set(k, unite(depth+1, vs...))
	}
	return out
}

func pick(to *string, from string) {
	if *to == "" {
		*to = from
	}
}

// key says all that matters of a value to the function it is given to.
func (v *value) key(b *strings.Builder, depth int) {
	if v == nil || depth > maxNested {
		b.WriteByte('-')
		return
	}
	for _, l := range v.labels {
		b.WriteString(l.part + ":" + l.name + ":" + l.kind + ";")
	}
	for _, s := range []string{v.text, v.row, v.table, v.verb, v.statement, v.class} {
		b.WriteString(s + "\x00")
	}
	if v.request {
		b.WriteByte('R')
	}
	if v.loaded {
		b.WriteByte('L')
	}
	if v.static {
		b.WriteByte('S')
	}
	if v.fn != nil {
		b.WriteString(v.fn.fn.Path + strconv.Itoa(v.fn.fn.Start))
	}
	for _, k := range v.keys() {
		b.WriteString("{" + k)
		v.fields[k].key(b, depth+1)
		b.WriteByte('}')
	}
}

// plain reports whether nothing of a request is in a value, nor a function, which may know
// of one.
func (v *value) plain(depth int) bool {
	if v == nil {
		return true
	}
	if v.request || v.fn != nil || len(v.labels) > 0 || depth > maxNested {
		return false
	}
	for _, f := range v.fields {
		if !f.plain(depth + 1) {
			return false
		}
	}
	return true
}

// copy is a value of its own: what is put into it is not seen by others.
func (v *value) copy(depth int) *value {
	if v == nil || depth > maxNested {
		return v
	}
	out := *v
	out.fields = nil
	for k, f := range v.fields {
		out.set(k, f.copy(depth+1))
	}
	return &out
}

// env holds the variables of a function.
type env struct {
	vars map[string]*value
	up   *env // of a function written in another one
	fn   *Func
	out  *[]*value // what it returns
	// ended: what follows is not reached.
	ended bool
}

func (e *env) get(name string) *value {
	for ; e != nil; e = e.up {
		if v, ok := e.vars[name]; ok {
			return v
		}
	}
	return nil
}

func (e *env) set(name string, v *value) {
	for x := e; x != nil; x = x.up {
		if _, ok := x.vars[name]; ok {
			x.vars[name] = v
			return
		}
	}
	e.vars[name] = v
}
