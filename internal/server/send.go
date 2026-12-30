package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/store"
)

func (s *Server) sendRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/send", s.handlePreview)
	mux.HandleFunc("POST /api/send", s.handleSend)
}

// outgoing is a comment as it would be in the merge request.
type outgoing struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	// General: its line is not in the diff, so it goes there without one.
	General bool `json:"general"`
	// UpdatedAt is the version of the comment this is the text of.
	UpdatedAt time.Time `json:"updatedAt"`
	// There is what the merge request says now, for a comment that was edited here after
	// it was sent. Sending it replaces that.
	There string `json:"there,omitempty"`
	// Problem says why such a comment cannot be updated.
	Problem string `json:"problem,omitempty"`
}

// handlePreview returns the comments of the report as they would be sent; with
// translated=1 in the language of the report, which must be translated before.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	if s.d.Request == nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	list, err := s.comments(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	list = forReport(list)
	texts := make([]string, len(list))
	for i, c := range list {
		texts[i] = c.Body
	}
	if r.URL.Query().Get("translated") == "1" && s.guide != nil {
		eff, err := s.effective(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		missing := 0
		if texts, missing, err = s.guide.Translated(ctx, texts, eff.ReportLanguage); err != nil {
			writeErr(w, err)
			return
		}
		if missing > 0 {
			http.Error(w, "some comments are not translated yet", http.StatusConflict)
			return
		}
	}
	var there []forge.Discussion
	var problem error
	if slices.ContainsFunc(list, func(c store.Comment) bool { return c.Sent != nil && c.Sent.Changed }) {
		there, problem = s.d.Request.Discussions(ctx)
	}
	out := make([]outgoing, len(list))
	for i, c := range list {
		if c.Sent == nil || !c.Sent.Changed {
			general := s.lineOf(c) == nil
			out[i] = outgoing{ID: c.ID, Body: s.message(ctx, c, texts[i], general), General: general, UpdatedAt: c.UpdatedAt}
			continue
		}
		if out[i], err = s.update(ctx, c, texts[i], there, problem); err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

var errNotThere = errors.New("the comment was not found in the merge request; it may have been deleted there")

// update is a comment that was edited after it was sent. It stays where it is there, on
// its line or general, wherever the line is now.
func (s *Server) update(ctx context.Context, c store.Comment, text string, there []forge.Discussion, problem error) (outgoing, error) {
	o := outgoing{ID: c.ID, UpdatedAt: c.UpdatedAt}
	d := mine(there, c)
	if d == nil {
		o.General = s.lineOf(c) == nil
		o.Body, o.Problem = s.message(ctx, c, text, o.General), cmp.Or(problem, errNotThere).Error()
		return o, nil
	}
	o.General = d.Path == ""
	o.Body = s.message(ctx, c, text, o.General)
	if sameText(d.Notes[0].Body, o.Body) { // edited back, or there as well
		return o, s.d.Store.MarkSent(ctx, c.ID, c.Sent.Link, c.UpdatedAt)
	}
	o.There = d.Notes[0].Body
	return o, nil
}

// mine finds the discussion that began with a comment that was sent, or nil.
func mine(there []forge.Discussion, c store.Comment) *forge.Discussion {
	for i, d := range there {
		if noteOf(d.Notes[0].Link) == noteOf(c.Sent.Link) {
			return &there[i]
		}
	}
	return nil
}

// message is the text of a comment for the website: the kind, and for a general one the place.
func (s *Server) message(ctx context.Context, c store.Comment, text string, general bool) string {
	text = asText(strings.TrimSpace(text))
	kind := []rune(c.Kind)
	kind[0] = unicode.ToUpper(kind[0])
	head := "**" + string(kind) + ":**"
	if general {
		commit, path, line := s.written(ctx, c)
		head += fmt.Sprintf(" [`%s:%d`](%s)\n\n", path, line, s.d.Request.FileLink(commit, path, line))
	} else if block.MatchString(text) {
		head += "\n\n"
	} else {
		head += " "
	}
	return head + text
}

// written returns the commit, the file and the line a comment is about. For one whose line
// has changed they are those it was written for: there may be nothing of it in this version.
func (s *Server) written(ctx context.Context, c store.Comment) (commit, path string, line int) {
	commit, base, files := s.d.Res.HeadSHA, s.d.Res.MergeBaseSHA, s.files
	path, line = c.Path, c.Line
	if c.Outdated && (c.Side == "new" || c.BaseSHA != "") {
		commit, base = c.HeadSHA, c.BaseSHA
		if c.WrittenPath != "" {
			path, line = c.WrittenPath, c.WrittenLine
		}
		if c.Side == "old" {
			files, _ = s.between(ctx, base, commit)
		}
	}
	if c.Side == "old" {
		commit = base
		path, _ = oldPath(files, path)
	}
	return commit, path, line
}

var (
	// block is a text that begins with something Markdown knows at the start of a line only.
	block = regexp.MustCompile("^(?:```|~~~|[-*+] |[0-9]+[.)] |>|#{1,6} |\\||    |\t)")
	// action is a line that is an order to GitLab: "/close" would close the merge request
	// and be gone from the text.
	action = regexp.MustCompile(`^/[A-Za-z][A-Za-z_]*(?:\s|$)`)
	fence  = regexp.MustCompile("^ {0,3}(```+|~~~+)")
)

// asText makes a text say what it says and do nothing. People see the same.
func asText(text string) string {
	lines := strings.Split(text, "\n")
	open := ""
	for i, l := range lines {
		if m := fence.FindStringSubmatch(l); m != nil {
			switch {
			case open == "":
				open = m[1]
			case strings.HasPrefix(m[1], open):
				open = ""
			}
			continue
		}
		if open == "" && action.MatchString(l) {
			lines[i] = `\` + l
		}
	}
	return strings.Join(lines, "\n")
}

// lineOf finds the line of a comment in the diff, where the website can show it, or nil.
func (s *Server) lineOf(c store.Comment) *forge.Line {
	i, ok := s.byPath[c.Path]
	if !ok || c.Outdated {
		return nil
	}
	f := s.files[i]
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if (c.Side == "new" && l.NewNo == c.Line) || (c.Side == "old" && l.OldNo == c.Line && l.NewNo == 0) {
				at := &forge.Line{Head: s.d.Res.HeadSHA, OldPath: f.OldPath, NewPath: f.NewPath, OldNo: l.OldNo, NewNo: l.NewNo, Base: s.d.Res.MergeBaseSHA}
				if at.OldPath == "" { // a new file
					at.OldPath = at.NewPath
				}
				if at.NewPath == "" { // a deleted one
					at.NewPath = at.OldPath
				}
				at.Against = func(ctx context.Context, base string) (*forge.Line, error) { return s.against(ctx, *at, base) }
				return at
			}
		}
	}
	return nil
}

// against finds a line of this diff in that between another base and the same head.
func (s *Server) against(ctx context.Context, l forge.Line, base string) (*forge.Line, error) {
	none := errors.New("the line is not in the changes of the merge request, which compares with another commit")
	if !forge.IsCommit(base) {
		return nil, none
	}
	files, err := s.between(ctx, base, l.Head)
	if err != nil {
		return nil, none
	}
	l.Base = base
	if l.NewNo == 0 {
		moves, err := s.between(ctx, s.d.Res.MergeBaseSHA, base)
		if err != nil {
			return nil, none
		}
		path, no, same := diffparse.Follow(moves, l.OldPath, l.OldNo)
		i := slices.IndexFunc(files, func(f diffparse.FileDiff) bool { return path != "" && f.OldPath == path })
		if !same || i < 0 || !deletes(files[i], no) {
			return nil, none
		}
		l.OldPath, l.NewPath, l.OldNo = path, files[i].Path(), no
		return &l, nil
	}
	i := slices.IndexFunc(files, func(f diffparse.FileDiff) bool { return f.NewPath == l.NewPath })
	if i < 0 {
		return nil, none
	}
	f := files[i]
	l.OldPath, l.OldNo = cmp.Or(f.OldPath, f.NewPath), l.NewNo
	for _, h := range f.Hunks {
		if l.NewNo < h.NewStart {
			break
		}
		for _, x := range h.Lines {
			if x.NewNo == l.NewNo {
				l.OldNo = x.OldNo
				return &l, nil
			}
		}
		l.OldNo = l.NewNo - (h.NewStart + h.NewLines) + h.OldStart + h.OldLines
	}
	return &l, nil
}

type sendResult struct {
	ID   int64  `json:"id"`
	Link string `json:"link,omitempty"`
	// Updated: it was there before, and says the new text now.
	Updated bool   `json:"updated,omitempty"`
	Error   string `json:"error,omitempty"`
}

// handleSend writes the chosen comments to the merge request, with the texts the
// reviewer has seen. One that is there already is not sent again; if it was edited here
// since, its text there is replaced.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if s.d.Request == nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Comments []outgoing `json:"comments"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	// A closed page does not stop it halfway: what was sent has to be remembered.
	ctx, done := s.d.Outbox.open(r.Context())
	defer done()

	list, err := s.comments(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	byID := map[int64]store.Comment{}
	for _, c := range list {
		byID[c.ID] = c
	}
	// An earlier try may have arrived although its answer did not.
	there, err := s.d.Request.Discussions(ctx)
	if err != nil {
		http.Error(w, "nothing was sent: "+err.Error(), http.StatusBadGateway)
		return
	}
	all := slices.Clone(there)
	// Those that are known to be another comment of the review do not count.
	there = slices.DeleteFunc(there, func(d forge.Discussion) bool {
		return slices.ContainsFunc(list, func(c store.Comment) bool { return c.Sent != nil && noteOf(c.Sent.Link) == noteOf(d.Notes[0].Link) })
	})
	for i := range there {
		s.placeDiscussion(ctx, &there[i])
	}
	results := []sendResult{}
	var stop error
	for _, x := range in.Comments {
		c, ok := byID[x.ID]
		version := x.UpdatedAt // it may have been edited after the reviewer has looked
		if version.IsZero() {
			version = c.UpdatedAt
		}
		res := sendResult{ID: x.ID}
		switch {
		case !ok:
			res.Error = "the comment is not there any more"
		case strings.TrimSpace(x.Body) == "":
			res.Error = "the comment is empty"
		case c.Sent != nil && !c.Sent.Changed:
			res.Link = c.Sent.Link
		case stop != nil:
			res.Error = "not sent, because of the problem before"
		case c.Sent != nil:
			if err := s.edit(ctx, mine(all, c), x); err != nil {
				res.Error = err.Error()
				if !errors.Is(err, forge.ErrRefused) && !errors.Is(err, errOutdated) && !errors.Is(err, errNotThere) {
					stop = err
				}
				break
			}
			res.Link, res.Updated = c.Sent.Link, true
			if err := s.d.Store.MarkSent(ctx, c.ID, res.Link, version); err != nil {
				res.Error = "updated, but that could not be saved here: " + err.Error()
				stop = err
			}
		default:
			line := s.lineOf(c)
			if at := find(there, x.Body, line); at >= 0 {
				res.Link = there[at].Notes[0].Link
				there = slices.Delete(there, at, at+1)
			} else {
				res.Link, err = s.d.Request.Send(ctx, forge.Message{Body: x.Body, Line: line, Thread: c.Kind == "blocker" || c.Kind == "question"})
			}
			if err != nil {
				res.Error = err.Error()
				if !errors.Is(err, forge.ErrRefused) {
					stop = err // the next ones would fail, too
				}
				err = nil
				break
			}
			c.Sent = &store.Sent{Link: res.Link}
			byID[c.ID] = c
			if err := s.d.Store.MarkSent(ctx, c.ID, res.Link, version); err != nil {
				res.Error = "sent, but that could not be saved here: " + err.Error()
				stop = err
			}
		}
		results = append(results, res)
	}
	writeJSON(w, http.StatusOK, results)
}

var errOutdated = errors.New("the comment has changed there meanwhile: open this window again to see how it is now")

// edit replaces the text of a comment there, if it is still the one the reviewer has seen.
func (s *Server) edit(ctx context.Context, d *forge.Discussion, x outgoing) error {
	switch {
	case d == nil:
		return errNotThere
	case sameText(d.Notes[0].Body, x.Body): // an earlier try has arrived
		return nil
	case !sameText(d.Notes[0].Body, x.There):
		return errOutdated
	}
	return s.d.Request.Edit(ctx, *d, x.Body)
}

// find returns the place of a message that is in the merge request already, or -1.
func find(there []forge.Discussion, body string, line *forge.Line) int {
	return slices.IndexFunc(there, func(d forge.Discussion) bool {
		if !sameText(d.Notes[0].Body, body) || d.Outdated {
			return false
		}
		switch {
		case line == nil:
			return d.Path == "" && d.Line == 0
		case line.NewNo == 0:
			return d.Path == line.NewPath && d.Side == "old" && d.Line == line.OldNo
		}
		return d.Path == line.NewPath && d.Side == "new" && d.Line == line.NewNo
	})
}

func sameText(a, b string) bool {
	plain := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return plain(a) == plain(b)
}
