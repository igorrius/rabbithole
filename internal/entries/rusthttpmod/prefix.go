package rusthttpmod

import (
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Functions return routers and scopes, or register routes on what they are given, and
// others mount them below a prefix. A part of a path that is only known when the program
// runs is "…".

const unknown = "…"

// maxPlaces is how many addresses of one function are told apart.
const maxPlaces = 8

// prefixes knows where functions are mounted, by the IDs of their names.
type prefixes struct {
	mounts   map[string][]entries.Fact
	visiting map[string]bool
	known    map[string][]string
}

func newPrefixes(facts []entries.Fact) *prefixes {
	p := &prefixes{mounts: map[string][]entries.Fact{}, visiting: map[string]bool{}, known: map[string][]string{}}
	for _, f := range facts {
		if f.Kind == entries.FactMount && f.Value != nil {
			p.mounts[f.Value.Origin] = append(p.mounts[f.Value.Origin], f)
		}
	}
	return p
}

// of returns the prefixes of a function: none if nothing is seen to mount it.
func (p *prefixes) of(fn string) []string {
	if len(p.mounts[fn]) == 0 {
		return []string{""}
	}
	if list, ok := p.known[fn]; ok {
		return list
	}
	if p.visiting[fn] {
		return nil
	}
	p.visiting[fn] = true
	var out []string
	for _, f := range p.mounts[fn] {
		for _, s := range p.at(f) {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	delete(p.visiting, fn)
	if len(p.visiting) > 0 {
		return out // it may lack what is being looked for
	}
	if len(out) == 0 || len(out) > maxPlaces {
		out = []string{unknown}
	}
	p.known[fn] = out
	return out
}

// at returns the prefixes of a place.
func (p *prefixes) at(f entries.Fact) []string {
	inner := ""
	for _, c := range f.Within {
		if len(c.Args) > 0 {
			inner = under(inner, c.Args[0])
		}
	}
	var out []string
	for _, up := range p.of(f.Part) {
		out = append(out, join(up, inner))
	}
	return out
}

func under(prefix string, v entries.Value) string {
	if v.Const == nil {
		return join(prefix, unknown)
	}
	return join(prefix, *v.Const)
}

// join puts a path under a prefix, with one slash between them.
func join(prefix, path string) string {
	prefix, path = strings.TrimRight(prefix, "/"), strings.TrimLeft(path, "/")
	switch {
	case path == "":
		return prefix
	case prefix == "" && strings.HasPrefix(path, unknown):
		return path
	}
	return prefix + "/" + path
}

// address is a route below a prefix. For Actix Web "/" within a scope is not the scope
// itself, for the others it is.
func address(prefix, path, pkg string) string {
	switch {
	case prefix == "":
	case path == "/" && strings.HasPrefix(pkg, "actix_web"):
		return prefix + "/"
	case strings.HasPrefix(path, "/?"): // Rocket: a query
		return prefix + path[1:]
	}
	if out := join(prefix, path); out != "" {
		return out
	}
	return "/"
}
