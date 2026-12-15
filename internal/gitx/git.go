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
	"strconv"
	"strings"
)

// Runner executes git commands rooted at a repository toplevel.
type Runner struct {
	Root string
}

// Open resolves the repository toplevel containing dir.
func Open(ctx context.Context, dir string) (*Runner, error) {
	r := &Runner{Root: dir}
	out, err := r.Run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s: not a git repository: %w", dir, err)
	}
	r.Root = strings.TrimSpace(string(out))
	return r, nil
}

// Run executes git with args and returns stdout. Stderr is included in the error.
func (r *Runner) Run(ctx context.Context, args ...string) ([]byte, error) {
	return r.runEnv(ctx, nil, args...)
}

func (r *Runner) runEnv(ctx context.Context, env []string, args ...string) ([]byte, error) {
	return r.runInput(ctx, env, nil, args...)
}

func (r *Runner) runInput(ctx context.Context, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", r.Root}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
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
		return "", fmt.Errorf("unknown revision %q", rev)
	}
	return sha, nil
}

// MergeBase returns the best common ancestor of a and b.
func (r *Runner) MergeBase(ctx context.Context, a, b string) (string, error) {
	return r.runTrim(ctx, "merge-base", a, b)
}

// DefaultBase returns the default base ref: origin/HEAD target, then origin/main, then main.
func (r *Runner) DefaultBase(ctx context.Context) (string, error) {
	if ref, err := r.runTrim(ctx, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		return ref, nil
	}
	for _, c := range []string{"origin/main", "main"} {
		if _, err := r.RevParse(ctx, c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("cannot determine default base branch (no origin/HEAD, origin/main or main); pass a range explicitly")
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
	_, err := r.Run(ctx, "fetch", "--quiet", remote)
	return err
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
