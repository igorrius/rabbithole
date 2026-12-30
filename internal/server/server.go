// Package server exposes the review over a token-protected local HTTP API and
// serves the embedded single-page app.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/history"
	"github.com/igorrius/rabbithole/internal/mcpserver"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/moved"
	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/store"
)

// LargeDiffLines is the line count above which a file diff is collapsed until requested in full.
const LargeDiffLines = 5000

// Deps are the server's collaborators.
type Deps struct {
	Git    *gitx.Runner
	Res    gitx.Resolved
	Store  *store.Store
	Assets fs.FS
	// Analyzer is optional; without it the review has no routes and navigation.
	Analyzer analyzer.Analyzer
	Source   analyzer.Source
	// Base makes an analyzer for the commit the change is compared with; it may be nil.
	Base func() (analyzer.Analyzer, analyzer.Source)
	// ConfigDir is the application directory with the settings.
	ConfigDir string
	Providers func(config.Config) []guide.Provider
	// Models is shared by the versions of a review; nil means a new one.
	Models *guide.ModelCache
	// Modules are the entry point modules the Analyzer works with.
	Modules []entries.Module
	// OwnModules are those added by the user, for all reviews.
	OwnModules *modules.Store
	// OwnRules are agreements of the team the user has added, for all reviews.
	OwnRules *rules.Store
	// Request is the merge request under review; nil if there is none to ask about.
	Request MergeRequest
	// Outbox is one for all versions of a review; nil means a new one.
	Outbox *Outbox
	// Version of rabbithole, shown in the UI.
	Version string
	// Token is the secret of the API; empty means a new one.
	Token string
}

// MergeRequest is the one of GitLab or GitHub the review was opened with.
type MergeRequest interface {
	// Discussions reads what people have written there.
	Discussions(ctx context.Context) ([]forge.Discussion, error)
	// Send writes one comment there and returns a link to it.
	Send(ctx context.Context, m forge.Message) (string, error)
	// Resolve closes a discussion or opens it again; Reply adds a message to it.
	Resolve(ctx context.Context, d forge.Discussion, resolved bool) error
	Reply(ctx context.Context, d forge.Discussion, body string) error
	// Edit replaces the text of its first message.
	Edit(ctx context.Context, d forge.Discussion, body string) error
	// FileLink leads to a line of a file in a commit.
	FileLink(commit, path string, line int) string
}

// Server serves one review.
type Server struct {
	d      Deps
	token  string
	files  []diffparse.FileDiff
	byPath map[string]int
	key    store.ReviewKey

	filesMu  sync.Mutex
	allFiles []string // see headFiles

	deltasMu sync.Mutex
	deltas   map[string][]diffparse.FileDiff // see between
	outlines map[string]*moved.File          // see outline
	checking sync.Mutex

	an        *analysis
	analyzing sync.WaitGroup

	behavior behaviorState

	companionsMu sync.Mutex
	together     []history.Companion // see companions

	markersMu sync.Mutex
	markers   []marker     // see allMarkers
	ruleKinds []markerKind // of the rules they were made with

	tools     *codetools.Tools
	mcp       *mcpserver.Server
	guide     *guidance.Service // nil until StartGuide
	guideDone <-chan struct{}
}

// NewToken returns a secret for the API.
func NewToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// New computes the diff once and prepares the server.
func New(d Deps) (*Server, error) {
	raw, err := d.Git.Diff(context.Background(), d.Res.MergeBaseSHA, d.Res.HeadSHA)
	if err != nil {
		return nil, fmt.Errorf("diff: %w", err)
	}
	files, err := diffparse.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse diff: %w", err)
	}
	if d.Token == "" {
		if d.Token, err = NewToken(); err != nil {
			return nil, err
		}
	}
	if d.Models == nil {
		d.Models = &guide.ModelCache{}
	}
	if d.Outbox == nil {
		d.Outbox = NewOutbox(context.Background())
	}
	s := &Server{
		d: d, token: d.Token, files: files, byPath: map[string]int{}, an: newAnalysis(), behavior: newBehavior(),
		key: store.ReviewKey{BaseRef: d.Res.BaseRef, HeadRef: d.Res.HeadRef},
	}
	for i, f := range files {
		s.byPath[f.Path()] = i
	}
	s.initTools()
	return s, nil
}

