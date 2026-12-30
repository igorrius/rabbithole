package gitx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Changes that are not committed are reviewed as a commit that only rabbithole has: its
// objects are in a directory of our own, so nothing is written to the repository.

const (
	// maxNewFile is more than any source file worth reading; larger new files are left out.
	maxNewFile = 5 << 20
	// maxNewFiles is more than anybody adds by hand: such a folder was forgotten in .gitignore.
	maxNewFiles = 2000
	// keepObjects is how long comments can follow their lines from a state that was never committed.
	keepObjects = 30 * 24 * time.Hour
)

// KeepObjects lets r make commits of the working copy, and read those of earlier runs.
// Their objects are kept in dir, which is created. What was not used for long is deleted.
func (r *Runner) KeepObjects(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("directory for uncommitted changes: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("directory for uncommitted changes: %w", err)
	}
	old := time.Now().Add(-keepObjects)
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		// git renews the time of an object that it would write again.
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(old) {
			_ = os.Remove(path)
		}
		return nil
	})
	r.objects = dir
	return nil
}

// Alternates is what GIT_ALTERNATE_OBJECT_DIRECTORIES has to be for a git that is to
// read our commits of the working copy, or "".
func (r *Runner) Alternates() string {
	if r.objects == "" {
		return ""
	}
	return alternates(r.objects)
}

// alternates puts a directory before those the user has set.
func alternates(dir string) string {
	if strings.ContainsRune(dir, os.PathListSeparator) || strings.HasPrefix(dir, `"`) {
		dir = strconv.Quote(dir)
	}
	if set := os.Getenv("GIT_ALTERNATE_OBJECT_DIRECTORIES"); set != "" {
		dir += string(os.PathListSeparator) + set
	}
	return dir
}

// Snapshot is the working copy as a commit.
type Snapshot struct {
	// SHA is the commit; that of HEAD if nothing differs from it.
	SHA string
	// Warnings name new files that are left out.
	Warnings []string
}

// Snapshot makes a commit of the working copy on top of the commit head: with what is
// staged, what is not, and new files, except ignored ones. The same files give the same
// commit. The repository, its index and its hooks are not involved.
func (r *Runner) Snapshot(ctx context.Context, head string) (Snapshot, error) {
	if r.objects == "" {
		return Snapshot{}, errors.New("no directory for uncommitted changes")
	}
	index, err := r.gitPath(ctx, "index")
	if err != nil {
		return Snapshot{}, err
	}
	objects, err := r.gitPath(ctx, "objects")
	if err != nil {
		return Snapshot{}, err
	}
	tmp, err := os.MkdirTemp("", "rabbithole-index-")
	if err != nil {
		return Snapshot{}, fmt.Errorf("copy the index: %w", err)
	}
	defer os.RemoveAll(tmp)
	own := filepath.Join(tmp, "index")
	// A copy, not a new one: it knows which files are unchanged, and which were left out
	// of a sparse checkout.
	if err := copyIndex(index, own); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("copy the index: %w", err)
	}
	const who, mail, when = "rabbithole", "rabbithole@localhost", "@0 +0000"
	env := []string{
		"GIT_INDEX_FILE=" + own, "GIT_OBJECT_DIRECTORY=" + r.objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + alternates(objects),
		"GIT_AUTHOR_NAME=" + who, "GIT_AUTHOR_EMAIL=" + mail, "GIT_AUTHOR_DATE=" + when,
		"GIT_COMMITTER_NAME=" + who, "GIT_COMMITTER_EMAIL=" + mail, "GIT_COMMITTER_DATE=" + when,
	}
	run := func(stdin []byte, args ...string) (string, error) {
		// A split index would be written next to that of the user.
		args = append([]string{"-c", noHooks, "-c", "core.splitIndex=false", "-c", "core.fsmonitor=false", "-c", "core.safecrlf=false"}, args...)
		out, err := r.runInput(ctx, env, bytes.NewReader(stdin), args...)
		return string(out), err
	}
	if _, err := run(nil, "add", "-u"); err != nil {
		return Snapshot{}, err
	}
	out, err := run(nil, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	var names bytes.Buffer
	n := 0
	for name := range strings.SplitSeq(out, "\x00") {
		if name == "" || strings.HasSuffix(name, "/") { // another repository inside this one
			continue
		}
		fi, err := os.Lstat(filepath.Join(r.Root, name))
		if err != nil {
			continue // deleted meanwhile
		}
		if fi.Size() > maxNewFile {
			snap.Warnings = append(snap.Warnings, fmt.Sprintf("%s is new and too large to review (%d MB), so it is left out", name, fi.Size()>>20))
			continue
		}
		n++
		names.WriteString(name + "\x00")
	}
	if n > maxNewFiles {
		snap.Warnings = []string{fmt.Sprintf("There are %d new files, too many to review, so they are left out. Add folders such as node_modules to .gitignore, or stage the files that belong to the change with git add", n)}
	} else if n > 0 {
		if _, err := run(names.Bytes(), "update-index", "--add", "--remove", "-z", "--stdin"); err != nil {
			return Snapshot{}, err
		}
	}
	tree, err := run(nil, "write-tree")
	if err != nil {
		return Snapshot{}, err
	}
	tree = strings.TrimSpace(tree)
	was, err := r.runTrim(ctx, "rev-parse", "--verify", head+"^{tree}")
	if err != nil {
		return Snapshot{}, err
	}
	if tree == was {
		snap.SHA = head
		return snap, nil
	}
	sha, err := run([]byte("Uncommitted changes\n"), "commit-tree", tree, "-p", head)
	if err != nil {
		return Snapshot{}, err
	}
	snap.SHA = strings.TrimSpace(sha)
	return snap, nil
}

// copyIndex copies an index with its time. git compares that with the times of files: one
// that is not older may have been edited after git had read it, and is looked into.
func copyIndex(from, to string) error {
	fi, err := os.Stat(from) // before reading: a time that is too early only costs a look
	if err != nil {
		return err
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		return err
	}
	return os.Chtimes(to, fi.ModTime(), fi.ModTime())
}

// WorktreeState changes when the files that differ from HEAD do. It is much cheaper
// than a Snapshot.
func (r *Runner) WorktreeState(ctx context.Context) (string, error) {
	out, err := r.Run(ctx, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--ignore-submodules=dirty")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for e := range strings.SplitSeq(string(out), "\x00") {
		if len(e) < 4 { // "XY <path>"
			continue
		}
		fmt.Fprintf(h, "%s\x00", e)
		if fi, err := os.Lstat(filepath.Join(r.Root, e[3:])); err == nil {
			fmt.Fprintf(h, "%d %d %s\x00", fi.Size(), fi.ModTime().UnixNano(), fi.Mode())
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// gitPath is where git keeps something of this working copy.
func (r *Runner) gitPath(ctx context.Context, name string) (string, error) {
	out, err := r.Run(ctx, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	p := strings.TrimRight(string(out), "\r\n")
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.Root, p)
	}
	return p, nil
}
