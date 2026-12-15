package goanalyzer

import (
	"cmp"
	"go/ast"
	"go/token"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Functions that do the same are found by what they have in common and others do
// not: called methods, literals, types, words of the name, and short runs of the
// structure. Names of variables do not count. Rare features weigh more.

const (
	maxFeatures = 150
	minFeatures = 9 // shorter functions are all alike
	run         = 4 // nodes in a piece of structure
	minScore    = 0.35

	// A part of a function may repeat another one. Then the whole is not alike, but
	// they share details that hardly any other code has, such as /100 and %100.
	minDetails  = 2
	detailHolds = 3 // functions with the detail, at most
	detailScore = 0.1

	detail = 1 << 24 // marks a feature as a detail
)

type featureSet []uint32 // sorted

// features describes a function by its syntax.
func features(d *ast.FuncDecl) featureSet {
	if d.Body == nil {
		return nil
	}
	set := map[uint32]bool{}
	add := func(kind, text string) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(kind + ":" + text))
		f := h.Sum32() & 0xffffff // 24 bits are enough and pack better
		if kind == "literal" || kind == "op" {
			f |= detail
		}
		set[f] = true
	}
	for _, w := range words(d.Name.Name) {
		add("name", w)
	}
	for _, l := range []*ast.FieldList{d.Type.Params, d.Type.Results} {
		if l != nil {
			for _, f := range l.List {
				add("type", typeText(f.Type))
			}
		}
	}
	var shape []string
	ast.Inspect(d.Body, func(n ast.Node) bool {
		token := ""
		switch n := n.(type) {
		case nil:
			return false
		case *ast.SelectorExpr:
			add("uses", n.Sel.Name)
			token = "." + n.Sel.Name
		case *ast.CallExpr:
			token = "call"
			if id, ok := n.Fun.(*ast.Ident); ok {
				add("calls", id.Name)
			}
		case *ast.BasicLit:
			token = n.Kind.String()
			if len(n.Value) > 1 { // 0 and 1 say nothing
				add("literal", n.Value)
			}
		case *ast.BinaryExpr:
			token = n.Op.String()
			if l, ok := n.Y.(*ast.BasicLit); ok {
				add("op", n.Op.String()+l.Value)
			}
		case *ast.AssignStmt:
			token = n.Tok.String()
		case *ast.UnaryExpr:
			token = "u" + n.Op.String()
		case *ast.CompositeLit:
			token = "lit"
			if n.Type != nil {
				add("makes", typeText(n.Type))
			}
		case *ast.IfStmt:
			token = "if"
		case *ast.ForStmt, *ast.RangeStmt:
			token = "for"
		case *ast.SwitchStmt, *ast.TypeSwitchStmt:
			token = "switch"
		case *ast.ReturnStmt:
			token = "return"
		case *ast.IndexExpr, *ast.SliceExpr:
			token = "index"
		case *ast.FuncLit:
			token = "func"
		case *ast.DeferStmt:
			token = "defer"
		case *ast.GoStmt:
			token = "go"
		}
		if token != "" {
			shape = append(shape, token)
		}
		return true
	})
	for i := 0; i+run <= len(shape); i++ {
		add("shape", strings.Join(shape[i:i+run], " "))
	}
	if len(set) < minFeatures {
		return nil
	}
	out := make(featureSet, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	slices.Sort(out)
	if len(out) > maxFeatures { // the same choice for all functions, so they stay comparable
		out = out[:maxFeatures]
	}
	return out
}

func typeText(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + typeText(t.X)
	case *ast.SelectorExpr:
		return typeText(t.X) + "." + t.Sel.Name
	case *ast.ArrayType:
		return "[]" + typeText(t.Elt)
	case *ast.Ellipsis:
		return "[]" + typeText(t.Elt)
	case *ast.MapType:
		return "map[" + typeText(t.Key) + "]" + typeText(t.Value)
	case *ast.FuncType:
		return "func"
	case *ast.InterfaceType:
		return "interface"
	}
	return token.ILLEGAL.String()
}

// words splits parseHTTPHeader into parse, http, header.
func words(name string) []string {
	var out []string
	r := []rune(name)
	start := 0
	for i := 1; i <= len(r); i++ {
		if i == len(r) || r[i] == '_' || (unicode.IsUpper(r[i]) && (unicode.IsLower(r[i-1]) || (i+1 < len(r) && unicode.IsLower(r[i+1])))) {
			if w := strings.ToLower(strings.Trim(string(r[start:i]), "_")); len(w) > 1 {
				out = append(out, w)
			}
			start = i
		}
	}
	return out
}

// likeness compares functions of the whole repository. It is built on first use.
type likeness struct {
	holders map[uint32][]*decl // by feature
	weight  map[uint32]float64 // rare features weigh more
	total   map[*decl]float64
}

func (a *Analyzer) likeness() *likeness {
	a.likeOnce.Do(func() {
		l := &likeness{holders: map[uint32][]*decl{}, weight: map[uint32]float64{}, total: map[*decl]float64{}}
		n := 0
		for _, d := range a.ix.syms {
			if d.sym.Test || len(d.features) == 0 {
				continue
			}
			n++
			for _, f := range d.features {
				l.holders[f] = append(l.holders[f], d)
			}
		}
		for f, ds := range l.holders {
			l.weight[f] = math.Log(1 + float64(n)/float64(len(ds)))
		}
		for _, d := range a.ix.syms {
			for _, f := range d.features {
				l.total[d] += l.weight[f]
			}
		}
		a.like = l
	})
	return a.like
}

// sameMethodScore is what two methods of the same name have to reach.
const sameMethodScore = 0.8

func sameMethod(a, b analyzer.Symbol) bool {
	_, x, isA := strings.Cut(a.Name, ".")
	_, y, isB := strings.Cut(b.Name, ".")
	return isA && isB && x == y
}

// Similar returns functions of the repository that look like they do the same as
// id, the most alike first.
func (a *Analyzer) Similar(id analyzer.SymbolID, limit int) []analyzer.Similar {
	d := a.ix.syms[id]
	if d == nil || d.sym.Test || len(d.features) == 0 {
		return nil
	}
	l := a.likeness()
	shared, details := map[*decl]float64{}, map[*decl]int{}
	for _, f := range d.features {
		for _, other := range l.holders[f] {
			shared[other] += l.weight[f]
			if f&detail != 0 && len(l.holders[f]) <= detailHolds {
				details[other]++
			}
		}
	}
	related := map[analyzer.SymbolID]bool{id: true} // a wrapper is like what it wraps
	for _, e := range a.callees[id] {
		related[e.To] = true
	}
	for _, e := range a.callers[id] {
		related[e.From] = true
	}
	var out []analyzer.Similar
	for other, w := range shared {
		if related[other.sym.ID] {
			continue
		}
		score := w / math.Sqrt(l.total[d]*l.total[other])
		if sameMethod(d.sym, other.sym) && score < sameMethodScore {
			continue // implementations of one interface are alike by design
		}
		if score >= minScore || (score >= detailScore && details[other] >= minDetails) {
			out = append(out, analyzer.Similar{Symbol: other.sym, Score: math.Round(score*100) / 100})
		}
	}
	slices.SortFunc(out, func(x, y analyzer.Similar) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.Symbol.ID, y.Symbol.ID))
	})
	return out[:min(len(out), limit)]
}
