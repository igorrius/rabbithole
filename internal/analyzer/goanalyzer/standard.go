package goanalyzer

import (
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// known is an interface of the standard library that types often implement. Its
// methods are compared by name and types, so the code needs not import its package.
type known struct {
	name    string
	methods []string // name(params)(results), types with their package paths
	show    string   // for people
}

var knownInterfaces = []known{
	{"error", []string{"Error()(string)"}, "Error() string"},
	{"fmt.Stringer", []string{"String()(string)"}, "String() string"},
	{"io.Reader", []string{"Read([]byte)(int,error)"}, "Read(p []byte) (n int, err error)"},
	{"io.Writer", []string{"Write([]byte)(int,error)"}, "Write(p []byte) (n int, err error)"},
	{"io.Closer", []string{"Close()(error)"}, "Close() error"},
	{"io.Seeker", []string{"Seek(int64,int)(int64,error)"}, "Seek(offset int64, whence int) (int64, error)"},
	{"sort.Interface", []string{"Len()(int)", "Less(int,int)(bool)", "Swap(int,int)()"}, "Len() int\nLess(i, j int) bool\nSwap(i, j int)"},
	{"heap.Interface", []string{"Len()(int)", "Less(int,int)(bool)", "Swap(int,int)()", "Push(any)()", "Pop()(any)"}, "sort.Interface\nPush(x any)\nPop() any"},
	{"json.Marshaler", []string{"MarshalJSON()([]byte,error)"}, "MarshalJSON() ([]byte, error)"},
	{"json.Unmarshaler", []string{"UnmarshalJSON([]byte)(error)"}, "UnmarshalJSON([]byte) error"},
	{"encoding.TextMarshaler", []string{"MarshalText()([]byte,error)"}, "MarshalText() (text []byte, err error)"},
	{"encoding.TextUnmarshaler", []string{"UnmarshalText([]byte)(error)"}, "UnmarshalText(text []byte) error"},
	{"http.Handler", []string{"ServeHTTP(net/http.ResponseWriter,*net/http.Request)()"}, "ServeHTTP(http.ResponseWriter, *http.Request)"},
	{"sql.Scanner", []string{"Scan(any)(error)"}, "Scan(src any) error"},
	{"driver.Valuer", []string{"Value()(database/sql/driver.Value,error)"}, "Value() (driver.Value, error)"},
	{"flag.Value", []string{"String()(string)", "Set(string)(error)"}, "String() string\nSet(string) error"},
	{"slog.LogValuer", []string{"LogValue()(log/slog.Value)"}, "LogValue() slog.Value"},
	{"context.Context", []string{"Deadline()(time.Time,bool)", "Done()(<-chan struct{})", "Err()(error)", "Value(any)(any)"}, "Deadline() (time.Time, bool)\nDone() <-chan struct{}\nErr() error\nValue(key any) any"},
}

// noteStandard notes the interfaces of knownInterfaces that the types of the
// repository implement, themselves or through a pointer.
func (a *Analyzer) noteStandard(loads [][]*packages.Package) {
	done := map[*codeindex.Decl]bool{}
	for _, pkgs := range loads {
		for _, p := range pkgs {
			if p.Types == nil {
				continue
			}
			scope := p.Types.Scope()
			for _, n := range scope.Names() {
				tn, ok := scope.Lookup(n).(*types.TypeName)
				if !ok || tn.IsAlias() || types.IsInterface(tn.Type()) {
					continue
				}
				d := a.declOf(p.Fset, tn)
				if d == nil || done[d] {
					continue
				}
				done[d] = true
				have := methodKeys(tn)
				for _, k := range knownInterfaces {
					if all(k.methods, have) {
						d.Facts = append(d.Facts, codeindex.Fact{Kind: codeindex.FactStandard, Text: k.name + "\n" + k.show})
					}
				}
			}
		}
	}
}

func all(want []string, have map[string]bool) bool {
	for _, m := range want {
		if !have[m] {
			return false
		}
	}
	return true
}

// methodKeys returns the methods of a type and of a pointer to it, in the form of known.methods.
func methodKeys(tn *types.TypeName) map[string]bool {
	out := map[string]bool{}
	ms := types.NewMethodSet(types.NewPointer(tn.Type()))
	for sel := range ms.Methods() {
		sig, ok := sel.Type().(*types.Signature)
		if !ok {
			continue
		}
		out[sel.Obj().Name()+tupleKey(sig.Params(), sig.Variadic())+tupleKey(sig.Results(), false)] = true
	}
	return out
}

func tupleKey(t *types.Tuple, variadic bool) string {
	var s []string
	for i := range t.Len() {
		s = append(s, typeKey(t.At(i).Type()))
	}
	if variadic && len(s) > 0 {
		s[len(s)-1] = "..." + s[len(s)-1]
	}
	return "(" + strings.Join(s, ",") + ")"
}

func typeKey(t types.Type) string {
	if i, ok := types.Unalias(t).(*types.Interface); ok && i.Empty() {
		return "any"
	}
	return types.TypeString(types.Unalias(t), nil)
}
