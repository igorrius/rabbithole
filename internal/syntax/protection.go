package syntax

import "github.com/igorrius/rabbithole/internal/gone"

// Protected reports whether Protection knows the language.
func (g *Grammar) Protected() bool { return g.protection != nil }

// Protection reads what protects the functions of a file, for package gone. as is the
// path of the file in the new version of the code.
func (g *Grammar) Protection(path, as string, src []byte) []*gone.Function {
	var out []*gone.Function
	if g.protection == nil {
		return nil
	}
	if err := g.parse(path, src, func(v *view) { out = g.protection(v, path, as) }); err != nil {
		return nil // nothing is known of such a file
	}
	return out
}

// Generated reports whether a file says that a program has made it.
func (g *Grammar) Generated(path string, src []byte) bool {
	made := false
	_ = g.parse(path, src, func(v *view) { made = v.generated() }) // one that cannot be read says nothing
	return made
}
