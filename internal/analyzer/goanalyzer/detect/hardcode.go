package detect

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/hardcoded"
)

var hardcodeDetector = Detector{codeindex.HardcodedKind, findHardcoded}

var (
	// settingName are functions whose arguments are default values of settings.
	settingName = regexp.MustCompile(`(?i)default|env|flag|^(Or|String|StringVar|StringP|StringVarP|Duration|DurationVar|DurationVarP|IntVar|IntVarP)$`)
)

func findHardcoded(p *Pass) {
	if p.Test {
		return
	}
	p.secrets()
	for _, d := range p.File.Decls {
		// At package level everything has a name already.
		if f, ok := d.(*ast.FuncDecl); ok && f.Body != nil && !settingName.MatchString(f.Name.Name) {
			p.unnamed(f.Body)
		}
	}
}

// secrets looks everywhere, constants included.
func (p *Pass) secrets() {
	named := func(name string, value ast.Expr) {
		if s, ok := text(value); ok && !p.explained(value) {
			if found := hardcoded.Named(name, s); found != "" {
				p.report(value, found)
			}
		}
	}
	ast.Inspect(p.File, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, v := range n.Values {
				if i < len(n.Names) {
					named(n.Names[i].Name, v)
				}
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, v := range n.Rhs {
					named(lastName(n.Lhs[i]), v)
				}
			}
		case *ast.KeyValueExpr:
			key, ok := text(n.Key)
			if !ok {
				key = lastName(n.Key)
			}
			named(key, n.Value)
		case *ast.BasicLit:
			if s, ok := text(n); ok {
				if found := hardcoded.Value(s); found != "" {
					p.report(n, found)
				}
			}
		}
		return true
	})
}

func text(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

func lastName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

// unnamed finds values in the middle of a function that nobody can change or look up.
func (p *Pass) unnamed(body *ast.BlockStmt) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GenDecl:
			return n.Tok != token.CONST
		case *ast.CallExpr:
			if settingName.MatchString(lastName(n.Fun)) {
				return false
			}
			for _, a := range n.Args {
				if b, ok := a.(*ast.BinaryExpr); ok && b.Op == token.MUL && isType(p.Info.TypeOf(b), "time", "Duration") && (number(b.X) > 1 || number(b.Y) > 1) && !p.explained(b) {
					p.report(b, types.ExprString(b)+" has no name: what is it for, and where could one change it?")
				}
			}
		case *ast.BinaryExpr:
			switch n.Op {
			case token.LSS, token.LEQ, token.GTR, token.GEQ:
				p.limit(n, n.X, n.Y)
				p.limit(n, n.Y, n.X)
			}
		case *ast.BasicLit:
			if s, ok := text(n); ok && !p.explained(n) {
				if found := hardcoded.Address(s); found != "" {
					p.report(n, found)
				}
			}
		}
		return true
	})
}

func number(e ast.Expr) int64 {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.INT {
		return 0
	}
	n, _ := strconv.ParseInt(l.Value, 0, 64) //nolint:errcheck // too large a number is not a limit
	return n
}

// LimitText starts what is said about a limit; there are often many in a function.
const LimitText = "The limit "

const smallNumber = 10 // numbers below it explain themselves

// limit finds a comparison with a plain number.
func (p *Pass) limit(whole *ast.BinaryExpr, value, limit ast.Expr) {
	n := number(limit)
	if n < smallNumber || p.explained(whole) {
		return
	}
	if b, ok := ast.Unparen(value).(*ast.BinaryExpr); ok && b.Op == token.REM {
		return // a rule of arithmetic or grammar
	}
	l := limit.(*ast.BasicLit)
	if !strings.HasPrefix(l.Value, "0x") && !characters(p.Info.TypeOf(value)) && !strings.Contains(strings.ToLower(types.ExprString(value)), "status") && !strings.Contains(strings.ToLower(types.ExprString(value)), "code") {
		p.report(whole, LimitText+l.Value+" has no name: what is it for, and where could one change it?")
	}
}

func characters(t types.Type) bool {
	if t == nil {
		return true
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && (b.Kind() == types.Uint8 || b.Kind() == types.Int32)
}
