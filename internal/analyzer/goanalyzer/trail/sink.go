package trail

import (
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var (
	sqlPackage  = regexp.MustCompile(`(^database/sql$|jmoiron/sqlx|/pgx|lib/pq|go-sql-driver|uptrace/bun|gorm\.io/gorm$)`)
	builder     = regexp.MustCompile(`(squirrel|gorm\.io/gorm$|uptrace/bun|doug-martin/goqu)`)
	asksSQL     = regexp.MustCompile(`^(Must|Named)?(Exec|Query|QueryRow|Prepare|Prepared?Named|Queue|Raw|Get|Select)x?(Context)?x?$`)
	plainSQL    = regexp.MustCompile(`^(Must|Named)?(Exec|Query|QueryRow|Prepare|Queue|Raw)x?(Context)?x?$`)
	builderText = regexp.MustCompile(`^(Where|Or|Not|Having|OrderBy|Order|OrderExpr|Joins?|LeftJoin|InnerJoin|Raw|Select|Columns?|ColumnExpr|From|Table|TableExpr|Group|GroupBy|Suffix|Prefix|Expr)$`)
	gormStores  = regexp.MustCompile(`^(Create|CreateInBatches|Save|Update|Updates|UpdateColumns?|FirstOrCreate|Delete|Find|First|Take|Last|Where|Assign|Attrs)$`)
	queryName   = regexp.MustCompile(`(?i)^(query|sql|stmt|statement|q)$`)
)

// sink is a call that hands SQL to a database. text and values are arguments of it.
type sink struct {
	text   ssa.Value
	values []ssa.Value
	what   string
}

// arguments are those of a call without the receiver, and the parameters they are for.
func arguments(c *ssa.CallCommon) ([]ssa.Value, *types.Tuple) {
	sig := c.Signature()
	args := c.Args
	if !c.IsInvoke() && sig.Recv() != nil && len(args) > 0 {
		args = args[1:]
	}
	if len(args) != sig.Params().Len() {
		return nil, sig.Params()
	}
	return args, sig.Params()
}

// called names the function of a call, also one that only an interface declares.
func called(c *ssa.CallCommon) *types.Func {
	if c.IsInvoke() {
		return c.Method
	}
	if f := c.StaticCallee(); f != nil {
		if o, ok := f.Object().(*types.Func); ok {
			return o
		}
	}
	return nil
}

func isText(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// sinkOf recognizes calls of libraries, and those of the same shape: what a team
// puts around a library looks like it. own is a function whose body is known.
func (t *tracer) sinkOf(c *ssa.CallCommon, own bool) *sink {
	fn := called(c)
	if fn == nil {
		return nil
	}
	pkg := ""
	if fn.Pkg() != nil {
		pkg = fn.Pkg().Path()
	}
	name := fn.Name()
	args, params := arguments(c)
	if args == nil {
		return nil
	}
	if sqlPackage.MatchString(pkg) && recvName(fn) == "Stmt" && plainSQL.MatchString(name) {
		return &sink{values: args}
	}
	if strings.Contains(pkg, "/pgx") && name == "CopyFrom" && len(args) == 4 {
		return &sink{values: args[3:]}
	}
	if builder.MatchString(pkg) && !own {
		if builderText.MatchString(name) && len(args) > 0 {
			if v := unwrap(args[0]); isText(v.Type()) {
				s := &sink{text: v, what: t.sqlOf(v)}
				if strings.Contains(pkg, "gorm") {
					s.values = args[1:]
				}
				return s
			}
		}
		if strings.Contains(pkg, "gorm") && gormStores.MatchString(name) {
			verb := "reads"
			switch name {
			case "Create", "CreateInBatches", "Save", "Update", "Updates", "UpdateColumn", "UpdateColumns", "FirstOrCreate", "Delete":
				verb = "writes"
			}
			_, model := "", ""
			if len(args) > 0 {
				_, model = named(unwrap(args[0]).Type())
			}
			if model == "" {
				return &sink{values: args}
			}
			return &sink{values: args, what: verb + " " + model}
		}
		return nil
	}
	if !asksSQL.MatchString(name) {
		return nil
	}
	at, sure := -1, false
	for i := range params.Len() {
		if p := params.At(i); isText(p.Type()) {
			if queryName.MatchString(p.Name()) {
				at, sure = i, true
				break
			}
			if at < 0 {
				at = i
			}
		}
	}
	if at < 0 {
		return nil
	}
	what := t.sqlOf(args[at])
	switch {
	case sqlPackage.MatchString(pkg) && !own:
	case what != "" && what != unknownSQL:
	case sure && plainSQL.MatchString(name) && params.Len() > at+1:
	default:
		return nil
	}
	return &sink{text: args[at], values: args[at+1:], what: what}
}

func recvName(fn *types.Func) string {
	r := fn.Signature().Recv()
	if r == nil {
		return ""
	}
	_, n := named(r.Type())
	return n
}

// unwrap finds what has been put into an interface.
func unwrap(v ssa.Value) ssa.Value {
	for {
		switch x := v.(type) {
		case *ssa.MakeInterface:
			v = x.X
		case *ssa.ChangeInterface:
			v = x.X
		case *ssa.ChangeType:
			v = x.X
		default:
			return v
		}
	}
}

func constText(v ssa.Value) (string, bool) {
	c, ok := unwrap(v).(*ssa.Const)
	if !ok || c.Value == nil || c.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(c.Value), true
}

const unknownSQL = "runs SQL"

// sqlOf says what a statement does, as far as its constant parts tell.
func (t *tracer) sqlOf(v ssa.Value) string {
	var parts []string
	seen := map[ssa.Value]bool{}
	var walk func(v ssa.Value, depth int)
	walk = func(v ssa.Value, depth int) {
		if v == nil || depth > 12 || seen[v] {
			return
		}
		seen[v] = true
		if s, ok := constText(v); ok {
			parts = append(parts, s)
			return
		}
		switch x := unwrap(v).(type) {
		case *ssa.BinOp:
			walk(x.X, depth+1)
			walk(x.Y, depth+1)
		case *ssa.Phi:
			for _, e := range x.Edges {
				walk(e, depth+1)
			}
		case *ssa.UnOp:
			if g, ok := x.X.(*ssa.Global); ok {
				if s, ok := t.globals[g]; ok {
					parts = append(parts, s)
				}
				return
			}
			walk(x.X, depth+1)
		case *ssa.Alloc:
			for _, r := range *x.Referrers() {
				if s, ok := r.(*ssa.Store); ok && s.Addr == x {
					walk(s.Val, depth+1)
				}
				if c, ok := r.(ssa.CallInstruction); ok { // strings.Builder
					for _, a := range c.Common().Args {
						walk(a, depth+1)
					}
				}
			}
		case *ssa.Call:
			if f := called(x.Common()); f != nil && f.Pkg() != nil && (f.Pkg().Path() == "fmt" || f.Pkg().Path() == "strings") {
				for _, a := range x.Common().Args {
					walk(a, depth+1)
				}
			}
		}
	}
	walk(v, 0)
	for _, p := range parts {
		if does := codeindex.SQLEffects(p); len(does) > 0 {
			return strings.Join(does[:min(len(does), 2)], ", ")
		}
	}
	return unknownSQL
}

// globalTexts are strings that variables of packages begin with.
func globalTexts(prog *ssa.Program) map[*ssa.Global]string {
	out := map[*ssa.Global]string{}
	for _, p := range prog.AllPackages() {
		init := p.Func("init")
		if init == nil {
			continue
		}
		for _, b := range init.Blocks {
			for _, i := range b.Instrs {
				if s, ok := i.(*ssa.Store); ok {
					if g, ok := s.Addr.(*ssa.Global); ok {
						if v, ok := constText(s.Val); ok {
							out[g] = v
						}
					}
				}
			}
		}
	}
	return out
}

func positioned(p token.Pos, or ssa.Instruction) token.Pos {
	if p != token.NoPos || or == nil {
		return p
	}
	return or.Pos()
}
