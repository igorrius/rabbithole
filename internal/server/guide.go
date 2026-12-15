package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/mcpserver"
)

const maxQuestion = 1 << 20

type guideReq struct {
	guidance.Question
	// CachedOnly asks for an earlier answer without spending anything.
	CachedOnly bool `json:"cachedOnly"`
}

// guideEvent is one SSE message of an answer. The last one is "done" with the
// whole text, "none" when nothing is cached, or "error".
type guideEvent struct {
	Kind    string `json:"kind"` // "text" | "tool" | "done" | "none" | "error"
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Problem string `json:"problem,omitempty"` // see guideProblem
	// Hints come with the overview.
	Hints []guidance.Hint `json:"hints,omitempty"`
	// Outdated says what has changed since an earlier answer was made, except the code.
	Outdated []string `json:"outdated,omitempty"`
}

// StartGuide makes the guide available. url is where this server is reached: the
// provider calls the code tools there. It must be called before serving.
func (s *Server) StartGuide(ctx context.Context, url string) {
	s.guideDone = ctx.Done()
	s.guide = guidance.New(ctx, guidance.Deps{
		Review: s.key, Base: s.d.Res.MergeBaseSHA, Head: s.d.Res.HeadSHA, Store: s.d.Store, Tools: s.tools,
		Delta: func(ctx context.Context, from string) ([]diffparse.FileDiff, error) {
			raw, err := s.d.Git.Diff(ctx, from, s.d.Res.HeadSHA)
			if err != nil {
				return nil, err
			}
			return diffparse.Parse(raw)
		},
		Grant: func() (*guide.ToolServer, func()) {
			token, release := s.mcp.Grant()
			return &guide.ToolServer{URL: url + "/mcp", Token: token, Names: s.mcp.ToolNames()}, release
		},
	})
}

// WaitGuide returns when the guide has stopped.
func (s *Server) WaitGuide() {
	if s.guide != nil {
		s.guide.Wait()
	}
}

func (s *Server) initTools() {
	s.tools = &codetools.Tools{Files: s.files, Read: s.headLines, Analysis: func() *codetools.Analysis {
		if st, _ := s.an.get(); st.State != "ready" {
			return nil
		}
		return &codetools.Analysis{Analyzer: s.d.Analyzer, Changed: s.an.symbols, Tree: s.an.tree}
	}}
	s.mcp = mcpserver.New(s.tools, s.d.Store)
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	var in guideReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQuestion)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := in.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.guide == nil {
		http.Error(w, "the guide is not running", http.StatusServiceUnavailable)
		return
	}
	// End the stream with the program, or its shutdown would wait for the answer.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-s.guideDone:
			cancel()
		case <-ctx.Done():
		}
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	send := func(e guideEvent) {
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", b)
		_ = rc.Flush() // a reader who left is noticed through the context
	}

	done := func(answer string, outdated []string) {
		e := guideEvent{Kind: "done", Text: answer, Outdated: outdated}
		if in.Kind == guidance.KindOverview {
			e.Text, e.Hints = guidance.SplitHints(answer, s.files)
		}
		send(e)
	}
	text, flush := guidance.HideHints(func(t string) { send(guideEvent{Kind: "text", Text: t}) })

	set, err := s.guideSettings(ctx)
	if err != nil {
		send(guideEvent{Kind: "error", Problem: guideProblem(err), Text: err.Error()})
		return
	}
	if in.CachedOnly {
		answer, err := s.guide.Cached(ctx, in.Question, set)
		if err != nil {
			send(guideEvent{Kind: "none"})
			return
		}
		done(answer.Text, answer.Outdated)
		return
	}
	answer, err := s.guide.Ask(ctx, in.Question, set, func(e guide.Event) {
		if e.Kind == guide.EventText {
			text(e.Text)
			return
		}
		flush()
		send(guideEvent{Kind: string(e.Kind), Tool: e.Tool})
	})
	flush()
	if err != nil {
		send(guideEvent{Kind: "error", Problem: guideProblem(err), Text: err.Error()})
		return
	}
	done(answer, nil)
}

var errNotSetUp = errors.New("the guide is not set up; run `rabbithole init`")

// guideSettings resolves who answers in this review.
func (s *Server) guideSettings(ctx context.Context) (guidance.Settings, error) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return guidance.Settings{}, err
	}
	eff, err := s.effective(ctx)
	if err != nil {
		return guidance.Settings{}, err
	}
	for _, p := range s.d.Providers(c) {
		if p.ID() != eff.Provider {
			continue
		}
		access, err := s.access(c, p.ID())
		if err != nil {
			return guidance.Settings{}, err
		}
		if access.Method == "" {
			break
		}
		return guidance.Settings{Runner: p, Access: access, Provider: p.ID(), Model: eff.Model, FastModel: eff.FastModel, Language: eff.ExplainLanguage}, nil
	}
	return guidance.Settings{}, errNotSetUp
}

// guideProblem names an error for the UI, which knows what to advise.
func guideProblem(err error) string {
	for e, name := range map[error]string{
		errNotSetUp: string(guide.ProblemNotSetUp), guide.ErrNotInstalled: string(guide.ProblemNotInstalled), guide.ErrSignedOut: string(guide.ProblemSignedOut),
		guide.ErrRateLimited: "rate-limited", guide.ErrUnknownModel: "unknown-model", guidance.ErrNoModel: "no-model",
	} {
		if errors.Is(err, e) {
			return name
		}
	}
	return "failed"
}

// handleGuideFile turns a path as the guide wrote it into one of the reviewed
// commit: models like to shorten them. Null means there is no such file, or
// several.
func (s *Server) handleGuideFile(w http.ResponseWriter, r *http.Request) {
	all, err := s.headFiles(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	asked := strings.TrimPrefix(path.Clean("/"+r.URL.Query().Get("path")), "/")
	var found []string
	for _, f := range all {
		if f == asked {
			found = []string{f}
			break
		}
		if strings.HasSuffix(f, "/"+asked) {
			found = append(found, f)
		}
	}
	if len(found) > 1 { // a file of the change is probably meant
		found = slices.DeleteFunc(found, func(f string) bool { _, ok := s.byPath[f]; return !ok })
	}
	if len(found) != 1 {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, found[0])
}
