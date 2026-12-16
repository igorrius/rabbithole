package codeindex

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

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
	return strings.Split(strings.NewReplacer("(", "", ")", "", "*", "").Replace(m[1]), ".")
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

// byName finds declarations, fields and known foreign symbols by their exact
// last name. It is derived from the index, so it is built on first use and not saved.
func (ix *Index) byName() map[string][]analyzer.SymbolID {
	ix.namesOnce.Do(func() {
		names := make(map[string][]analyzer.SymbolID, len(ix.Decls.Syms))
		for id, d := range ix.Decls.Syms {
			if d.Sym.Kind != analyzer.KindHandler && d.Sym.Name != "_" {
				n := lastPart(d.Sym.Name)
				names[n] = append(names[n], id)
			}
		}
		for id, s := range ix.Names.Extra {
			if s.Kind != analyzer.KindLocal && s.Kind != analyzer.KindPackage && !builtin(s) {
				names[s.Name] = append(names[s.Name], id)
			}
		}
		ix.names = names
	})
	return ix.names
}

func builtin(s analyzer.Symbol) bool { return s.Loc.External && s.Pkg == "" }

// Resolve finds what a name in a text about near stands for. One result means
// there is little doubt; several are equally good.
func (ix *Index) Resolve(name string, near analyzer.SymbolID) []analyzer.Symbol {
	parts := parseName(name)
	if parts == nil {
		return nil
	}
	last, quals := parts[len(parts)-1], parts[:len(parts)-1]
	here, known := ix.Symbol(near)

	imports := ix.imports(here)
	// The code itself says what it means.
	if known && !here.Loc.External {
		var found []analyzer.Symbol
		if lastPart(here.Name) == last {
			found = append(found, here)
		}
		for _, id := range ix.Names.Idents[here.Loc.Path] {
			if id.Line < here.Loc.StartLine || id.Line > here.Loc.EndLine {
				continue
			}
			if s, ok := ix.Symbol(id.Target); ok && lastPart(s.Name) == last && !builtin(s) && !slices.ContainsFunc(found, func(x analyzer.Symbol) bool { return x.ID == s.ID }) {
				found = append(found, s)
			}
		}
		// A qualifier may be a variable, so it decides only between several.
		if fit := ix.qualified(found, quals, imports); len(fit) > 0 {
			return fit
		}
		found = slices.DeleteFunc(found, func(s analyzer.Symbol) bool { return ix.contradicts(s, quals) })
		if len(found) == 1 {
			return found
		}
	}

	var all []analyzer.Symbol
	for _, id := range ix.byName()[last] {
		if s, ok := ix.Symbol(id); ok {
			all = append(all, s)
		}
	}
	if len(quals) > 0 {
		all = ix.qualified(all, quals, imports)
	} else {
		all = slices.DeleteFunc(all, func(s analyzer.Symbol) bool {
			return s.Kind == analyzer.KindField // alone, it is meant only where it is used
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
func (ix *Index) imports(here analyzer.Symbol) map[string]string {
	out := map[string]string{}
	for _, id := range ix.Names.Idents[here.Loc.Path] {
		if s, ok := ix.Names.Extra[id.Target]; ok && s.Kind == analyzer.KindPackage {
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
func (ix *Index) owner(s analyzer.Symbol) string {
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
		if t, ok := ix.At(s.Loc.Path, s.Loc.Line); ok {
			return lastPart(t.Name)
		}
	}
	return ""
}

// qualified keeps the symbols for which the qualifiers name the type or package.
func (ix *Index) qualified(all []analyzer.Symbol, quals []string, imports map[string]string) []analyzer.Symbol {
	if len(quals) == 0 {
		return all
	}
	var out []analyzer.Symbol
	for _, s := range all {
		owner, pkg := ix.owner(s), packageName(s.Pkg)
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
func (ix *Index) contradicts(s analyzer.Symbol, quals []string) bool {
	if len(quals) == 0 || ix.owner(s) != "" {
		return false
	}
	return s.Kind != analyzer.KindLocal
}
