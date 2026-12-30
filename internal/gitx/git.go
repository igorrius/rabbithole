// Package gitx runs read-only git commands (plus fetch) against a repository.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Runner executes git commands rooted at a repository toplevel.
type Runner struct {
	Root string
	// objects is where commits of the working copy are, or "": see KeepObjects.
	objects string
}

// Open resolves the repository toplevel containing dir.
func Open(ctx context.Context, dir string) (*Runner, error) {
	r := &Runner{Root: dir}
	out, err := r.Run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, notOpened(dir, err)
	}
	r.Root = strings.TrimSpace(string(out))
	return r, nil
}

// notOpened says in plain words why there is no repository at dir.
func notOpened(dir string, err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("git is not installed, or not in your PATH; rabbithole needs it")
	}
	if abs, e := filepath.Abs(dir); e == nil {
		dir = abs
	}
	if fi, e := os.Stat(dir); e != nil || !fi.IsDir() {
		return fmt.Errorf("%s: no such folder", dir)
	}
	if strings.Contains(err.Error(), "not a git repository") {
		return fmt.Errorf("%s is not a git repository, nor a folder inside one; start rabbithole in the folder of your project, or name it with --repo", dir)
	}
	return fmt.Errorf("%s: %w", dir, err)
}

// Run executes git with args and returns stdout. Stderr is included in the error.
func (r *Runner) Run(ctx context.Context, args ...string) ([]byte, error) {
	return r.runEnv(ctx, nil, args...)
}

// runRepo executes git without the commits of the working copy: what is written to the
// repository must not rely on them.
func (r *Runner) runRepo(ctx context.Context, args ...string) error {
	_, err := (&Runner{Root: r.Root}).Run(ctx, args...)
	return err
}

func (r *Runner) runEnv(ctx context.Context, env []string, args ...string) ([]byte, error) {
	return r.runInput(ctx, env, nil, args...)
}

