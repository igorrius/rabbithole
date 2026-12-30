package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/moved"
	"github.com/igorrius/rabbithole/internal/store"
)

// since returns what has changed from an earlier head commit to this one.
func (s *Server) since(ctx context.Context, from string) ([]diffparse.FileDiff, error) {
	return s.between(ctx, from, s.d.Res.HeadSHA)
}

// between returns the diff of two commits.
func (s *Server) between(ctx context.Context, from, to string) ([]diffparse.FileDiff, error) {
	s.deltasMu.Lock()
	defer s.deltasMu.Unlock()
	key := from + ".." + to
	if d, ok := s.deltas[key]; ok {
		return d, nil
	}
	raw, err := s.d.Git.Diff(ctx, from, to)
	if err != nil {
		return nil, err
	}
	d, err := diffparse.Parse(raw)
	if err != nil {
		return nil, err
	}
	if s.deltas == nil {
		s.deltas = map[string][]diffparse.FileDiff{}
	}
	s.deltas[key] = d
	return d, nil
}

// comments returns the comments of the review at their places in this version.
func (s *Server) comments(ctx context.Context) ([]store.Comment, error) {
	list, err := s.d.Store.ListComments(ctx, s.key, s.d.Res.HeadSHA)
	if err != nil {
		return nil, err
	}
	for i := range list {
		s.place(ctx, &list[i])
	}
	slices.SortStableFunc(list, func(a, b store.Comment) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line)) })
	return list, nil
}

// place moves a comment made for an earlier commit to where its line is now.
func (s *Server) place(ctx context.Context, c *store.Comment) {
	c.Outdated = c.HeadSHA != s.d.Res.HeadSHA
	if !c.Outdated {
		return
	}
	var p moved.Place
	var err error
	if c.Side == "new" {
		p, err = s.follow(ctx, c.HeadSHA, c.Path, c.Line)
	} else {
		p, err = s.followDeleted(ctx, c.BaseSHA, c.HeadSHA, c.Path, c.Line)
	}
	if err != nil {
		return // the commit is gone, for example after a rebase
	}
	c.WrittenPath, c.WrittenLine = c.Path, c.Line
	if p.Moved {
		c.MovedFrom = c.Path
	}
	c.RenamedFrom = p.Was
	if p.Path != "" {
		c.Path, c.Line = p.Path, p.Line
	}
	c.Outdated = !p.Same
}

// follow finds a line of an earlier head commit in this one. A function that was
// moved or renamed takes its lines along.
func (s *Server) follow(ctx context.Context, from, path string, line int) (moved.Place, error) {
	d, err := s.since(ctx, from)
	if err != nil {
		return moved.Place{}, err
	}
	read := func(sha string) func(string) *moved.File {
		return func(p string) *moved.File { return s.outline(ctx, sha, p) }
	}
	return moved.Versions{Delta: d, Old: read(from), New: read(s.d.Res.HeadSHA)}.Find(path, line), nil
}

var errNoBase = errors.New("it is not known what the commit was compared with")

// followDeleted finds a deleted line of an earlier version: base and head are what was
// compared then, path is that of the file in head, unless it was deleted. It is the same
// only if this version deletes it, too.
func (s *Server) followDeleted(ctx context.Context, base, head, path string, line int) (moved.Place, error) {
	if base == "" {
		return moved.Place{}, errNoBase
	}
	then, err := s.between(ctx, base, head)
	if err != nil {
		return moved.Place{}, err
	}
	was, _ := oldPath(then, path)
	now, err := s.between(ctx, base, s.d.Res.MergeBaseSHA)
	if err != nil {
		return moved.Place{}, err
	}
	to, at, same := diffparse.Follow(now, was, line)
	if to == "" {
		return moved.Place{}, nil
	}
	for _, f := range s.files {
		if f.OldPath == to {
			return moved.Place{Path: f.Path(), Line: at, Same: same && deletes(f, at)}, nil
		}
	}
	return moved.Place{Path: to, Line: at}, nil
}

// oldPath returns the path a changed file had before.
func oldPath(files []diffparse.FileDiff, path string) (string, bool) {
	for _, f := range files {
		if f.Path() == path && f.OldPath != "" {
			return f.OldPath, true
		}
	}
	return path, false
}

