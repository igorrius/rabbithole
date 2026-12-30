package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/report"
	"github.com/igorrius/rabbithole/internal/store"
)

type fileSummary struct {
	Path    string           `json:"path"`
	OldPath string           `json:"oldPath"`
	NewPath string           `json:"newPath"`
	Status  diffparse.Status `json:"status"`
	Added   int              `json:"added"`
	Deleted int              `json:"deleted"`
	Hunks   []string         `json:"hunks"`
}

type reviewResp struct {
	Version   string `json:"version"` // of rabbithole
	BaseRef   string `json:"baseRef"`
	HeadRef   string `json:"headRef"` // as people call it
	Link      string `json:"link,omitempty"`
	Service   string `json:"service,omitempty"` // GitLab or GitHub, with a link
	MergeBase string `json:"mergeBase"`
	Head      string `json:"head"`
	// Worktree: the review shows changes that are not committed, too, and Uncommitted
	// that there are some; Commit is then what they are on top of.
	Worktree    bool   `json:"worktree"`
	Uncommitted bool   `json:"uncommitted"`
	Commit      string `json:"commit"`
	// Alternates lets git of an editor read Head, see gitx.Runner.
	Alternates string        `json:"alternates,omitempty"`
	Warnings   []string      `json:"warnings"`
	Files      []fileSummary `json:"files"`
	// Languages are those whose code is analyzed.
	Languages []lang.Language `json:"languages"`
}

type diffResp struct {
	diffparse.FileDiff
	Path  string `json:"path"`
	Large bool   `json:"large"`
}

type contentResp struct {
	Text string `json:"text"`
	// Skipped says why there is no text: "binary" or "large".
	Skipped string `json:"skipped,omitempty"`
}

// maxContent is more than any source file worth reading.
const maxContent = 5 << 20

func contentOf(b []byte) contentResp {
	switch {
	case bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0: // as git tells binary files
		return contentResp{Skipped: "binary"}
	case len(b) > maxContent:
		return contentResp{Skipped: "large"}
	}
	return contentResp{Text: string(b)}
}

type commentReq struct {
	Path   string `json:"path"`
	Side   string `json:"side"`
	Line   int    `json:"line"`
	HunkID string `json:"hunkId"`
	Kind   string `json:"kind"`
	Body   string `json:"body"`
	// Head is the commit the page shows, if it is not the one that is served any more.
	Head string `json:"head"`
}

