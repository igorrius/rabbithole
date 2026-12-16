package gitx

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Heads resolves several revisions with one git process. It is cheap enough to
// be called every few seconds.
func (r *Runner) Heads(ctx context.Context, revs ...string) ([]string, error) {
	args := []string{"rev-parse"}
	for _, rev := range revs {
		args = append(args, rev+"^{commit}")
	}
	out, err := r.runTrim(ctx, args...)
	if err != nil {
		return nil, err
	}
	shas := strings.Fields(out)
	if len(shas) != len(revs) {
		return nil, fmt.Errorf("git rev-parse returned %d commits for %d revisions", len(shas), len(revs))
	}
	return shas, nil
}

// Branch is the branch HEAD is on, or "" for a detached HEAD.
func (r *Runner) Branch(ctx context.Context) string {
	b, err := r.runTrim(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	return b
}

// Subjects returns the first lines of the messages of commits that are in "to"
// but not in "from", the newest first, and their total number.
func (r *Runner) Subjects(ctx context.Context, from, to string, limit int) ([]string, int, error) {
	n, err := r.runTrim(ctx, "rev-list", "--count", from+".."+to)
	if err != nil {
		return nil, 0, err
	}
	total, err := strconv.Atoi(n)
	if err != nil || total == 0 {
		return nil, 0, err
	}
	out, err := r.runTrim(ctx, "log", "--format=%s", "-n", strconv.Itoa(limit), from+".."+to)
	if err != nil {
		return nil, 0, err
	}
	return strings.Split(out, "\n"), total, nil
}

// RemotesOf returns the remotes whose branches a range refers to.
func (r *Runner) RemotesOf(ctx context.Context, refs ...string) []string {
	remotes, _ := r.Remotes(ctx)
	var out []string
	for _, rem := range remotes {
		for _, ref := range refs {
			if strings.HasPrefix(ref, rem+"/") {
				out = append(out, rem)
				break
			}
		}
	}
	return out
}

// Earlier returns the files of up to limit changes before a commit, the latest
// first. A merged branch counts as one change.
func (r *Runner) Earlier(ctx context.Context, sha string, limit int) ([][]string, error) {
	const start = "\x01" // no path has it
	out, err := r.Run(ctx, "-c", "core.quotePath=false", "log", "-m", "--first-parent", "--no-renames", "--name-only", "--format=tformat:%x01", "-n", strconv.Itoa(limit), sha)
	if err != nil {
		return nil, err
	}
	var all [][]string
	for part := range strings.SplitSeq(string(out), start) {
		var files []string
		for l := range strings.SplitSeq(part, "\n") {
			if l != "" {
				files = append(files, l)
			}
		}
		if len(files) > 0 {
			all = append(all, files)
		}
	}
	return all, nil
}
