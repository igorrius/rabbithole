package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/moved"
	"github.com/igorrius/rabbithole/internal/store"
)

func (s *Server) discussionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/discussions", s.handleDiscussions)
	mux.HandleFunc("POST /api/discussions/check", s.handleCheckDiscussions)
	mux.HandleFunc("PUT /api/discussions/{id}/resolved", s.handleResolve)
	mux.HandleFunc("POST /api/discussions/{id}/replies", s.handleReply)
}

// discussion is one of the merge request with what is known about it here.
type discussion struct {
	forge.Discussion
	// Resolvable: it can be resolved, and opened again.
	Resolvable bool `json:"resolvable"`
	// Check is what the guide says about it for this commit, or nil.
	Check *store.Check `json:"check,omitempty"`
}

func (d discussion) state() store.DiscussionState {
	return store.DiscussionState{ID: d.ID, Notes: len(d.Notes)}
}

type discussionsResp struct {
	Discussions []discussion `json:"discussions"`
	// Off: there is no merge request to ask about.
	Off bool `json:"off,omitempty"`
	// Problem says why they could not be read.
	Problem string `json:"problem,omitempty"`
	// Settled: comments of this review were settled or opened, as their discussions were.
	Settled bool `json:"settled,omitempty"`
}

// handleDiscussions returns what people have written in the merge request, at its
// places in this version. A failure is an answer, too: the review goes on without them.
func (s *Server) handleDiscussions(w http.ResponseWriter, r *http.Request) {
	resp := discussionsResp{Discussions: []discussion{}, Off: s.d.Request == nil}
	if s.d.Request != nil {
		list, settled, err := s.discussions(r.Context())
		if err != nil {
			resp.Problem = err.Error()
		}
		resp.Discussions, resp.Settled = append(resp.Discussions, list...), settled
	}
	writeJSON(w, http.StatusOK, resp)
}

