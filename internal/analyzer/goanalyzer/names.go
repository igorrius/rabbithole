package goanalyzer

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"go/token"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// maxNames limits how many declarations are offered for one name.
const maxNames = 20

var (
	// written is a name as people write it: *pkg.Type, (*Type).Method, Name(args), Type{}.
	written      = regexp.MustCompile(`^(?:\[\])*[*&]*((?:\(\*?[\p{L}_][\p{L}\p{N}_.]*\)\.)?[\p{L}_][\p{L}\p{N}_]*(?:\.[\p{L}_][\p{L}\p{N}_]*)*)(?:\[[^\]]*\])?(?:\(.*\)|\{.*\})?$`)
	majorVersion = regexp.MustCompile(`^v[0-9]+$`)
	// methodID is the ID of a method from another module: (*path/pkg.Type).Method.
	methodID = regexp.MustCompile(`^\(\*?(?:.*/)?[^/]*\.([^.()]+)\)\.`)
)

// parseName splits a written name into its parts; the last one is the name itself.
func parseName(text string) []string {
	m := written.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return nil
	}
	parts := strings.Split(strings.NewReplacer("(", "", ")", "", "*", "").Replace(m[1]), ".")
	if token.IsKeyword(parts[len(parts)-1]) {
		return nil
	}
	return parts
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

// byName finds declarations, fields and known foreign symbols by their exact
// last name. It is derived from the index, so it is built on first use and not saved.
func (a *Analyzer) byName() map[string][]analyzer.SymbolID {
	a.namesOnce.Do(func() {
		names := make(map[string][]analyzer.SymbolID, len(a.ix.syms))
		for id, d := range a.ix.syms {
			if d.sym.Kind != analyzer.KindHandler && d.sym.Name != "_" {
				n := lastPart(d.sym.Name)
				names[n] = append(names[n], id)
			}
		}
		for id, s := range a.nav.extra {
			if s.Kind != analyzer.KindLocal && s.Kind != analyzer.KindPackage && !builtin(s) {
				names[s.Name] = append(names[s.Name], id)
			}
		}
		a.names = names
	})
	return a.names
}

func builtin(s analyzer.Symbol) bool { return s.Loc.External && s.Pkg == "" }

// Resolve finds what a name in a text about near stands for. One result means
// there is little doubt; several are equally good.
func (a *Analyzer) Resolve(name string, near analyzer.SymbolID) []analyzer.Symbol {
	parts := parseName(name)
	if parts == nil {
		return nil
	}
	last, quals := parts[len(parts)-1], parts[:len(parts)-1]
	here, known := a.Symbol(near)

	imports := a.imports(here)
	// The code itself says what it means.
	if known && !here.Loc.External {
		var found []analyzer.Symbol
		if lastPart(here.Name) == last {
			found = append(found, here)
		}
		for _, id := range a.nav.idents[here.Loc.Path] {
			if id.line < here.Loc.StartLine || id.line > here.Loc.EndLine {
				continue
			}
			if s, ok := a.Symbol(id.target); ok && lastPart(s.Name) == last && !builtin(s) && !slices.ContainsFunc(found, func(x analyzer.Symbol) bool { return x.ID == s.ID }) {
				found = append(found, s)
			}
		}
		// A qualifier may be a variable, so it decides only between several.
		if fit := a.qualified(found, quals, imports); len(fit) > 0 {
			return fit
		}
		if len(found) == 1 && !a.contradicts(found[0], quals) {
			return found
		}
	}

	var all []analyzer.Symbol
	for _, id := range a.byName()[last] {
		if s, ok := a.Symbol(id); ok {
			all = append(all, s)
		}
	}
	if len(quals) > 0 {
		all = a.qualified(all, quals, imports)
	} else {
		all = slices.DeleteFunc(all, func(s analyzer.Symbol) bool {
			// Alone, a private name is meant only within its package, and a field
			// only where it is used.
			return s.Kind == analyzer.KindField || (known && !token.IsExported(last) && s.Pkg != here.Pkg)
		})
	}
	rank := func(s analyzer.Symbol) int {
		switch {
		case known && s.Loc.Path == here.Loc.Path && !s.Loc.External:
			return 0
		case known && s.Pkg == here.Pkg:
			return 1
		case s.Loc.External:
			return 4
		case s.Test:
			return 3
		}
		return 2
	}
	slices.SortFunc(all, func(x, y analyzer.Symbol) int { return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(x.ID, y.ID)) })
	if len(all) == 0 {
		return nil
	}
	best := slices.IndexFunc(all, func(s analyzer.Symbol) bool { return rank(s) > rank(all[0]) })
	if best > 0 {
		all = all[:best]
	}
	return all[:min(len(all), maxNames)]
}

// imports lists the packages the file of a symbol imports by the name used there.
func (a *Analyzer) imports(here analyzer.Symbol) map[string]string {
	out := map[string]string{}
	for _, id := range a.nav.idents[here.Loc.Path] {
		if s, ok := a.nav.extra[id.target]; ok && s.Kind == analyzer.KindPackage {
			out[s.Name] = s.Pkg
		}
	}
	return out
}

// packageName guesses the name of a package from its path: the last element that is not a version.
func packageName(p string) string {
	if base := path.Base(p); !majorVersion.MatchString(base) {
		return base
	}
	return path.Base(path.Dir(p))
}

// owner is the type a method or field belongs to, or "".
func (a *Analyzer) owner(s analyzer.Symbol) string {
	if recv, _, ok := strings.Cut(s.Name, "."); ok {
		return recv
	}
	if s.Loc.External {
		if m := methodID.FindStringSubmatch(string(s.ID)); m != nil {
			return m[1]
		}
		return ""
	}
	if s.Kind == analyzer.KindField || s.Kind == analyzer.KindMethod { // also methods of interfaces
		if t, ok := a.At(s.Loc.Path, s.Loc.Line); ok {
			return lastPart(t.Name)
		}
	}
	return ""
}

// qualified keeps the symbols for which the qualifiers name the type or package.
func (a *Analyzer) qualified(all []analyzer.Symbol, quals []string, imports map[string]string) []analyzer.Symbol {
	if len(quals) == 0 {
		return all
	}
	var out []analyzer.Symbol
	for _, s := range all {
		owner, pkg := a.owner(s), packageName(s.Pkg)
		q := quals[len(quals)-1]
		switch {
		case len(quals) == 1 && (q == owner || q == pkg || imports[q] == s.Pkg):
		case len(quals) == 2 && owner != "" && q == owner && (quals[0] == pkg || imports[quals[0]] == s.Pkg):
		default:
			continue
		}
		out = append(out, s)
	}
	return out
}

// contradicts reports whether the qualifier is the name of something else: in
// os.Max the package is not the one Max comes from. Variables do not contradict.
func (a *Analyzer) contradicts(s analyzer.Symbol, quals []string) bool {
	if len(quals) == 0 || a.owner(s) != "" {
		return false
	}
	return s.Kind != analyzer.KindLocal
}
