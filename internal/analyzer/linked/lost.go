package linked

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// lost are the calls that may lead to code of the repository, but the server does not
// know where to.
type lost struct {
	count  int
	places []string // of some, each in another file
	seen   map[string]bool
}

func (l *lost) add(s site) {
	l.count++
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	if !l.seen[s.path] {
		l.seen[s.path] = true
		l.places = append(l.places, fmt.Sprintf("%s:%d", s.path, s.Line))
	}
}

func (l *lost) text(total int) string {
	const some = 3
	text := fmt.Sprintf("%d of %d calls could not be followed, because it is not known what they are called on", l.count, total)
	if l.count == 1 {
		text = fmt.Sprintf("1 of %d calls could not be followed, because it is not known what it is called on", total)
	}
	if len(l.places) == 0 {
		return text
	}
	slices.Sort(l.places)
	places := strings.Join(l.places[:min(some, len(l.places))], ", ")
	if l.count > some || l.count > len(l.places) {
		return text + ", such as in " + places
	}
	return text + ": " + places
}

// identifier is a name as it is called, with its namespace.
var identifier = regexp.MustCompile(`^\\?[\pL_][\pL\pN_]*(?:\\[\pL_][\pL\pN_]*)*`)

// leads returns whether a call the server knows nothing about may lead into the
// repository. It does unless the call names something the repository does not have, such
// as a function of the language itself; see lang.Server.Aliases.
func (a *Analyzer) leads() func(site) bool {
	if a.lang.Server.Aliases == nil {
		return func(site) bool { return true }
	}
	names := map[string]bool{"self": true, "static": true, "parent": true} // some class
	for _, d := range a.Decls.Syms {
		names[strings.ToLower(d.Sym.Name[strings.LastIndexByte(d.Sym.Name, '.')+1:])] = true
	}
	texts := map[string]string{}
	for path := range a.Decls.Files {
		b, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path)))
		if err != nil {
			continue
		}
		texts[path] = string(b)
		for _, m := range a.lang.Server.Aliases.FindAllStringSubmatch(texts[path], -1) {
			for _, name := range m[1:] {
				if name != "" {
					names[strings.ToLower(name)] = true
				}
			}
		}
	}
	// A class with these takes calls of any method.
	anything := names["__call"] || names["__callstatic"]
	return func(s site) bool {
		text := texts[s.path]
		if s.Off >= len(text) {
			return true
		}
		name := identifier.FindString(text[s.Off:])
		if name == "" {
			return true // a value, such as $handler()
		}
		before, after := text[:s.Off], strings.TrimLeft(text[s.Off+len(name):], " \t\r\n")
		member := strings.HasSuffix(before, "->") || strings.HasSuffix(before, "::")
		if member && (anything || strings.HasPrefix(after, ")")) { // the latter is the value of ($this->handler)()
			return true
		}
		return names[strings.ToLower(name[strings.LastIndexByte(name, '\\')+1:])]
	}
}
