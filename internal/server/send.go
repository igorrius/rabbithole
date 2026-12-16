package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"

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
	out := make([]outgoing, len(list))
	for i, c := range list {
		line := s.lineOf(c)
		out[i] = outgoing{ID: c.ID, Body: s.message(c, texts[i], line == nil), General: line == nil}
	}
	writeJSON(w, http.StatusOK, out)
}

// message is the text of a comment for the website: the kind, and for a general one the place.
func (s *Server) message(c store.Comment, text string, general bool) string {
	kind := []rune(c.Kind)
	kind[0] = unicode.ToUpper(kind[0])
	head := "**" + string(kind) + ":**"
	if general {
		commit, path := s.d.Res.HeadSHA, c.Path
		if c.Side == "old" {
			commit = s.d.Res.MergeBaseSHA
			if i, ok := s.byPath[path]; ok && s.files[i].OldPath != "" {
				path = s.files[i].OldPath
			}
		}
		head += fmt.Sprintf(" [`%s:%d`](%s)\n\n", path, c.Line, s.d.Request.FileLink(commit, path, c.Line))
	} else {
		head += " "
	}
	return head + strings.TrimSpace(text)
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
				at := &forge.Line{Head: s.d.Res.HeadSHA, OldPath: f.OldPath, NewPath: f.NewPath, OldNo: l.OldNo, NewNo: l.NewNo}
				if at.OldPath == "" { // a new file
					at.OldPath = at.NewPath
				}
				if at.NewPath == "" { // a deleted one
					at.NewPath = at.OldPath
				}
				return at
			}
		}
	}
	return nil
}

type sendResult struct {
	ID    int64  `json:"id"`
	Link  string `json:"link,omitempty"`
	Error string `json:"error,omitempty"`
}

// handleSend writes the chosen comments to the merge request, with the texts the
// reviewer has seen. One that is there already is not sent again.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if s.d.Request == nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Comments []struct {
			ID   int64  `json:"id"`
			Body string `json:"body"`
		} `json:"comments"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	// A closed page does not stop it halfway: what was sent has to be remembered.
	ctx, cancel := s.untilStopped(context.WithoutCancel(r.Context()))
	defer cancel()
	s.sending.Lock()
	defer s.sending.Unlock()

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
	results := []sendResult{}
	var stop error
	for _, x := range in.Comments {
		c, ok := byID[x.ID]
		res := sendResult{ID: x.ID}
		switch {
		case !ok:
			res.Error = "the comment is not there any more"
		case strings.TrimSpace(x.Body) == "":
			res.Error = "the comment is empty"
		case c.Sent != nil:
			res.Link = c.Sent.Link
		case stop != nil:
			res.Error = "not sent, because of the problem before"
		default:
			line := s.lineOf(c)
			if res.Link = find(there, x.Body, line); res.Link == "" {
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
			if err := s.d.Store.MarkSent(ctx, c.ID, res.Link, c.UpdatedAt); err != nil {
				res.Error = "sent, but that could not be saved here: " + err.Error()
				stop = err
			}
		}
		results = append(results, res)
	}
	writeJSON(w, http.StatusOK, results)
}

// find returns the link of a message that is in the merge request already, or "".
func find(there []forge.Discussion, body string, line *forge.Line) string {
	same := func(a, b string) bool {
		return strings.TrimSpace(strings.ReplaceAll(a, "\r\n", "\n")) == strings.TrimSpace(strings.ReplaceAll(b, "\r\n", "\n"))
	}
	for _, d := range there {
		path, no := "", 0
		if line != nil {
			if path, no = line.NewPath, line.NewNo; no == 0 {
				no = line.OldNo
			}
		}
		if d.Path == path && d.Line == no && same(d.Notes[0].Body, body) {
			return d.Notes[0].Link
		}
	}
	return ""
}
