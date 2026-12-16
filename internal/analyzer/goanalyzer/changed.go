package goanalyzer

import (
	"fmt"
	"path"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

func changedGoFiles(files []diffparse.FileDiff) []diffparse.FileDiff {
	var out []diffparse.FileDiff
	for _, f := range files {
		if strings.HasSuffix(f.Path(), ".go") && len(f.Hunks) > 0 && !ignoredPath(f.Path()) {
			out = append(out, f)
		}
	}
	return out
}

// baseIndex holds the declarations of the base directories the files are in.
func baseIndex(mods []codeindex.Module, goFiles []diffparse.FileDiff, baseFiles func(dir string) (map[string][]byte, error)) (*codeindex.Decls, error) {
	base := codeindex.NewDecls(mods)
	loaded := map[string]bool{}
	loadDir := func(dir string) error {
		if loaded[dir] {
			return nil
		}
		loaded[dir] = true
		m, err := baseFiles(dir)
		if err != nil {
			return fmt.Errorf("base files of %s: %w", dir, err)
		}
		for p, src := range m {
			if _, ok := base.Files[p]; !ok {
				addFile(base, p, src, path.Dir(p))
			}
		}
		return nil
	}

	// A file moved to another directory keeps its symbols under the new package.
	for _, f := range goFiles {
		if f.OldPath == "" || f.NewPath == "" || path.Dir(f.OldPath) == path.Dir(f.NewPath) {
			continue
		}
		m, err := baseFiles(path.Dir(f.OldPath))
		if err != nil {
			return nil, fmt.Errorf("base files of %s: %w", path.Dir(f.OldPath), err)
		}
		if src, ok := m[f.OldPath]; ok {
			addFile(base, f.OldPath, src, path.Dir(f.NewPath))
		}
	}
	for _, f := range goFiles {
		for _, p := range []string{f.OldPath, f.NewPath} {
			if p != "" {
				if err := loadDir(path.Dir(p)); err != nil {
					return nil, err
				}
			}
		}
	}
	return base, nil
}

// ignoredDir reports whether the go tool and the index skip a directory.
func ignoredDir(name string) bool {
	return name == "vendor" || name == "testdata" || name == "node_modules" || (len(name) > 1 && (name[0] == '.' || name[0] == '_'))
}

// ignoredPath reports whether a file is inside an ignored directory.
func ignoredPath(p string) bool {
	for _, dir := range strings.Split(path.Dir(p), "/") {
		if ignoredDir(dir) {
			return true
		}
	}
	return false
}