func deletes(f diffparse.FileDiff, line int) bool {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.OldNo == line {
				return l.NewNo == 0
			}
		}
	}
	return false
}

// outline reads what a file of a commit declares, or returns nil if that is not known.
func (s *Server) outline(ctx context.Context, sha, path string) *moved.File {
	o, ok := s.d.Analyzer.(analyzer.Outlining)
	if !ok {
		return nil
	}
	s.deltasMu.Lock()
	defer s.deltasMu.Unlock()
	key := sha + ":" + path
	if f, ok := s.outlines[key]; ok {
		return f
	}
	src, err := s.d.Git.Show(ctx, sha, path)
	if ctx.Err() != nil {
		return nil // nothing is learned of the file
	}
	var f *moved.File
	if err == nil {
		if decls := o.Outline(path, src); decls != nil {
			f = &moved.File{Lines: strings.Split(string(src), "\n"), Decls: decls}
		}
	}
	if s.outlines == nil {
		s.outlines = map[string]*moved.File{}
	}
	s.outlines[key] = f
	return f
}

type checkResp struct {
	Comments []store.Comment `json:"comments"`
	Problem  string          `json:"problem,omitempty"` // see guideProblem
	Detail   string          `json:"detail,omitempty"`
}

// handleCheck asks the guide which comments the new commits have settled. Only
// those are asked about that have no answer for this commit yet.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var resp checkResp
	if err := s.check(ctx); err != nil {
		resp.Problem, resp.Detail = guideProblem(err), guideDetail(err)
	}
	list, err := s.comments(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp.Comments = list
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) check(ctx context.Context) error {
	if s.guide == nil {
		return errNotSetUp
	}
	s.checking.Lock() // asked twice, it is paid for once
	defer s.checking.Unlock()
	list, err := s.comments(ctx)
	if err != nil {
		return err
	}
	byHead := map[string][]guidance.Commented{}
	asked := map[int64]time.Time{} // the versions of the texts
	for _, c := range list {
		if c.HeadSHA == s.d.Res.HeadSHA || c.Settled || c.Check != nil || c.Kind == "note" {
			continue
		}
		asked[c.ID] = c.UpdatedAt
		byHead[c.HeadSHA] = append(byHead[c.HeadSHA], guidance.Commented{ID: c.ID, Path: c.Path, Line: c.Line, Changed: c.Outdated, Kind: c.Kind, Body: c.Body})
	}
	if len(byHead) == 0 {
		return nil
	}
	set, err := s.guideSettings(ctx, guidance.KindOverview) // this needs the thorough model
	if err != nil {
		return err
	}
	ctx, cancel := s.untilStopped(ctx)
	defer cancel()
	for head, comments := range byHead {
		d, err := s.since(ctx, head)
		if err != nil {
			d = s.files // the earlier commit is gone: the whole change has to do
		}
		got := map[int64]store.Check{}
		if err == nil && len(d) == 0 { // nothing has changed, so nothing is fixed
			for _, c := range comments {
				got[c.ID] = store.Check{Status: store.StatusOpen, By: store.ByGuide}
			}
		} else if got, err = s.guide.Check(ctx, comments, d, set); errors.Is(err, guidance.ErrCheck) {
			got, err = s.guide.Check(ctx, comments, d, set) // a second try usually helps
		}
		if err != nil {
			return err
		}
		// Meanwhile the reviewer may have changed, deleted or decided about a comment.
		now, err := s.d.Store.ListComments(ctx, s.key, s.d.Res.HeadSHA)
		if err != nil {
			return err
		}
		for _, c := range now {
			check, ok := got[c.ID]
			if !ok || c.Check != nil || !c.UpdatedAt.Equal(asked[c.ID]) {
				continue
			}
			if err := s.d.Store.SetCheck(ctx, c.ID, s.d.Res.HeadSHA, check); err != nil {
				return err
			}
		}
	}
	return nil
}

// untilStopped returns a context that also ends when rabbithole stops.
func (s *Server) untilStopped(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-s.guideDone:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func (s *Server) handleSettle(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Settled bool `json:"settled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.d.Store.SettleComment(r.Context(), id, s.d.Res.HeadSHA, in.Settled); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// forReport returns the comments that still say something to the author.
func forReport(list []store.Comment) []store.Comment {
	return slices.DeleteFunc(list, func(c store.Comment) bool { return c.Settled })
}