var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the status is sent; a client that left cannot be told
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleReview(w http.ResponseWriter, _ *http.Request) {
	resp := reviewResp{
		Version: s.d.Version,
		BaseRef: s.d.Res.BaseRef, HeadRef: s.d.Res.HeadName(), Link: s.d.Res.About.Link, Service: s.d.Res.About.Service,
		MergeBase: s.d.Res.MergeBaseSHA, Head: s.d.Res.HeadSHA,
		Worktree: s.d.Res.Uncommitted, Uncommitted: s.d.Res.HasUncommitted(), Commit: s.d.Res.Commit, Alternates: s.d.Git.Alternates(),
		Warnings: append([]string{}, s.d.Res.AllWarnings()...), Files: []fileSummary{}, Languages: lang.All(),
	}
	for _, f := range s.files {
		ids := make([]string, len(f.Hunks))
		for i, h := range f.Hunks {
			ids[i] = h.ID
		}
		resp.Files = append(resp.Files, fileSummary{
			Path: f.Path(), OldPath: f.OldPath, NewPath: f.NewPath, Status: f.Status,
			Added: f.Added, Deleted: f.Deleted, Hunks: ids,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	i, ok := s.byPath[r.PathValue("path")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f := s.files[i]
	resp := diffResp{FileDiff: f, Path: f.Path()}
	lines := 0
	for _, h := range f.Hunks {
		lines += len(h.Lines)
	}
	if lines > LargeDiffLines && r.URL.Query().Get("full") != "1" {
		resp.Large = true
		resp.Hunks = []diffparse.Hunk{}
	}
	if resp.Hunks == nil {
		resp.Hunks = []diffparse.Hunk{}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleContent(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	if strings.HasPrefix(p, analyzer.LibraryPrefix) {
		b, ok := s.readLibrary(p)
		if !ok {
			http.Error(w, "the source of this library is not on this computer", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, contentOf(b))
		return
	}
	var sha string
	switch r.URL.Query().Get("side") {
	case "old":
		sha = s.d.Res.MergeBaseSHA
		if i, ok := s.byPath[p]; ok && s.files[i].OldPath != "" {
			p = s.files[i].OldPath // renamed files live under their old path on the old side
		}
	case "new":
		sha = s.d.Res.HeadSHA
	default:
		http.Error(w, "side must be old or new", http.StatusBadRequest)
		return
	}
	out, err := s.d.Git.Show(r.Context(), sha, p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, contentOf(out))
}

// handleFiles lists every file of the head commit.
func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	files, err := s.d.Git.AllFiles(r.Context(), s.d.Res.HeadSHA)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, append([]string{}, files...))
}

func (s *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	list, err := s.comments(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleAddComment(w http.ResponseWriter, r *http.Request) {
	var in commentReq
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if in.Head != "" && !commitID.MatchString(in.Head) {
		http.Error(w, "head is not a commit", http.StatusBadRequest)
		return
	}
	// Another window may have switched to a newer version: the line is that of the page.
	base := s.d.Res.MergeBaseSHA
	if in.Head != "" && in.Head != s.d.Res.HeadSHA {
		base = "" // not known here
	}
	c, err := s.d.Store.AddComment(r.Context(), store.Comment{
		Key: s.key, HeadSHA: cmp.Or(in.Head, s.d.Res.HeadSHA), BaseSHA: base, Path: in.Path, Side: in.Side,
		Line: in.Line, HunkID: in.HunkID, Kind: in.Kind, Body: in.Body,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	s.place(r.Context(), &c)
	writeJSON(w, http.StatusCreated, c)
}

func commentID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

func (s *Server) handleUpdateComment(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var in commentReq
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	c, err := s.d.Store.UpdateComment(r.Context(), id, in.Kind, in.Body)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.place(r.Context(), &c)
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := s.d.Store.DeleteComment(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListReviewed(w http.ResponseWriter, r *http.Request) {
	m, err := s.reviewed(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// reviewed returns the marks. Those set up to v0.95.1 get the IDs of now.
func (s *Server) reviewed(ctx context.Context) (map[string]bool, error) {
	m, err := s.d.Store.Reviewed(ctx, s.key)
	if err != nil {
		return nil, err
	}
	for _, f := range s.files {
		for _, h := range f.Hunks {
			if h.OldID == h.ID || !m[h.OldID] {
				continue
			}
			if err := s.d.Store.SetReviewed(ctx, s.key, h.ID, true); err != nil {
				return nil, err
			}
			if err := s.d.Store.SetReviewed(ctx, s.key, h.OldID, false); err != nil {
				return nil, err
			}
			delete(m, h.OldID)
			m[h.ID] = true
		}
	}
	return m, nil
}

func (s *Server) handleSetReviewed(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.d.Store.SetReviewed(r.Context(), s.key, r.PathValue("hunk"), on); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// maxPlace is far more than a long review with many open files needs.
const maxPlace = 1 << 20

// handlePlace returns where the reviewer stopped, or null.
func (s *Server) handlePlace(w http.ResponseWriter, r *http.Request) {
	p, err := s.d.Store.Place(r.Context(), s.key)
	if err != nil {
		writeErr(w, err)
		return
	}
	var of struct{ Head string }
	if json.Unmarshal(p, &of) == nil && of.Head != "" && of.Head != s.d.Res.HeadSHA {
		if d, err := s.since(r.Context(), of.Head); err == nil {
			p = movePlace(p, d)
		} else {
			p = withoutOpened(p) // nobody knows what has changed
		}
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleSetPlace(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, maxPlace)
	if !ok {
		return
	}
	if err := s.d.Store.SetPlace(r.Context(), s.key, body); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	list, err := s.comments(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(report.Markdown(s.d.Res, forReport(list))))
}