// discussions reads those of the merge request; general ones come first. settled tells
// that comments of the review have followed theirs.
func (s *Server) discussions(ctx context.Context) (out []discussion, settled bool, err error) {
	list, err := s.d.Request.Discussions(ctx)
	if err != nil {
		return nil, false, err
	}
	own, err := s.d.Store.ListComments(ctx, s.key, s.d.Res.HeadSHA)
	if err != nil {
		return nil, false, err
	}
	checks, err := s.d.Store.DiscussionChecks(ctx, s.key, s.d.Res.HeadSHA)
	if err != nil {
		return nil, false, err
	}
	mine := map[string]store.Comment{}
	for _, c := range own {
		if c.Sent != nil {
			mine[noteOf(c.Sent.Link)] = c
		}
	}
	for _, d := range list {
		s.placeDiscussion(ctx, &d)
		x := discussion{Discussion: d, Resolvable: d.Thread != ""}
		x.Check = checks[x.state()]
		if c, ok := mine[noteOf(d.Notes[0].Link)]; ok {
			x.Comment = c.ID
			if x.Resolvable {
				changed, err := s.followResolved(ctx, c, d.Resolved)
				if err != nil {
					return nil, false, err
				}
				settled = settled || changed
			}
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b discussion) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
	return out, settled, nil
}

// followResolved settles a comment when its discussion was resolved, and opens it when that
// was opened again. Only a change counts, so the reviewer can decide otherwise here.
func (s *Server) followResolved(ctx context.Context, c store.Comment, resolved bool) (bool, error) {
	changed, err := s.d.Store.SeeResolved(ctx, c.ID, resolved)
	if err != nil || !changed || c.Settled == resolved {
		return false, err
	}
	return true, s.d.Store.SettleComment(ctx, c.ID, s.d.Res.HeadSHA, resolved)
}

// one finds the discussion a request is about; otherwise it has answered.
func (s *Server) one(w http.ResponseWriter, r *http.Request) (discussion, bool) {
	if s.d.Request == nil {
		http.NotFound(w, r)
		return discussion{}, false
	}
	list, _, err := s.discussions(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return discussion{}, false
	}
	for _, d := range list {
		if d.ID == r.PathValue("id") {
			return d, true
		}
	}
	http.Error(w, "the discussion is not there any more", http.StatusNotFound)
	return discussion{}, false
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Resolved bool `json:"resolved"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	d, ok := s.one(w, r)
	if !ok {
		return
	}
	if !d.Resolvable {
		http.Error(w, "this discussion cannot be resolved", http.StatusConflict)
		return
	}
	if d.Resolved != in.Resolved {
		if err := s.d.Request.Resolve(r.Context(), d.Discussion, in.Resolved); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if in.Body = strings.TrimSpace(in.Body); in.Body == "" {
		http.Error(w, "the reply is empty", http.StatusBadRequest)
		return
	}
	in.Body = asText(in.Body)
	// A closed page does not stop it halfway, as with comments.
	ctx, done := s.d.Outbox.open(r.Context())
	defer done()
	d, ok := s.one(w, r)
	if !ok {
		return
	}
	reply := unclear{d.ID, in.Body}
	if from, tried := s.d.Outbox.tried[reply]; tried && slices.ContainsFunc(d.Notes[min(from, len(d.Notes)):], func(n forge.Note) bool { return sameText(n.Body, in.Body) }) {
		delete(s.d.Outbox.tried, reply)
		w.WriteHeader(http.StatusNoContent) // that try has arrived after all
		return
	}
	if err := s.d.Request.Reply(ctx, d.Discussion, in.Body); err != nil {
		if _, tried := s.d.Outbox.tried[reply]; !tried && forge.Unclear(err) {
			s.d.Outbox.tried[reply] = len(d.Notes)
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	delete(s.d.Outbox.tried, reply)
	w.WriteHeader(http.StatusNoContent)
}

// noteOf names a message by its link. The rest of the link may differ: people write the
// name of a project in capital letters or not.
func noteOf(link string) string {
	if _, note, ok := strings.Cut(link, "#"); ok {
		return note
	}
	return link
}

type checkDiscussionsResp struct {
	Problem string `json:"problem,omitempty"` // see guideProblem
	Detail  string `json:"detail,omitempty"`
}

// handleCheckDiscussions asks the guide which open discussions are dealt with. It only
// proposes: nothing is resolved. This is the only place where texts of other people go to
// the model, and only because the reviewer has asked for it.
func (s *Server) handleCheckDiscussions(w http.ResponseWriter, r *http.Request) {
	if s.d.Request == nil {
		http.NotFound(w, r)
		return
	}
	var resp checkDiscussionsResp
	if err := s.checkDiscussions(r.Context()); err != nil {
		resp.Problem, resp.Detail = guideProblem(err), guideDetail(err)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) checkDiscussions(ctx context.Context) error {
	if s.guide == nil {
		return errNotSetUp
	}
	s.checking.Lock() // asked twice, it is paid for once
	defer s.checking.Unlock()
	list, _, err := s.discussions(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(d discussion) bool { return !d.Resolvable || d.Resolved || d.Check != nil })
	if len(list) == 0 {
		return nil
	}
	var asked []guidance.Commented
	for i, d := range list {
		var text strings.Builder
		for _, n := range d.Notes {
			fmt.Fprintf(&text, "%s: %s\n", n.Author, strings.TrimSpace(n.Body))
		}
		asked = append(asked, guidance.Commented{ID: int64(i), Path: d.Path, Line: d.Line, Changed: d.Outdated, Kind: "discussion", Body: text.String()})
	}
	set, err := s.guideSettings(ctx, guidance.KindOverview) // this needs the thorough model
	if err != nil {
		return err
	}
	ctx, cancel := s.untilStopped(ctx)
	defer cancel()
	got, err := s.guide.CheckDiscussions(ctx, asked, s.files, set)
	if errors.Is(err, guidance.ErrCheck) {
		got, err = s.guide.CheckDiscussions(ctx, asked, s.files, set) // a second try usually helps
	}
	if err != nil {
		return err
	}
	for i, d := range list {
		if err := s.d.Store.CheckDiscussion(ctx, s.key, d.state(), s.d.Res.HeadSHA, got[int64(i)]); err != nil {
			return err
		}
	}
	return nil
}

// placeDiscussion moves a discussion to where its line is now, or takes the line away.
func (s *Server) placeDiscussion(ctx context.Context, d *forge.Discussion) {
	deleted := d.Side == "old"
	if d.Line == 0 || deleted && d.Base == "" || d.Commit == s.d.Res.HeadSHA && (!deleted || d.Base == s.d.Res.MergeBaseSHA) {
		return
	}
	line := d.Line
	d.Line, d.Outdated = 0, true
	// The commits come from another server and become arguments of git.
	if !forge.IsCommit(d.Commit) || deleted && !forge.IsCommit(d.Base) {
		return
	}
	var p moved.Place
	var err error
	if deleted {
		p, err = s.followDeleted(ctx, d.Base, d.Commit, d.Path, line)
	} else {
		p, err = s.follow(ctx, d.Commit, d.Path, line)
	}
	if err != nil || p.Path == "" {
		return // the commit is gone, for example after a rebase, or the file is
	}
	if p.Moved {
		d.MovedFrom = d.Path
	}
	d.RenamedFrom = p.Was
	d.Path, d.Line, d.Outdated = p.Path, p.Line, !p.Same
}
