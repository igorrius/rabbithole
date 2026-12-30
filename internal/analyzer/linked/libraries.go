package linked

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/lang"
)

// libraries lets the server see the libraries installed in the working copy, where
// they are what the commit asks for: its lock file is the same. Each entry is linked
// on its own, so that links to packages of the repository itself lead into the
// exported commit and not into the working copy, which may hold other code.
// Notes say which of them are not there, or not as the lock file asks.
func libraries(l *lang.Libraries, repo, export string) (notes []string) {
	if l == nil || repo == "" {
		return nil
	}
	var absent []string // directories of lock files without libraries
	_ = filepath.WalkDir(export, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == l.Dir || strings.HasPrefix(d.Name(), ".")) && p != export {
			return filepath.SkipDir
		}
		if d.IsDir() || !slices.Contains(l.Locks, d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(export, filepath.Dir(p))
		if err != nil {
			return nil
		}
		same := sameFile(p, filepath.Join(repo, rel, d.Name()))
		if same {
			linkTree(l, filepath.Join(repo, rel), filepath.Join(export, rel), repo, export)
		}
		if l.Check == nil {
			if _, err := os.Stat(filepath.Join(export, rel, l.Dir)); err != nil {
				absent = append(absent, filepath.ToSlash(rel))
			}
			return nil
		}
		note := l.Check(filepath.Join(export, rel))
		if note != "" && !same {
			note = d.Name() + " of your working copy is not that of the commit, so its libraries are not used and calls through their types are not followed"
		}
		if note != "" && rel != "." {
			note = filepath.ToSlash(rel) + ": " + note
		}
		if note != "" {
			notes = append(notes, note)
		}
		return nil
	})
	if note := notInstalled(l, absent, repo); note != "" {
		notes = append(notes, note)
	}
	return notes
}

// notInstalled tells about libraries that are not there at all, or are those of another
// commit. A project within another one, such as an example, is not worth a word.
func notInstalled(l *lang.Libraries, dirs []string, repo string) string {
	if l.Install == "" || len(dirs) == 0 {
		return ""
	}
	slices.SortFunc(dirs, func(a, b string) int { return len(a) - len(b) })
	dir := dirs[0]
	where := ""
	if dir != "." {
		where = " in " + dir
	}
	if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(dir), l.Dir)); err == nil {
		return "the lock file of your working copy" + where + " is not that of the commit, so its libraries are not used and calls through their types are not followed"
	}
	return "libraries are not installed" + where + " (there is no " + l.Dir + "), so calls through their types are not followed; run " + l.Install + " in your working copy and start rabbithole again"
}

// maxDepth is how deep below a lock file installed libraries are looked for, as in
// the packages of a workspace.
const maxDepth = 3

// linkTree links the library directories below a workspace. A directory with a lock
// file of its own is another one.
func linkTree(l *lang.Libraries, from, to, repo, export string) {
	_ = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(from, p)
		if rel != "." && strings.Count(rel, string(filepath.Separator))+1 > maxDepth || strings.HasPrefix(d.Name(), ".") && p != from {
			return filepath.SkipDir
		}
		if p != from && slices.ContainsFunc(l.Locks, func(lock string) bool { _, err := os.Stat(filepath.Join(p, lock)); return err == nil }) {
			return filepath.SkipDir
		}
		if d.Name() != l.Dir {
			return nil
		}
		target := filepath.Join(to, rel)
		if _, err := os.Lstat(filepath.Dir(target)); err == nil {
			linkEntries(p, target, repo, export)
		}
		return filepath.SkipDir
	})
}

// linkEntries makes dst a directory of links to the entries of src; scoped packages
// (@scope/name) get a directory of their own.
func linkEntries(src, dst, repo, export string) {
	entries, err := os.ReadDir(src)
	if err != nil || os.MkdirAll(dst, 0o755) != nil {
		return
	}
	for _, e := range entries {
		from, to := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if strings.HasPrefix(e.Name(), "@") && e.IsDir() {
			linkEntries(from, to, repo, export)
			continue
		}
		target := from
		if e.Type()&fs.ModeSymlink != 0 {
			if real, err := filepath.EvalSymlinks(from); err == nil {
				target = real
				if rel, err := filepath.Rel(repo, real); err == nil && !strings.HasPrefix(rel, "..") {
					target = filepath.Join(export, rel) // a package of the repository
				}
			}
		}
		_ = os.Symlink(target, to)
	}
}

func sameFile(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}
