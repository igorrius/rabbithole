package moved

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// versions commits two sets of files and compares them as the server does.
func versions(t *testing.T, before, after map[string]string) Versions {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	var shas []string
	for _, files := range []map[string]string{before, after} {
		git("rm", "-rqf", "--ignore-unmatch", ".")
		for p, text := range files {
			p = filepath.Join(dir, p)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "-qm", "x")
		shas = append(shas, git("rev-parse", "HEAD"))
	}
	r, err := gitx.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := r.Diff(t.Context(), shas[0], shas[1])
	if err != nil {
		t.Fatal(err)
	}
	delta, err := diffparse.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	read := func(files map[string]string) func(string) *File {
		return func(p string) *File {
			src, ok := files[p]
			if !ok {
				return nil
			}
			f := &File{Lines: strings.Split(src, "\n")}
			if lang.Go.Has(p) {
				f.Decls = goanalyzer.New("").Outline(p, []byte(src))
			} else if g, ok := syntax.For(p); ok {
				f.Decls = g.Outline(p, []byte(src))
			}
			return f
		}
	}
	return Versions{Delta: delta, Old: read(before), New: read(after)}
}

const (
	total = `// Total adds up what the lines cost.
func Total(lines []Line) int {
	sum := 0
	for _, l := range lines {
		sum += l.Price * l.Count
	}
	return sum
}
`
	other = `
func Names(lines []Line) (out []string) {
	for _, l := range lines {
		out = append(out, l.Name)
	}
	return out
}

func Empty(lines []Line) bool {
	return len(lines) == 0
}

func First(lines []Line) Line {
	return lines[0]
}
`
)

// near is almost total: what a copy looks like that was changed a little.
const near = `// Taxes adds up the taxes of the lines.
func Taxes(lines []Line) int {
	sum := 0
	for _, l := range lines {
		sum += l.Tax * l.Count
	}
	return sum
}
`