func (r *Runner) runInput(ctx context.Context, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", r.Root}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	if a := r.Alternates(); a != "" {
		cmd.Env = append(cmd.Env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+a)
	}
	cmd.Env = append(cmd.Env, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin = stdin
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func (r *Runner) runTrim(ctx context.Context, args ...string) (string, error) {
	out, err := r.Run(ctx, args...)
	return strings.TrimSpace(string(out)), err
}

// RevParse resolves rev to a full commit sha.
func (r *Runner) RevParse(ctx context.Context, rev string) (string, error) {
	sha, err := r.runTrim(ctx, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("unknown revision %q: there is no such branch, tag or commit here", rev)
	}
	return sha, nil
}

// isBranch reports whether name is that of a branch, here or of a remote. HEAD is not,
// nor is a tag of the same name, which git prefers.
func (r *Runner) isBranch(ctx context.Context, name string) bool {
	full, err := r.runTrim(ctx, "rev-parse", "--verify", "--quiet", "--symbolic-full-name", name)
	return err == nil && (strings.HasPrefix(full, "refs/heads/") || strings.HasPrefix(full, "refs/remotes/")) && strings.HasSuffix("/"+full, "/"+name)
}

// MergeBase returns the best common ancestor of a and b.
func (r *Runner) MergeBase(ctx context.Context, a, b string) (string, error) {
	return r.runTrim(ctx, "merge-base", a, b)
}

// DefaultBase returns the default base ref: origin/HEAD target, then main or master of origin, then the local ones.
func (r *Runner) DefaultBase(ctx context.Context) (string, error) {
	if ref, err := r.runTrim(ctx, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		return ref, nil
	}
	for _, c := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := r.RevParse(ctx, c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("cannot tell what to compare with: there is no origin/HEAD and no branch main or master; name the range, such as rabbithole develop..HEAD, or see only what is not committed with rabbithole --uncommitted")
}

// Uncommitted tells whether files of the working copy differ from HEAD, or are new.
func (r *Runner) Uncommitted(ctx context.Context) (bool, error) {
	// Without optional locks git does not write its index, as it would to save time.
	out, err := r.Run(ctx, "--no-optional-locks", "status", "--porcelain")
	return len(out) > 0, err
}

// Remotes lists configured remote names.
func (r *Runner) Remotes(ctx context.Context) ([]string, error) {
	out, err := r.runTrim(ctx, "remote")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Fields(out), nil
}

// Fetch fetches the given remote.
func (r *Runner) Fetch(ctx context.Context, remote string) error {
	return r.runRepo(ctx, "fetch", "--quiet", remote)
}

// RemoteURLs are the addresses of a remote: as it is configured, and as it is
// fetched from after url.<base>.insteadOf of the user.
func (r *Runner) RemoteURLs(ctx context.Context, remote string) []string {
	var out []string
	for _, args := range [][]string{{"config", "--get", "remote." + remote + ".url"}, {"remote", "get-url", remote}} {
		if u, err := r.runTrim(ctx, args...); err == nil && u != "" {
			out = append(out, u)
		}
	}
	return out
}

// FetchRef copies one ref of a remote into a ref of rabbithole. Branches stay as they are.
func (r *Runner) FetchRef(ctx context.Context, remote, from, to string) error {
	if !strings.HasPrefix(to, OwnRefs) {
		return fmt.Errorf("fetch into %s: not a ref of rabbithole", to)
	}
	return r.runRepo(ctx, "fetch", "--quiet", "--no-tags", remote, "+"+from+":"+to)
}

// OwnRefs is where rabbithole keeps refs: they are not branches, and only keep
// the commits of a review from being cleaned up.
const OwnRefs = "refs/rabbithole/"

// RemoteDefault returns the default branch of a remote, such as origin/main.
func (r *Runner) RemoteDefault(ctx context.Context, remote string, ask bool) (string, error) {
	if ref, err := r.runTrim(ctx, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil && ref != "" {
		return ref, nil
	}
	if ask {
		// "ref: refs/heads/main\tHEAD"
		if out, err := r.runTrim(ctx, "ls-remote", "--symref", remote, "HEAD"); err == nil {
			if f := strings.Fields(out); len(f) > 1 && f[0] == "ref:" && strings.HasPrefix(f[1], "refs/heads/") {
				return remote + "/" + strings.TrimPrefix(f[1], "refs/heads/"), nil
			}
		}
	}
	for _, b := range []string{"main", "master"} {
		if _, err := r.RevParse(ctx, remote+"/"+b); err == nil {
			return remote + "/" + b, nil
		}
	}
	return "", fmt.Errorf("cannot determine the default branch of %s", remote)
}

// Diff returns the unified diff between two commits.
func (r *Runner) Diff(ctx context.Context, baseSHA, headSHA string) ([]byte, error) {
	return r.Run(ctx, "diff", "--no-color", "--no-ext-diff", "-M", "--full-index", baseSHA, headSHA)
}

// Show returns the content of path at sha.
func (r *Runner) Show(ctx context.Context, sha, path string) ([]byte, error) {
	return r.Run(ctx, "show", sha+":"+path)
}

// ShowAll returns the contents of files at sha, by path, with a single git process.
func (r *Runner) ShowAll(ctx context.Context, sha string, paths []string) (map[string][]byte, error) {
	files := make(map[string][]byte, len(paths))
	var names bytes.Buffer
	var asked []string
	for _, p := range paths {
		if strings.Contains(p, "\n") { // git reads one name per line
			b, err := r.Show(ctx, sha, p)
			if err != nil {
				return nil, err
			}
			files[p] = b
			continue
		}
		asked = append(asked, p)
		fmt.Fprintf(&names, "%s:%s\n", sha, p)
	}
	if len(asked) == 0 {
		return files, nil
	}
	out, err := r.runInput(ctx, nil, &names, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, p := range asked {
		// "<object> <type> <size>\n<content>\n", or "<name> missing\n"
		head, rest, _ := bytes.Cut(out, []byte("\n"))
		f := strings.Fields(string(head))
		if len(f) != 3 || f[1] != "blob" {
			return nil, fmt.Errorf("read %s at %s: git says %q", p, sha, head)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || size >= len(rest) {
			return nil, fmt.Errorf("read %s at %s: unexpected answer of git", p, sha)
		}
		files[p], out = rest[:size:size], rest[size+1:]
	}
	return files, nil
}

// Grep returns the matches of an extended regular expression in the files of a
// commit that the pathspecs select, each once.
func (r *Runner) Grep(ctx context.Context, sha, expr string, pathspecs ...string) ([]string, error) {
	out, err := r.Run(ctx, append([]string{"grep", "-I", "-h", "-o", "-E", "-e", expr, sha, "--"}, pathspecs...)...)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil, nil // nothing found
		}
		return nil, err
	}
	found := strings.Split(strings.TrimSpace(string(out)), "\n")
	slices.Sort(found)
	return slices.Compact(found), nil
}
