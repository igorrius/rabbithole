package goanalyzer

import (
	"go/ast"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// Sensitive subjects a function deals with, in words for people.
const (
	touchMoney    = "money"
	touchAccess   = "access rights"
	touchData     = "stored data"
	touchCrypto   = "cryptography"
	touchPrograms = "other programs"
	touchFiles    = "deleting files"
)

// subjects are words in names, and what they are about.
var subjects = map[string]string{}

func init() {
	for subject, list := range map[string]string{
		touchMoney:  "price prices payment payments pay amount refund refunds invoice invoices balance money billing charge discount tax payout",
		touchAccess: "auth authenticate authorize authorization login logout password passwords permission permissions token tokens session sessions role roles acl oauth credential credentials secret secrets",
	} {
		for _, w := range strings.Fields(list) {
			subjects[w] = subject
		}
	}
}

var writesData = regexp.MustCompile(`(?i)^\s*(insert\s+(or\s+\w+\s+)?into|update\s+\S+\s+set|delete\s+from|alter\s+table|drop\s+(table|index|column)|truncate\s)`)

// importNames maps the names a file uses to the packages they stand for.
func importNames(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = p
	}
	return out
}

// touches lists the sensitive subjects of a function by its names, the packages it
// uses and its SQL.
func (b *declBuilder) touches(d *ast.FuncDecl) []string {
	found := map[string]bool{}
	named := codeindex.Words(d.Name.Name)
	named = append(named, codeindex.Words(path.Base(strings.TrimSuffix(b.pkg, "_test")))...)
	if d.Recv != nil && len(d.Recv.List) > 0 {
		named = append(named, codeindex.Words(recvName(d.Recv.List[0].Type))...)
	}
	for _, p := range d.Type.Params.List {
		for _, n := range p.Names {
			named = append(named, codeindex.Words(n.Name)...)
		}
	}
	for _, w := range named {
		if s := subjects[w]; s != "" {
			found[s] = true
		}
	}
	ast.Inspect(d.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				if s, err := strconv.Unquote(n.Value); err == nil && writesData.MatchString(s) {
					found[touchData] = true
				}
			}
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			if !ok {
				break
			}
			switch p := b.imports[x.Name]; {
			case p == "os/exec":
				found[touchPrograms] = true
			case p == "os" && strings.HasPrefix(n.Sel.Name, "Remove"):
				found[touchFiles] = true
			case slices.Contains([]string{"crypto/aes", "crypto/cipher", "crypto/rsa", "crypto/ecdsa", "crypto/ed25519", "crypto/hmac", "crypto/tls"}, p), strings.HasPrefix(p, "golang.org/x/crypto/"):
				found[touchCrypto] = true
			case strings.HasPrefix(p, "github.com/golang-jwt/"):
				found[touchAccess] = true
			}
		}
		return true
	})
	var out []string
	for _, s := range []string{touchMoney, touchAccess, touchData, touchCrypto, touchPrograms, touchFiles} {
		if found[s] {
			out = append(out, s)
		}
	}
	return out
}