// Token is the secret every API request must carry.
func (s *Server) Token() string { return s.token }

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/review", s.handleReview)
	api.HandleFunc("GET /api/diff/{path...}", s.handleDiff)
	api.HandleFunc("GET /api/content/{path...}", s.handleContent)
	api.HandleFunc("GET /api/files", s.handleFiles)
	api.HandleFunc("GET /api/comments", s.handleListComments)
	api.HandleFunc("POST /api/comments", s.handleAddComment)
	api.HandleFunc("PATCH /api/comments/{id}", s.handleUpdateComment)
	api.HandleFunc("DELETE /api/comments/{id}", s.handleDeleteComment)
	api.HandleFunc("POST /api/comments/check", s.handleCheck)
	api.HandleFunc("PUT /api/comments/{id}/settled", s.handleSettle)
	api.HandleFunc("GET /api/reviewed", s.handleListReviewed)
	api.HandleFunc("PUT /api/reviewed/{hunk}", s.handleSetReviewed(true))
	api.HandleFunc("DELETE /api/reviewed/{hunk}", s.handleSetReviewed(false))
	api.HandleFunc("GET /api/place", s.handlePlace)
	api.HandleFunc("PUT /api/place", s.handleSetPlace)
	s.discussionRoutes(api)
	s.sendRoutes(api)
	s.reportRoutes(api)
	s.analysisRoutes(api)
	s.settingsRoutes(api)
	s.toolRoutes(api)
	s.threadRoutes(api)
	s.taskRoutes(api)
	s.lookRoutes(api)
	s.moduleRoutes(api)
	s.markerRoutes(api)
	s.startRoutes(api)
	s.ruleRoutes(api)
	s.behaviorRoutes(api)
	s.inputRoutes(api)
	s.draftRoutes(api)
	api.HandleFunc("POST /api/guide/ask", s.handleAsk)
	api.HandleFunc("GET /api/guide/who", s.handleWho)
	api.HandleFunc("GET /api/guide/file", s.handleGuideFile)
	api.HandleFunc("PUT /api/hints/done", s.handleHintDone)

	mux := http.NewServeMux()
	mux.Handle("/api/", RequireToken(s.token, s.sameVersion(api)))
	mux.Handle("/mcp", s.mcp.Handler()) // has its own tokens
	mux.Handle("/", s.static())
	return securityHeaders(mux)
}

// RequireToken lets only requests with the token through.
func RequireToken(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := r.Header.Get("X-Rabbithole-Token")
		if t == "" {
			t = r.URL.Query().Get("t")
		}
		if subtle.ConstantTimeCompare([]byte(t), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameVersion refuses questions about the code from a page that shows another version
// than the one served: another window has switched, and lines would not fit together.
func (s *Server) sameVersion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if head := r.Header.Get("X-Rabbithole-Head"); head != "" && head != s.d.Res.HeadSHA {
			http.Error(w, "another window has switched to a newer version: press Show to load it here", http.StatusConflict)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

const fallbackPage = `<!doctype html><meta charset="utf-8"><title>rabbithole</title>
<body style="font-family:monospace;padding:2em">rabbithole: UI not built — run <code>make build</code>. The API is available under /api/.</body>`

func (s *Server) static() http.Handler {
	assets := s.d.Assets
	_, err := fs.Stat(assets, "index.html")
	hasUI := assets != nil && err == nil
	var files http.Handler
	if hasUI {
		files = http.FileServerFS(assets)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hasUI {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, fallbackPage)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(assets, p); err != nil {
			// Client-side route: serve the app shell.
			http.ServeFileFS(w, r, assets, "index.html")
			return
		}
		files.ServeHTTP(w, r)
	})
}
