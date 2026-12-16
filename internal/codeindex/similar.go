package codeindex

import (
	"cmp"
	"hash/fnv"
	"maps"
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

// Features collects what is typical of a function.
type Features struct {
	set   map[uint32]bool
	shape []string
}

// Add notes something the function has. Kinds "literal" and "op" are details: two
// functions that share rare ones may have a part in common.
func (f *Features) Add(kind, text string) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(kind + ":" + text))
	n := h.Sum32() & 0xffffff // 24 bits are enough and pack better
	if kind == "literal" || kind == "op" {
		n |= detail
	}
	if f.set == nil {
		f.set = map[uint32]bool{}
	}
	f.set[n] = true
}

// Shape notes the next piece of the structure, such as "if" or "call".
func (f *Features) Shape(token string) { f.shape = append(f.shape, token) }

// Sorted returns the features, or nil for a function too short to be compared.
func (f *Features) Sorted() []uint32 {
	for i := 0; i+run <= len(f.shape); i++ {
		f.Add("shape", strings.Join(f.shape[i:i+run], " "))
	}
	if len(f.set) < minFeatures {
		return nil
	}
	out := slices.Sorted(maps.Keys(f.set))
	return out[:min(len(out), maxFeatures)] // the same choice for all functions, so they stay comparable
}

// Words splits parseHTTPHeader into parse, http, header.
func Words(name string) []string {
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
	holders map[uint32][]*Decl // by feature
	weight  map[uint32]float64 // rare features weigh more
	total   map[*Decl]float64
}

func (ix *Index) likeness() *likeness {
	ix.likeOnce.Do(func() {
		l := &likeness{holders: map[uint32][]*Decl{}, weight: map[uint32]float64{}, total: map[*Decl]float64{}}
		n := 0
		for _, d := range ix.Decls.Syms {
			if d.Sym.Test || len(d.Features) == 0 {
				continue
			}
			n++
			for _, f := range d.Features {
				l.holders[f] = append(l.holders[f], d)
			}
		}
		for f, ds := range l.holders {
			l.weight[f] = math.Log(1 + float64(n)/float64(len(ds)))
		}
		for _, d := range ix.Decls.Syms {
			for _, f := range d.Features {
				l.total[d] += l.weight[f]
			}
		}
		ix.like = l
	})
	return ix.like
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
func (ix *Index) Similar(id analyzer.SymbolID, limit int) []analyzer.Similar {
	d := ix.Decls.Syms[id]
	if d == nil || d.Sym.Test || len(d.Features) == 0 {
		return nil
	}
	l := ix.likeness()
	shared, details := map[*Decl]float64{}, map[*Decl]int{}
	for _, f := range d.Features {
		for _, other := range l.holders[f] {
			shared[other] += l.weight[f]
			if f&detail != 0 && len(l.holders[f]) <= detailHolds {
				details[other]++
			}
		}
	}
	related := map[analyzer.SymbolID]bool{id: true} // a wrapper is like what it wraps
	for _, e := range ix.Out[id] {
		related[e.To] = true
	}
	for _, e := range ix.In[id] {
		related[e.From] = true
	}
	var out []analyzer.Similar
	for other, w := range shared {
		if related[other.Sym.ID] {
			continue
		}
		score := w / math.Sqrt(l.total[d]*l.total[other])
		if sameMethod(d.Sym, other.Sym) && score < sameMethodScore {
			continue // implementations of one interface are alike by design
		}
		if score >= minScore || (score >= detailScore && details[other] >= minDetails) {
			out = append(out, analyzer.Similar{Symbol: other.Sym, Score: math.Round(score*100) / 100})
		}
	}
	slices.SortFunc(out, func(x, y analyzer.Similar) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.Symbol.ID, y.Symbol.ID))
	})
	return out[:min(len(out), limit)]
}
