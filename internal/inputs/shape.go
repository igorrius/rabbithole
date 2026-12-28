package inputs

import (
	"slices"
	"strings"
)

// What a request brings for a parameter whose type is a class of the repository.

const (
	maxShape = 4   // classes within classes
	maxSent  = 400 // fields of all that a request brings
)

// rules is what a language says with a type and with what stands around a field.
type rules struct {
	// kinds are types of values that cannot be any text.
	kinds map[string]string
	// text are types of values that can.
	text map[string]bool
	// judge tells what a mark allows; ok is false if it is about something else.
	judge func(m *Node) (weak, ok bool)
	// open: only fields that others can set are filled.
	open bool
}

// kind of a type, "" for one of any text.
func (s rules) kind(r *run, typ string) string {
	typ = strings.TrimPrefix(typ, "[]")
	if k := s.kinds[typ]; k != "" {
		return k
	}
	if s.text[typ] {
		return ""
	}
	if t := r.code.Type(typ); t != nil && t.Enum {
		return KindChoice
	}
	return ""
}

// simple reports whether a value of a type is one piece of text or less.
func (s rules) simple(r *run, typ string) bool {
	return typ == "" || s.text[strings.TrimPrefix(typ, "[]")] || s.kind(r, typ) != ""
}

// sent is what a request brings for a type; nil if the type is none that is sent, such as
// that of a service.
func (r *run) sent(s rules, part, name, typ string, at Pos, depth int) *value {
	one := strings.TrimPrefix(typ, "[]")
	if s.simple(r, typ) || one == "map" {
		v := fresh(part, name, at)
		v.labels[0].kind = s.kind(r, typ)
		return v
	}
	fields := r.fields(one)
	if s.open {
		fields = slices.DeleteFunc(slices.Clone(fields), func(f Attr) bool { return !f.Open })
	}
	if len(fields) == 0 {
		return nil
	}
	if r.sized += len(fields); depth > maxShape || r.sized > maxSent {
		return fresh(part, name, at)
	}
	v := &value{class: one}
	for _, f := range fields {
		full := join(name, f.Name)
		x := r.sent(s, part, full, f.Type, at, depth+1)
		if x == nil {
			x = fresh(part, full, at)
		}
		r.judged(s, part, full, f)
		v.set(f.Name, x)
	}
	if one != typ {
		list := &value{}
		list.put(v)
		return list
	}
	return v
}

// judged notes what stands above a field.
func (r *run) judged(s rules, part, name string, f Attr) {
	t := &value{labels: []label{{part: part, name: name}}}
	for _, m := range f.Marks {
		if weak, ok := s.judge(m); ok {
			r.note(t, Pos{f.Path, m.Line, m.Off}, either(m.Text, f.Text), weak)
		}
	}
}

// fields of a class and of those it is made from.
func (r *run) fields(class string) []Attr {
	out, ok := r.attrs[class]
	if !ok {
		out = r.declaredIn(class)
		r.attrs[class] = out
	}
	return out
}

func (r *run) declaredIn(class string) []Attr {
	var out []Attr
	for range 5 {
		t := r.code.Type(class)
		if t == nil {
			break
		}
		for _, f := range t.Fields {
			if !slices.ContainsFunc(out, func(o Attr) bool { return o.Name == f.Name }) {
				out = append(out, f)
			}
		}
		up, ok := r.code.Parent(class)
		if !ok || up == class {
			break
		}
		class = up
	}
	return out
}

// field of a class by its name.
func (r *run) attr(class, name string) (Attr, bool) {
	list := r.fields(class)
	if i := slices.IndexFunc(list, func(f Attr) bool { return f.Name == name }); i >= 0 {
		return list[i], true
	}
	return Attr{}, false
}

// made is an object of a class whose constructor is not written: the arguments are its
// fields, by their places or by their names.
func (r *run) made(c *call, class string) *value {
	v := &value{class: class}
	fields := r.fields(class)
	at := 0
	for i, a := range c.args {
		if i < len(c.nodes) && c.nodes[i].Op == Entry {
			continue
		}
		if at < len(fields) {
			v.set(fields[at].Name, a)
		}
		at++
	}
	for k, a := range c.named {
		if k == "**" {
			for _, l := range a.labels {
				v.add(l)
			}
			for n, f := range a.fields {
				v.set(n, f)
			}
			continue
		}
		v.set(k, a)
	}
	return v
}

