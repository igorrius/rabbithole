package gitx

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Range is the user-supplied base/head pair; empty fields mean "default".
type Range struct {
	BaseRef, HeadRef string
	// BaseAt, if set, is a revision to compare with instead of BaseRef, which stays the
	// name of the base: the branch as it was before the change was merged into it.
	BaseAt string
	// Single: only HeadRef was named. All of a branch is meant, and of anything else that commit.
	Single bool
	// Uncommitted: the head is HEAD with everything in the working copy that is not committed.
	Uncommitted bool
}

// ParseRange parses "", "a..b", "a...b" or a single branch or revision.
func ParseRange(arg string) (Range, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return Range{}, nil
	}
	sep := ".."
	if strings.Contains(arg, "...") {
		sep = "..."
	}
	if base, head, ok := strings.Cut(arg, sep); ok {
		if base == "" || head == "" {
			return Range{}, fmt.Errorf("invalid range %q: both base and head are required", arg)
		}
		return Range{BaseRef: base, HeadRef: head}, nil
	}
	return Range{HeadRef: arg, Single: true}, nil
}

// Resolved is a range resolved to commits with MR (three-dot) semantics.
type Resolved struct {
	BaseRef, HeadRef, BaseAt       string
	BaseSHA, MergeBaseSHA, HeadSHA string
	Warnings                       []string
	// Uncommitted says that the working copy belongs to the review. If it differs from
	// Commit, which is what HeadRef names, HeadSHA is a Snapshot on top of it.
	Uncommitted bool
	Commit      string
	// Unread: the working copy could not be read, so its changes are missing.
	Unread bool
	// About is set by those who know more than git does; it stays with the review when new commits come.
	About About
}

// About tells where a change comes from.
type About struct {
	// Name is how people call the head, instead of its ref, Link where it can be seen; both may be empty.
	Name, Link string
	// Service is what has the request: GitLab or GitHub.
	Service string
	// Notes to show next to the review.
	Notes []string
}

// BaseRev is the revision the change is compared with.
func (r Resolved) BaseRev() string { return cmp.Or(r.BaseAt, r.BaseRef) }

// HasUncommitted tells whether the review shows something that is not committed.
func (r Resolved) HasUncommitted() bool { return r.Uncommitted && r.HeadSHA != r.Commit }

// Range is what r was made of, with the names found meanwhile.
func (r Resolved) Range() Range {
	return Range{BaseRef: r.BaseRef, HeadRef: r.HeadRef, BaseAt: r.BaseAt, Uncommitted: r.Uncommitted}
}

// HeadName is how people call the head of the review.
func (r Resolved) HeadName() string {
	if r.About.Name != "" {
		return r.About.Name
	}
	return r.HeadRef
}

// AllWarnings are those of git and the notes.
func (r Resolved) AllWarnings() []string { return slices.Concat(r.Warnings, r.About.Notes) }

// Resolve fills defaults, optionally fetches remotes referenced by the range,
// and computes the merge-base. fetching, if set, is told about every fetch.
func Resolve(ctx context.Context, r *Runner, rg Range, fetch bool, fetching func(remote string)) (Resolved, error) {
	res := Resolved{BaseRef: rg.BaseRef, HeadRef: rg.HeadRef, BaseAt: rg.BaseAt, Uncommitted: rg.Uncommitted}
	if res.HeadRef == "" {
		res.HeadRef = "HEAD"
	}
	if _, err := r.RevParse(ctx, "HEAD"); err != nil && (rg == (Range{}) || rg.Uncommitted) {
		return res, errors.New("this repository has no commits yet, so there is nothing to compare with; make the first one, then change something")
	}
	fetched := map[string]bool{}
	fetchFor := func(ref string) {
		if !fetch {
			return
		}
		remotes, _ := r.Remotes(ctx)
		for _, rem := range remotes {
			if !strings.HasPrefix(ref, rem+"/") || fetched[rem] {
				continue
			}
			fetched[rem] = true
			if fetching != nil {
				fetching(rem)
			}
			if err := r.Fetch(ctx, rem); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("fetch failed for %s, using local refs: %v", rem, err))
			}
		}
	}
	fetchFor(res.HeadRef) // only then it is known whether it is a branch
	if rg.Single && !r.isBranch(ctx, res.HeadRef) {
		res.BaseRef = res.HeadRef + "^"
	}
	if res.BaseRef == "" {
		b, err := r.DefaultBase(ctx)
		if err != nil {
			return res, err
		}
		res.BaseRef = b
	}
	fetchFor(res.BaseRef)
	var err error
	// The head first: of a single revision the base is derived.
	if res.HeadSHA, err = r.RevParse(ctx, res.HeadRef); err != nil {
		return res, err
	}
	if res.BaseSHA, err = r.RevParse(ctx, res.BaseRev()); err != nil {
		if res.BaseRev() == res.HeadRef+"^" {
			return res, fmt.Errorf("%s is the first commit, there is nothing before it to compare with", res.HeadRef)
		}
		return res, err
	}
	if res.MergeBaseSHA, err = r.MergeBase(ctx, res.BaseSHA, res.HeadSHA); err != nil {
		return res, fmt.Errorf("no common ancestor between %s and %s: %w", res.BaseRef, res.HeadRef, err)
	}
	res.Commit = res.HeadSHA
	if rg.Uncommitted {
		snap, err := r.Snapshot(ctx, res.Commit)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("changes you have not committed are not shown: %v", err))
			res.Unread = true
			return res, nil
		}
		res.HeadSHA = snap.SHA
		res.Warnings = append(res.Warnings, snap.Warnings...)
	}
	return res, nil
}
