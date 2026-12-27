package trail

import (
	"go/token"
	"go/types"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// label says which value of a request something is, as far as the function at hand
// knows. In the summary of a function pos is NoPos for what its caller has passed;
// name is then the rest of the name.
type label struct {
	raw  bool // the request itself: nothing has been read from it yet
	pos  token.Pos
	name string // "address.city"; "" for all of it
	// key is 1 + the parameter that holds the name, as in func queryInt(r, name).
	key    int
	kind   string // what else than any text it can be, see kindOf
	tagged bool   // its field has a rule in its tag
	inPath bool   // it is a part of the address, so it names what the request is about
}

// Kinds of values that cannot be any text.
const (
	kindNumber = "number"
	kindBool   = "yes or no"
	kindDate   = "date"
	kindID     = "UUID"
	kindQuoted = "quoted"
)

const maxDepth = 4 // of paths and names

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
	within := func(a, b string) bool { return a == "" || a == b || strings.HasPrefix(b, a+".") }
	return l.pos == o.pos && l.key == o.key && (within(l.name, o.name) || within(o.name, l.name))
}

// A path leads from a variable through fields. Pointers and elements are looked
// through: "Name|name|\x00Address|address|\x00".
const sep = "\x00"

func segment(name, shown string, tagged bool) string {
	s := name + "|" + shown + "|"
	if tagged {
		s += "t"
	}
	return s + sep
}

func segments(path string) []string {
	if path == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(path, sep), sep)
}

func shorten(path string) string {
	s := segments(path)
	if len(s) <= maxDepth {
		return path
	}
	return strings.Join(s[:maxDepth], sep) + sep
}

var nameTags = []string{"json", "form", "query", "param", "uri", "path", "header", "schema"}

// fieldSegment names a field as the one who sends the request does.
func fieldSegment(t types.Type, i int) string {
	st, ok := deref(t).Underlying().(*types.Struct)
	if !ok || i >= st.NumFields() {
		return segment("?", "", false)
	}
	f, tag := st.Field(i), reflect.StructTag(st.Tag(i))
	shown := ""
	for _, k := range nameTags {
		if v, _, _ := strings.Cut(tag.Get(k), ","); v != "" && v != "-" {
			shown = v
			break
		}
	}
	if shown == "" && !f.Embedded() && (f.Name() != "Msg" || !isNamed(t, "connectrpc.com/connect", "Request")) {
		shown = lowerFirst(f.Name())
	}
	rule := func(k string) bool {
		v := strings.TrimSuffix(strings.TrimPrefix(tag.Get(k), "omitempty"), ",")
		return v != "" && v != "-"
	}
	return segment(f.Name(), shown, rule("validate") || rule("binding"))
}

func lowerFirst(s string) string {
	if strings.ToUpper(s) == s {
		return strings.ToLower(s)
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// serverSide are fields of a request that say nothing a client could choose freely.
var serverSide = regexp.MustCompile(`^(Method|Proto|ProtoMajor|ProtoMinor|ContentLength|RemoteAddr|TLS|Pattern|Response|Close|Cancel)$`)

// follow says what the fields of rest make of a value. t is the type at the end.
func (l label) follow(rest string, t types.Type, at token.Pos) (label, bool) {
	for _, s := range segments(rest) {
		p := strings.Split(s, "|")
		if l.raw {
			if serverSide.MatchString(p[0]) {
				return l, false
			}
			l.name = lowerFirst(p[1])
			continue
		}
		l.name = join(l.name, p[1])
		l.tagged = l.tagged || p[2] != ""
	}
	if l.raw {
		if !leaf(t) {
			l.name = ""
			return l, true
		}
		if at == token.NoPos {
			return l, false
		}
		l.raw, l.pos = false, at
	}
	if k := kindOf(t); k != "" {
		l.kind = k
	}
	return l, true
}

// inCaller turns a label of a summary into one of the function that calls. at is the
// place of the call, nameOf tells constants among its arguments.
func (l label) inCaller(of label, at token.Pos, nameOf func(int) (string, int)) label {
	if l.raw {
		return of
	}
	if l.pos != token.NoPos {
		l.pos = at
		if l.key > 0 {
			var s string
			s, l.key = nameOf(l.key - 1)
			l.name = join(s, l.name)
		}
		return l
	}
	of.name = join(of.name, l.name)
	if l.kind != "" {
		of.kind = l.kind
	}
	of.tagged = of.tagged || l.tagged
	return of
}

func deref(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return types.Unalias(t)
}

func named(t types.Type) (pkg, name string) {
	n, ok := types.Unalias(deref(t)).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return "", ""
	}
	return n.Obj().Pkg().Path(), n.Obj().Name()
}

func isNamed(t types.Type, pkg, name string) bool {
	p, n := named(t)
	return p == pkg && n == name
}

// kindOf says what a type leaves of the choice, "" if it can hold any text.
func kindOf(t types.Type) string {
	if t == nil {
		return ""
	}
	t = deref(t)
	pkg, name := named(t)
	switch {
	case pkg == "time" && (name == "Time" || name == "Duration"):
		return kindDate
	case name == "UUID" || name == "ULID" || name == "ObjectID":
		return kindID
	case pkg == "math/big" || name == "Decimal":
		return kindNumber
	case strings.HasPrefix(name, "NullInt") || name == "NullFloat64":
		return kindNumber
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return kindBool
		case u.Info()&types.IsNumeric != 0:
			return kindNumber
		}
	case *types.Slice:
		if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Byte {
			return "" // text as well
		}
		return kindOf(u.Elem())
	}
	return ""
}

// leaf reports whether a type holds a value and no more than that.
func leaf(t types.Type) bool {
	switch u := deref(t).Underlying().(type) {
	case *types.Basic:
		return true
	case *types.Slice:
		return leaf(u.Elem())
	}
	return false
}

var errorType = types.Universe.Lookup("error").Type()

// silent are types through which nothing is followed: a context carries what the
// server has put there.
func silent(t types.Type) bool {
	return t == nil || types.Identical(t, errorType) || isNamed(t, "context", "Context") || isNamed(t, "net/http", "ResponseWriter")
}
