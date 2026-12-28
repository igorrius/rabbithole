// Package syntax reads single files of languages that have a tree-sitter grammar:
// what they declare, what is typical of a function, and whole pieces of code around
// a place. It knows what is written, not what a name stands for.
//
// A language is described by the names of the nodes of its grammar; the code that
// reads them is the same for all.
package syntax

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/inputs"
	"github.com/igorrius/rabbithole/internal/lang"
)

const (
	// MaxSize of a file. What is larger has not been written by hand.
	MaxSize      = 1 << 20
	parseTimeout = 3 * time.Second
	maxHead      = 300 // bytes of a signature
)

var errTooLarge = errors.New("the file is too large to be analyzed")

// Grammar says how to read the files of a language.
type Grammar struct {
	id string
	// load returns the grammar for a file; some languages have several.
	load func(path string) *ts.Language

	decls map[string]rule
	// through are nodes whose children are looked at for more declarations.
	through set
	// wrappers hold one declaration together with what belongs to it, such as "export".
	wrappers set
	// leading nodes stand before a declaration and belong to it, like a comment.
	leading set
	// members are accesses such as a.b: the field with the part before the name, and
	// the one with the name.
	members map[string][2]string
	// calls are nodes that call something, and the field with what is called; "" where
	// that is the first part and has no field.
	calls map[string]string
	// branches are nodes that make code run or not; and, or are counted everywhere.
	branches set
	// test reports whether a declaration is a test although its file is none.
	test func(v *view, lead []*ts.Node) bool
	// suites and tests are functions called in test files with a name and a function:
	// describe("orders", () => { it("saves", () => {}) }).
	suites, tests set
	// effect tells what a call does outside of the program, as "kind text"; see
	// analyzer.Effect.
	effect func(f *facter, call *ts.Node) (string, bool)
	// testNames begin the names of functions that are tests in test files, as in pytest.
	testNames []string
	// entry tells of a function that something outside of the code runs, by its node, its name
	// and what stands before it: EntryTest, EntryMain or "".
	entry func(v *view, n *ts.Node, lead []*ts.Node, name string) string
	// hooks run a function with effects, which may return a function that undoes them;
	// starts are calls in it that need that.
	hooks, starts set
	// promises lists what callers of a function rely on, see codeindex.Contract.
	promises func(r *reader, name string, fn, body *ts.Node) []codeindex.Fact
	// outside reports whether something that is not in the code may use a declaration, by
	// its path, its name and its text. Without it nothing is said of unused ones.
	outside func(path, name, text string) bool
	// inner reports whether a method can be used within its class only, by its text and
	// that of the class.
	inner func(text, class string) bool
	// exports reports whether other packages may use a declaration if this one is a library
	// that is published, by its text.
	exports func(text string) bool
	// parts splits a file whose places say what the code in them is for.
	parts func(v *view) Parts
	// protection reads what protects the functions of a file, see Protection.
	protection func(v *view, path, as string) []*gone.Function
	// given reads a call where it may name parameters, see Given.
	given func(v *view, call *ts.Node) Given
	// typed: a compiler has to accept the code, so what is async is used as such.
	typed bool
	// marks finds places in a file that a reviewer easily overlooks, see Findings.
	marks func(v *view, path string) []Finding
	// lower turns a node into the form in which values are followed, see Code.
	lower func(l *lowerer, n *ts.Node) *inputs.Node
	// found keeps what a node declares for that, and takes reads a function.
	found func(l *lowerer, n *ts.Node)
	takes func(l *lowerer, n *ts.Node) *inputs.Func
}

// rule says what a node declares.
type rule struct {
	kind analyzer.Kind // KindFunc becomes KindMethod within a type
	// name is the field with the name, "name" if empty; "-" means the node only gives
	// its name to what is in it.
	name string
	// typed is the field with the type that stands before the name.
	typed string
	// holds: there are more declarations in its body.
	holds bool
	// each is the type of the children that are the declarations, such as the
	// variables of "const a = 1, b = 2".
	each string
	// value is the field that makes a variable a function if it holds one.
	value string
	// only: nothing but functions is worth a declaration of its own.
	only bool
}

// What a grammar can say of a function by itself.
const (
	EntryTest = "test"
	EntryMain = "main"
)

type set map[string]bool

func of(list ...string) set {
	s := set{}
	for _, x := range list {
		s[x] = true
	}
	return s
}

var grammars = map[string]*Grammar{}

func register(g *Grammar) { grammars[g.id] = g }

// For returns the grammar for a file.
func For(path string) (*Grammar, bool) {
	l, _ := lang.Of(path)
	g, ok := grammars[l.ID]
	return g, ok
}

// view is a parsed file.
type view struct {
	g    *Grammar
	lang *ts.Language
	src  []byte
	root *ts.Node
}

// parsers are reused, because a new one costs more than a small file. A parser
// serves one file at a time.
var parsers sync.Map // *ts.Language to *sync.Pool

func (g *Grammar) parse(path string, src []byte, use func(*view)) (err error) {
	if len(src) > MaxSize {
		return errTooLarge
	}
	// A bug of a grammar must not take the program down.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the parser crashed: %v", r)
		}
	}()
	l := g.load(path)
	pool, _ := parsers.LoadOrStore(l, &sync.Pool{New: func() any {
		p := ts.NewParser(l)
		p.SetTimeoutMicros(uint64(parseTimeout.Microseconds()))
		return p
	}})
	p := pool.(*sync.Pool).Get().(*ts.Parser)
	tree, err := p.Parse(src)
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	pool.(*sync.Pool).Put(p)
	defer tree.Release()
	use(&view{g: g, lang: l, src: src, root: tree.RootNode()})
	return nil
}

func (v *view) kind(n *ts.Node) string { return n.Type(v.lang) }
func (v *view) text(n *ts.Node) string { return string(v.src[n.StartByte():n.EndByte()]) }

func (v *view) field(n *ts.Node, name string) *ts.Node {
	if n == nil || name == "" {
		return nil
	}
	return n.ChildByFieldName(name, v.lang)
}

// named returns the children that are more than punctuation. Child(i) counts from
// the first one each time, which takes long for a node with thousands.
func named(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	out := make([]*ts.Node, 0, n.NamedChildCount())
	for _, c := range n.Children() {
		if c != nil && c.IsNamed() {
			out = append(out, c)
		}
	}
	return out
}

func firstRow(n *ts.Node) int { return int(n.StartPoint().Row) }

// lastRow is the row of the last character: a comment may include the line break.
func lastRow(n *ts.Node) int {
	end := n.EndPoint()
	if end.Column == 0 && int(end.Row) > firstRow(n) {
		return int(end.Row) - 1
	}
	return int(end.Row)
}

func placeOf(p ts.Point) analyzer.Place {
	return analyzer.Place{Line: int(p.Row) + 1, Col: int(p.Column) + 1}
}

// body returns what a declaration consists of after its head, or nil.
func (v *view) body(n *ts.Node) *ts.Node {
	for _, f := range []string{"body", "accessors"} {
		if b := v.field(n, f); b != nil {
			return b
		}
	}
	return nil
}

func isComment(kind string) bool { return strings.HasSuffix(kind, "comment") }

// oneLine joins a head that is written over several lines.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.NewReplacer("( ", "(", ", )", ")", " )", ")").Replace(s)
	s = strings.TrimRight(s, " ;:{")
	if len(s) > maxHead {
		s = strings.ToValidUTF8(s[:maxHead], "") + "…"
	}
	return s
}

func dirOf(p string) string { return path.Dir(p) }
