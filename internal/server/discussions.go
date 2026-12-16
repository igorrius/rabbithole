package server

import (
	"cmp"
	"context"
	"net/http"
	"regexp"
	"slices"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/forge"
)

type discussionsResp struct {
	Discussions []forge.Discussion `json:"discussions"`
	// Off: there is no merge request to ask about.
	Off bool `json:"off,omitempty"`
	// Problem says why they could not be read.
	Problem string `json:"problem,omitempty"`
}

// handleDiscussions returns what people have written in the merge request, at its
// places in this version. A failure is an answer, too: the review goes on without them.
func (s *Server) handleDiscussions(w http.ResponseWriter, r *http.Request) {
	resp := discussionsResp{Discussions: []forge.Discussion{}, Off: s.d.Request == nil}
	if s.d.Request != nil {
		list, err := s.d.Request.Discussions(r.Context())
		if err != nil {
			resp.Problem = err.Error()
		}
		mine := map[string]bool{}
		if own, err := s.d.Store.ListComments(r.Context(), s.key, s.d.Res.HeadSHA); err == nil {
			for _, c := range own {
				if c.Sent != nil {
					mine[c.Sent.Link] = true
				}
			}
		}
		for _, d := range list {
			d.Mine = mine[d.Notes[0].Link]
			s.placeDiscussion(r.Context(), &d)
			resp.Discussions = append(resp.Discussions, d)
		}
		// General ones have no path, so they come first.
		slices.SortStableFunc(resp.Discussions, func(a, b forge.Discussion) int {
			return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// The commits come from another server and become arguments of git.
var commitSHA = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

// placeDiscussion moves a discussion to where its line is now, or takes the line away.
func (s *Server) placeDiscussion(ctx context.Context, d *forge.Discussion) {
	if d.Line == 0 || d.Side != "new" || d.Commit == s.d.Res.HeadSHA {
		return
	}
	line := d.Line
	d.Line, d.Outdated = 0, true
	if !commitSHA.MatchString(d.Commit) {
		return
	}
	delta, err := s.since(ctx, d.Commit)
	if err != nil {
		return // the commit is gone, for example after a rebase
	}
	if path, now, same := diffparse.Follow(delta, d.Path, line); path != "" {
		d.Path, d.Line, d.Outdated = path, now, !same
	}
}
