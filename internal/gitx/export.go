package gitx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// noHooks keeps git from running the repository's hooks (read-tree has post-index-change).
const noHooks = "core.hooksPath=" + os.DevNull

// Export writes the tree of commit sha into dir, creating it. It uses a private
// index, so the user's index, working tree, worktree list and hooks are not involved.
func (r *Runner) Export(ctx context.Context, sha, dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	tmp, err := os.MkdirTemp("", "rabbithole-index-")
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index"), "GIT_LFS_SKIP_SMUDGE=1"}
	if _, err := r.runEnv(ctx, env, "-c", noHooks, "read-tree", sha); err != nil {
		return fmt.Errorf("export %s: %w", sha, err)
	}
	if _, err := r.runEnv(ctx, env, "-c", noHooks, "checkout-index", "--all", "--prefix="+filepath.ToSlash(dir)+"/"); err != nil {
		return fmt.Errorf("export %s: %w", sha, err)
	}
	return nil
}

// AllFiles lists every file at commit sha.
func (r *Runner) AllFiles(ctx context.Context, sha string) ([]string, error) {
	out, err := r.Run(ctx, "ls-tree", "-r", "-z", "--name-only", "--full-tree", sha)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(string(out), func(c rune) bool { return c == 0 }), nil
}

// ListFiles lists files directly inside dir ("." for the root) at commit sha.
// A directory that does not exist there has no files.
func (r *Runner) ListFiles(ctx context.Context, sha, dir string) ([]string, error) {
	args := []string{"ls-tree", "-z", "--full-tree", sha}
	if dir != "." && dir != "" {
		args = append(args, "--", strings.TrimSuffix(dir, "/")+"/")
	}
	out, err := r.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range strings.Split(string(out), "\x00") {
		// "<mode> <type> <object>\t<path>"
		meta, name, ok := strings.Cut(e, "\t")
		if f := strings.Fields(meta); ok && len(f) == 3 && f[1] == "blob" {
			files = append(files, name)
		}
	}
	return files, nil
}
