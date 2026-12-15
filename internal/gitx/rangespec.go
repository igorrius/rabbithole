package gitx

import (
	"context"
	"fmt"
	"strings"
)

// Range is the user-supplied base/head pair; empty fields mean "default".
type Range struct {
	BaseRef, HeadRef string
}

// ParseRange parses "", "a..b", "a...b" or a single revision "sha" (= "sha^..sha").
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
	return Range{BaseRef: arg + "^", HeadRef: arg}, nil
}

// Resolved is a range resolved to commits with MR (three-dot) semantics.
type Resolved struct {
	BaseRef, HeadRef               string
	BaseSHA, MergeBaseSHA, HeadSHA string
	Warnings                       []string
}

// Resolve fills defaults, optionally fetches remotes referenced by the range,
// and computes the merge-base. fetching, if set, is told about every fetch.
func Resolve(ctx context.Context, r *Runner, rg Range, fetch bool, fetching func(remote string)) (Resolved, error) {
	res := Resolved{BaseRef: rg.BaseRef, HeadRef: rg.HeadRef}
	if res.HeadRef == "" {
		res.HeadRef = "HEAD"
	}
	if res.BaseRef == "" {
		b, err := r.DefaultBase(ctx)
		if err != nil {
			return res, err
		}
		res.BaseRef = b
	}
	if fetch {
		remotes, _ := r.Remotes(ctx)
		for _, rem := range remotes {
			if strings.HasPrefix(res.BaseRef, rem+"/") || strings.HasPrefix(res.HeadRef, rem+"/") {
				if fetching != nil {
					fetching(rem)
				}
				if err := r.Fetch(ctx, rem); err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("fetch failed for %s, using local refs: %v", rem, err))
				}
			}
		}
	}
	var err error
	if res.BaseSHA, err = r.RevParse(ctx, res.BaseRef); err != nil {
		return res, err
	}
	if res.HeadSHA, err = r.RevParse(ctx, res.HeadRef); err != nil {
		return res, err
	}
	if res.MergeBaseSHA, err = r.MergeBase(ctx, res.BaseSHA, res.HeadSHA); err != nil {
		return res, fmt.Errorf("no common ancestor between %s and %s: %w", res.BaseRef, res.HeadRef, err)
	}
	return res, nil
}