// copied is an object with the fields of another one, as far as its class has them.
func (r *run) copied(from *value, class string) *value {
	out := &value{class: class}
	fields := r.fields(class)
	has := func(name string) bool {
		return len(fields) == 0 || slices.ContainsFunc(fields, func(f Attr) bool { return strings.EqualFold(f.Name, name) })
	}
	for _, k := range from.keys() {
		if has(k) {
			out.set(k, from.fields[k])
		}
	}
	for _, l := range from.labels {
		out.add(l)
	}
	return out
}

// append puts more to the end of a text.
func (v *value) append(more *value) {
	if more.text != "" || more.whole {
		v.text += more.text
	} else {
		v.text += "%s"
	}
	if len(v.text) > maxText {
		v.text = v.text[:maxText]
	}
	for _, l := range more.all() {
		v.add(l)
	}
}

// save ends the ways of what has been put into records that were read.
func (r *run) save(at Pos) {
	list := r.unsaved
	r.unsaved = nil
	for _, u := range list {
		r.emit(u.v, at, false, "writes "+u.row)
	}
}

// store writes a record. Others it is linked to are written with it, each to its own table.
func (r *run) store(v *value, at Pos, table string) {
	list := []*value{v}
	for i := 0; i < len(list) && i <= maxShape; i++ {
		own := unlinked(list[i], &list, 0)
		if i > 0 {
			table = list[i].row
		}
		r.emit(own, at, false, "writes "+table)
	}
}

// unlinked is a record without what is in the records it is linked to.
func unlinked(v *value, linked *[]*value, depth int) *value {
	if v == nil || depth > maxNested {
		return v
	}
	out := *v
	out.fields = nil
	for k, f := range v.fields {
		if f != nil && f.row != "" && len(f.fields) > 0 {
			if !f.loaded && !slices.Contains(*linked, f) {
				*linked = append(*linked, f)
			}
			continue
		}
		out.set(k, unlinked(f, linked, depth+1))
	}
	return &out
}

// change remembers a new value for a field of a record.
func (r *run) change(in *value, name string, v *value, at Pos) {
	if in.loaded && in.row != "" && len(v.all()) > 0 {
		r.unsaved = append(r.unsaved, unsaved{in.row, stepped(v, at, 0), at})
	}
	in.set(name, v)
}

// inRoute reports whether a name is a part of the address, and what stands with it, as in
// "/orders/<int:id>" and "/orders/{id:int}".
func (r *run) inRoute(name string) (note string, ok bool) {
	for _, open := range []string{"{", "<"} {
		for _, p := range strings.Split(r.route, open)[1:] {
			p, _, _ = strings.Cut(p, map[string]string{"{": "}", "<": ">"}[open])
			a, b, _ := strings.Cut(strings.Trim(p, "*?"), ":")
			switch {
			case strings.EqualFold(strings.Trim(a, "*? "), name):
				return b, true
			case strings.EqualFold(strings.TrimSpace(b), name):
				return a, true
			}
		}
	}
	return "", false
}

// inPath marks a value as a part of the address.
func inPath(v *value) *value {
	for i := range v.labels {
		v.labels[i].inPath = true
	}
	return v
}

// argument of a mark: the one with a name, or the first without; "" if it is no text.
func argument(m *Node, names ...string) string {
	for i, x := range m.X {
		if x == nil {
			continue
		}
		if x.Op == Entry && len(x.X) > 0 && slices.Contains(names, x.Name) {
			x = x.X[0]
		} else if x.Op == Entry || i > 1 {
			continue
		}
		if x != nil && x.Op == Const {
			return x.Text
		}
	}
	return ""
}

// marked finds a mark by its name.
func marked(list []*Node, names ...string) *Node {
	for _, m := range list {
		if slices.Contains(names, m.Name) {
			return m
		}
	}
	return nil
}

// parsed is what a class makes of a value: its fields, of the types they have.
func (r *run) parsed(s rules, from *value, class string, at Pos) *value {
	fields := r.fields(class)
	if len(fields) == 0 {
		return from
	}
	out := &value{class: class}
	for _, f := range fields {
		x := from.field(f.Name)
		if x == nil {
			if len(from.labels) == 0 {
				continue
			}
			x = r.field(&value{labels: from.labels}, f.Name, at)
		}
		if k := s.kind(r, f.Type); k != "" {
			x = x.only(k)
		}
		for _, l := range x.labels {
			r.judged(s, l.part, l.name, f)
		}
		out.set(f.Name, x)
	}
	return out
}