func TestFind(t *testing.T) {
	const line = "		sum += l.Price * l.Count"
	was := "package shop\n\n" + total + other
	method := "func (c Cart) Total() int {\n\tsum := 0\n\tfor _, l := range c.Lines {\n\t\tsum += l.Price * l.Count\n\t}\n\treturn sum\n}\n"
	sum := strings.ReplaceAll(total, "Total", "Sum")
	for name, c := range map[string]struct {
		before, after map[string]string
		line          string // commented in a.go or a.ts
		want          string // "path same moved, was name: text of the line"
	}{
		"to another file":                   {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\nimport \"fmt\"\n\n" + total}, line, "sum.go same moved: " + line},
		"to a file that was there":          {map[string]string{"a.go": was, "z/b.go": "package z\n\nfunc B() {}\n"}, map[string]string{"a.go": "package shop\n" + other, "z/b.go": "package z\n\nfunc B() {}\n\n" + total}, line, "z/b.go same moved: " + line},
		"the file is gone":                  {map[string]string{"a.go": was}, map[string]string{"x.go": "package shop\n\nvar x, y, z = 1, 2, 3\n\n" + total}, line, "x.go same moved: " + line},
		"within the file":                   {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other + "\n" + total}, line, "a.go same: " + line},
		"the line has changed":              {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\n" + strings.Replace(total, "l.Price * l.Count", "l.Cost()", 1)}, line, "sum.go moved: \t\tsum += l.Cost()"},
		"the line was deleted":              {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\n" + strings.Replace(total, line+"\n", "", 1)}, line, "sum.go moved: \t}"},
		"it stays, the line has changed":    {map[string]string{"a.go": was}, map[string]string{"a.go": strings.Replace(was, "l.Price * l.Count", "l.Cost()", 1)}, line, "a.go: \t\tsum += l.Cost()"},
		"now within a condition":            {map[string]string{"a.go": was}, map[string]string{"a.go": strings.Replace(was, line, "\t\tif l.Count > 0 {\n\t"+line+"\n\t\t}", 1)}, line, "a.go: \t\tif l.Count > 0 {"},
		"deleted":                           {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"another function of the name":      {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "tax/tax.go": "package tax\n\nfunc Total(rate float64) float64 {\n\treturn rate * 2\n}\n"}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"two copies":                        {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "x/x.go": "package x\n\n" + total, "y/y.go": "package y\n\n" + total}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"copied, the first one stays":       {map[string]string{"a.go": was}, map[string]string{"a.go": strings.Replace(was, "l.Price * l.Count", "l.Cost()", 1), "x/x.go": "package x\n\n" + total}, line, "a.go: \t\tsum += l.Cost()"},
		"became a method":                   {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "cart.go": "package shop\n\n" + method}, line, "cart.go same moved: " + line},
		"its comment":                       {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\n" + total}, "// Total adds up what the lines cost.", "sum.go same moved: // Total adds up what the lines cost."},
		"outside of declarations":           {map[string]string{"a.go": was}, map[string]string{"a.go": "package store\n" + other, "sum.go": "package shop\n\n" + total}, "package shop", "a.go: package store"},
		"renamed":                           {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n\n" + sum + other}, line, "a.go same, was Total: " + line},
		"renamed, the line with the name":   {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n\n" + sum + other}, "func Total(lines []Line) int {", "a.go, was Total: func Sum(lines []Line) int {"},
		"renamed and moved within the file": {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other + "\n" + sum}, line, "a.go same, was Total: " + line},
		"renamed and moved to another file": {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\n" + sum}, line, "sum.go same moved, was Total: " + line},
		"renamed, the file is gone":         {map[string]string{"a.go": was}, map[string]string{"x.go": "package shop\n\nvar x, y, z = 1, 2, 3\n\n" + sum}, line, "x.go same moved, was Total: " + line},
		"renamed, moved, the line changed":  {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "sum.go": "package shop\n\n" + strings.Replace(sum, "l.Price * l.Count", "l.Cost()", 1)}, line, "sum.go moved, was Total: \t\tsum += l.Cost()"},
		"renamed, it calls itself": {
			map[string]string{"a.go": "package a\n\nfunc Depth(n *Node) int {\n\tif n == nil {\n\t\treturn 0\n\t}\n\treturn 1 + max(Depth(n.L), Depth(n.R))\n}\n"},
			map[string]string{"b.go": "package a\n\nvar a, b, c = 1, 2, 3\n\nfunc Height(n *Node) int {\n\tif n == nil {\n\t\treturn 0\n\t}\n\treturn 1 + max(Height(n.L), Height(n.R))\n}\n"},
			"\treturn 1 + max(Depth(n.L), Depth(n.R))", "b.go moved, was Depth: \treturn 1 + max(Height(n.L), Height(n.R))",
		},
		"a renamed type": {
			map[string]string{"a.go": "package a\n\ntype Cart struct {\n\tID    int\n\tLines []Line\n\tOwner string\n}\n" + other},
			map[string]string{"a.go": "package a\n" + other, "b.go": "package a\n\ntype Basket struct {\n\tID    int\n\tLines []Line\n\tOwner string\n}\n"},
			"\tOwner string", "b.go same moved, was Cart: \tOwner string",
		},
		"renamed, two copies":                      {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "x/x.go": "package x\n\n" + sum, "y/y.go": "package y\n\n" + strings.ReplaceAll(total, "Total", "All")}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"deleted, a similar one was renamed":       {map[string]string{"a.go": was, "t.go": "package shop\n\n" + near}, map[string]string{"a.go": "package shop\n" + other, "t.go": "package shop\n\n" + strings.ReplaceAll(near, "Taxes", "Duties")}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"deleted, a similar one was moved":         {map[string]string{"a.go": was, "t.go": "package shop\n\n" + near}, map[string]string{"a.go": "package shop\n" + other, "u.go": "package shop\n\nvar x, y, z = 1, 2, 3\n\n" + near}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"deleted, a new one is alike only in form": {map[string]string{"a.go": was}, map[string]string{"a.go": "package shop\n" + other, "b.go": "package shop\n\nfunc Longest(names []string) int {\n\tsum := 0\n\tfor _, n := range names {\n\t\tsum = max(sum, len(n))\n\t}\n\treturn sum\n}\n"}, line, "a.go: func Names(lines []Line) (out []string) {"},
		"alike in what every function here has": {
			map[string]string{"a.go": "package a\n\nfunc write(t *T, title string) Entry {\n\tt.Helper()\n\tgot, err := put(title)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\treturn got\n}\n\nfunc open(t *T) Store {\n\tt.Helper()\n\tgot, err := store()\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\treturn got\n}\n"},
			map[string]string{"a.go": "package a\n\nfunc open(t *T) Store {\n\tt.Helper()\n\tgot, err := store()\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\treturn got\n}\n", "b.go": "package a\n\nfunc apply(t *T, ops ...Op) Applied {\n\tt.Helper()\n\tgot, err := run(ops)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\treturn got\n}\n"},
			"\tgot, err := put(title)", "a.go: func open(t *T) Store {",
		},
		"too short to be known again": {
			map[string]string{"a.go": "package a\n\nfunc (c Cart) Kind() string {\n\treturn c.kind\n}\n" + other},
			map[string]string{"a.go": "package a\n" + other, "b.go": "package a\n\nfunc (c Card) Type() string {\n\treturn c.kind\n}\n"},
			"\treturn c.kind", "a.go: func Names(lines []Line) (out []string) {",
		},
		"out of a class": {
			map[string]string{"a.ts": "export class Cart {\n  total(lines: Line[]) {\n    let sum = 0;\n    for (const l of lines) sum += l.price;\n    return sum;\n  }\n\n  first() {\n    return this.lines[0];\n  }\n\n  names() {\n    return this.lines.map((l) => l.name);\n  }\n}\n"},
			map[string]string{"a.ts": "export class Cart {\n  first() {\n    return this.lines[0];\n  }\n\n  names() {\n    return this.lines.map((l) => l.name);\n  }\n}\n", "sum.ts": "export function total(lines: Line[]) {\n  let sum = 0;\n  for (const l of lines) sum += l.price;\n  return sum;\n}\n"},
			"    for (const l of lines) sum += l.price;", "sum.ts same moved:   for (const l of lines) sum += l.price;",
		},
	} {
		t.Run(name, func(t *testing.T) {
			from := "a.go"
			if _, ok := c.before[from]; !ok {
				from = "a.ts"
			}
			at := slices.Index(strings.Split(c.before[from], "\n"), c.line) + 1
			if at == 0 {
				t.Fatal("no such line")
			}
			p := versions(t, c.before, c.after).Find(from, at)
			got := p.Path
			if p.Same {
				got += " same"
			}
			if p.Moved {
				got += " moved"
			}
			if p.Was != "" {
				got += ", was " + p.Was
			}
			if lines := strings.Split(c.after[p.Path], "\n"); p.Line >= 1 && p.Line <= len(lines) {
				got += ": " + lines[p.Line-1]
			}
			if got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// git keeps a brace or a return where it was and calls everything around it new.
func TestALineGitHasTakenForAnother(t *testing.T) {
	before := "package a\n\nfunc One() error {\n\tif err := one(); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	after := "package a\n\nfunc Two() error {\n\tif err := two(); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	p := versions(t, map[string]string{"a.go": before}, map[string]string{"a.go": after, "b/b.go": "package b\n\n" + before[len("package a\n\n"):]}).Find("a.go", 5)
	if (p != Place{Path: "b/b.go", Line: 5, Same: true, Moved: true}) {
		t.Errorf("%+v", p)
	}
}
