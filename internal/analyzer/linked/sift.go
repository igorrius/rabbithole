package linked

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lsp"
)

var word = regexp.MustCompile(`^@?[\pL_][\pL\pN_]*`)

// sift keeps the calls that may lead into the repository, for servers that need long
// for the others. Unbound are those the server knows nothing about, among the calls of
// names the repository declares; others cannot lead there, known or not.
func (a *Analyzer) sift(ctx context.Context, c *lsp.Client, sites []site, progress func(analyzer.Progress)) (kept []site, unbound int, err error) {
	names := map[string]bool{}
	for _, d := range a.Decls.Syms {
		names[d.Sym.Name[strings.LastIndexByte(d.Sym.Name, '.')+1:]] = true
	}
	texts := map[string][]byte{}
	for path := range a.Decls.Files {
		b, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path)))
		if err != nil {
			continue
		}
		texts[path] = b
		for _, m := range a.lang.Server.Renames.FindAllSubmatch(b, -1) {
			names[string(m[1])] = true
		}
	}
	var named []site
	for _, s := range sites {
		if b := texts[s.path]; s.Off < len(b) && names[strings.TrimPrefix(string(word.Find(b[s.Off:])), "@")] {
			named = append(named, s)
		}
	}
	ask := func(list []site, question func(context.Context, lsp.At) ([]lsp.Location, error), each func(site, bool)) error {
		const chunk = 500
		for from := 0; from < len(list); from += chunk {
			part := list[from:min(from+chunk, len(list))]
			places := make([]lsp.At, len(part))
			for i, s := range part {
				places[i] = a.at(s.path, s.Line, s.Col)
			}
			got, err := lsp.Many(ctx, places, question)
			if err != nil && (ctx.Err() != nil || !c.Alive()) {
				return err
			}
			for i, s := range part {
				each(s, len(got[i]) > 0)
			}
			progress(analyzer.Progress{Stage: analyzer.StageCheck, Done: from + len(part), Total: len(list)})
		}
		return nil
	}
	// Something of a library has no implementation in the repository, or only one of an
	// interface of the library.
	var outside []site
	if err := ask(named, c.Implementations, func(s site, found bool) {
		if found {
			kept = append(kept, s)
		} else {
			outside = append(outside, s)
		}
	}); err != nil {
		return nil, 0, err
	}
	known := func(ctx context.Context, at lsp.At) ([]lsp.Location, error) {
		list, err := c.Highlights(ctx, at)
		return make([]lsp.Location, len(list)), err
	}
	err = ask(outside, known, func(_ site, found bool) {
		if !found {
			unbound++
		}
	})
	return kept, unbound, err
}
