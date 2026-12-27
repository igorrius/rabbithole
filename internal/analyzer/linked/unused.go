package linked

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// The graph has calls only, and not all of them. That nothing uses a declaration is
// certain when its name is nowhere else, whatever it may mean there.

var (
	identifiers = regexp.MustCompile(`[\pL_$][\pL\pN_$]*`)
	// passesOn is "export * from './orders'": what the file exports is used without its name.
	passesOn = regexp.MustCompile(`export\s*\*[^"'\n]*from\s*["']([^"']+)["']`)
	// besideTests are directories of helpers that are for tests only, and forTests names
	// of functions that are there for them on purpose.
	besideTests = regexp.MustCompile(`(?i)(^|/)(tests?|e2e|testing|test-utils|fixtures|mocks|__\w+__)/`)
	forTests    = regexp.MustCompile(`^_*(reset|clear)[A-Z]|ForTests?$|^__`)
	// mentions are files besides code that may name something of it.
	mentions = []string{".vue", ".svelte", ".astro", ".mdx", ".html", ".json", ".graphql", ".yaml", ".yml", ".xml", ".neon", ".twig", ".latte", ".phtml", ".inc", ".tpl", ".toml", ".cfg", ".ini", ".sh", ".tf", ".ipynb", ".j2", ".jinja", ".jinja2",
		".jsp", ".jspx", ".xhtml", ".ftl", ".fxml", ".properties", ".kt", ".kts", ".groovy", ".gradle", ".scala", ".cshtml", ".razor", ".xaml", ".axaml", ".csproj", ".props", ".resx", ".vb", ".fs"}
)

// unused finds new declarations that nothing mentions, and returns them.
func (m *marking) unused() (map[analyzer.SymbolID]bool, error) {
	dead := map[analyzer.SymbolID]bool{}
	wanted := map[string][]*codeindex.Decl{}
	for _, c := range m.changed {
		d := m.Decls.Syms[c.ID]
		if c.Change != analyzer.Added || c.Test || besideTests.MatchString(c.Loc.Path) || d == nil || c.Kind == analyzer.KindHandler {
			continue
		}
		g, ok := syntax.For(c.Loc.Path)
		if !ok || !g.Judges() || g.Generated(c.Loc.Path, m.read(c.Loc.Path)) || g.Outside(c.Loc.Path, c.Name, m.textOf(d)) || c.Kind == analyzer.KindMethod && !g.Inner(m.textOf(d), m.classOf(d)) {
			continue
		}
		name := lastName(c.Name)
		wanted[name] = append(wanted[name], d)
	}
	if len(wanted) == 0 {
		return dead, nil
	}
	files, err := m.code.Files(m.ctx, func(p string) bool {
		_, code := lang.Of(p) // a program in another language may run it by its name
		return code || slices.Contains(mentions, path.Ext(p)) || strings.Contains("/"+p, "/META-INF/")
	})
	if err != nil {
		return nil, fmt.Errorf("look for uses: %w", err)
	}
	used, tested := map[*codeindex.Decl]bool{}, map[*codeindex.Decl]bool{}
	passed := map[string]bool{}
	for p, src := range files {
		if len(src) > syntax.MaxSize {
			continue
		}
		for _, x := range passesOn.FindAllSubmatch(src, -1) {
			passed[m.stem(path.Join(path.Dir(p), string(x[1])))] = true
		}
		test := lang.IsTest(p) || besideTests.MatchString(p)
		for _, at := range identifiers.FindAllIndex(src, -1) {
			for _, d := range wanted[string(src[at[0]:at[1]])] {
				switch {
				case p == d.Sym.Loc.Path && d.Start <= at[0] && at[0] < d.End:
				case test:
					tested[d] = true
				default:
					used[d] = true
				}
			}
		}
	}
	for _, list := range wanted {
		for _, d := range list {
			file := d.Sym.Loc.Path
			if used[d] || passed[m.stem(file)] || tested[d] && forTests.MatchString(d.Sym.Name) {
				continue
			}
			dead[d.Sym.ID] = true
			text := "Nothing uses "
			if tested[d] {
				text = "Only tests use "
			}
			m.add(codeindex.UnusedKind, file, d.Sym.Loc.Line, nil, "%s", text+d.Sym.Name)
		}
	}
	return dead, nil
}

// classOf is the source of the class a method is in, or "".
func (m *marking) classOf(d *codeindex.Decl) string {
	at := strings.LastIndexByte(d.Sym.Name, '.')
	if at < 0 {
		return ""
	}
	for _, c := range m.Decls.Files[d.Sym.Loc.Path].Decls {
		if c.Sym.Kind == analyzer.KindType && c.Sym.Name == d.Sym.Name[:at] {
			return m.textOf(c)
		}
	}
	return ""
}

// stem is a path as an import may write it: without the extension, and that of the
// directory for its index.
func (m *marking) stem(p string) string {
	if e := path.Ext(p); slices.Contains(m.lang.Extensions, e) {
		p = strings.TrimSuffix(p, e)
	}
	return strings.TrimSuffix(p, "/index")
}
