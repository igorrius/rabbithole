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
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/mcpserver"
	"github.com/igorrius/rabbithole/internal/workshop"
)

// maxQuestion is a whole conversation; the guide leaves out what is too much.
const maxQuestion = 8 << 20

type guideReq struct {
	guidance.Question
	// CachedOnly asks for an earlier answer without spending anything.
	CachedOnly bool `json:"cachedOnly"`
}

// guideEvent is one SSE message of an answer. The last one is "done" with the
// whole text, "none" when nothing is cached, or "error".
type guideEvent struct {
	Kind    string  `json:"kind"` // "by" | "text" | "tool" | "cost" | "done" | "none" | "error"
	Text    string  `json:"text,omitempty"`
	Tool    string  `json:"tool,omitempty"`
	Cost    float64 `json:"cost,omitempty"`    // US dollars
	Problem string  `json:"problem,omitempty"` // see guideProblem
	// By comes first, before anybody is asked.
	By *answerer `json:"by,omitempty"`
	// LeftOut comes with it when the conversation is too long for the guide.
	LeftOut *guidance.LeftOut `json:"leftOut,omitempty"`
	// Hints come with the overview.
	Hints []guidance.Hint `json:"hints,omitempty"`
	// Outdated says what has changed since an earlier answer was made, except the code.
	Outdated []string `json:"outdated,omitempty"`
}

// answerer is who answers a question, named for people.
type answerer struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// StartGuide makes the guide available. url is where this server is reached: the
// provider calls the code tools there. It must be called before serving.
func (s *Server) StartGuide(ctx context.Context, url string) {
	s.guideDone = ctx.Done()
	s.guide = guidance.New(ctx, guidance.Deps{
		Review: s.key, Base: s.d.Res.MergeBaseSHA, Head: s.d.Res.HeadSHA, Store: s.d.Store, Tools: s.tools,
		Delta: s.since, Task: s.task, Looks: s.looks,
		Modules: s.aboutModules, Rules: s.aboutRules,
		Grant: func(k guidance.Kind) (*guide.ToolServer, func()) {
			token, release := s.mcp.Grant(string(k))
			return &guide.ToolServer{URL: url + "/mcp", Token: token, Names: s.mcp.ToolNames(string(k))}, release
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
		return &codetools.Analysis{Analyzer: s.d.Analyzer, Changed: s.an.symbols, Tree: s.an.tree, Linked: s.an.linked}
	}}
	s.mcp = mcpserver.New(s.tools, s.d.Store, map[string][]workshop.Tool{
		string(guidance.KindModule): s.newWorkshop().Tools(),
		string(guidance.KindRule):   s.newRuleShop().Tools(),
	})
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
	ctx, cancel := s.untilStopped(r.Context())
	defer cancel()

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
		if in.Kind == guidance.KindOverview || in.Kind == guidance.KindLook {
			e.Text, e.Hints = guidance.SplitHints(answer, s.files)
			if in.Kind == guidance.KindOverview {
				e.Hints = s.guide.WithFinished(ctx, e.Hints)
			} else {
				e.Hints = s.guide.Finished(ctx, e.Hints)
			}
		}
		send(e)
	}
	text, flush := guidance.HideHints(func(t string) { send(guideEvent{Kind: "text", Text: t}) })

	set, err := s.guideSettings(ctx, in.Kind)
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
	by := guideEvent{Kind: "by", By: &answerer{Provider: set.ProviderName, Model: set.Model}}
	if out := in.LeftOut(); out.Count > 0 {
		by.LeftOut = &out
	}
	send(by)
	answer, err := s.guide.Ask(ctx, in.Question, set, func(e guide.Event) {
		if e.Kind == guide.EventText {
			text(e.Text)
			return
		}
		flush()
		send(guideEvent{Kind: string(e.Kind), Tool: e.Tool, Cost: e.Cost})
	})
	flush()
	if err != nil {
		send(guideEvent{Kind: "error", Problem: guideProblem(err), Text: guideDetail(err)})
		return
	}
	done(answer, nil)
}

// handleHintDone records how the reviewer has dealt with a note of the guide; "" brings it back.
func (s *Server) handleHintDone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hint guidance.Hint `json:"hint"`
		Done string        `json:"done"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if s.guide == nil {
		http.Error(w, "the guide is not running", http.StatusServiceUnavailable)
		return
	}
	switch err := s.guide.Finish(r.Context(), in.Hint, in.Done); {
	case errors.Is(err, guidance.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		writeErr(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

var errNotSetUp = errors.New("the guide is not set up; run `rabbithole init`")

// guideSettings resolves who answers questions of a kind in this review.
func (s *Server) guideSettings(ctx context.Context, k guidance.Kind) (guidance.Settings, error) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return guidance.Settings{}, err
	}
	eff, err := s.effective(ctx)
	if err != nil {
		return guidance.Settings{}, err
	}
	provider, model := eff.Provider, eff.Model
	if !k.Thorough() && eff.FastProvider != "" {
		provider, model = eff.FastProvider, eff.FastModel
	}
	for _, p := range s.d.Providers(c) {
		if p.ID() != provider {
			continue
		}
		access, err := s.access(c, p.ID())
		if err != nil {
			return guidance.Settings{}, err
		}
		if access.Method == "" {
			break
		}
		return guidance.Settings{Runner: p, Access: access, Provider: p.ID(), ProviderName: p.Name(), Model: model, Language: eff.ExplainLanguage}, nil
	}
	return guidance.Settings{}, errNotSetUp
}

// handleWho tells who answers questions of a kind now, with empty names if nobody can.
func (s *Server) handleWho(w http.ResponseWriter, r *http.Request) {
	set, err := s.guideSettings(r.Context(), guidance.Kind(r.URL.Query().Get("kind")))
	if err != nil {
		set = guidance.Settings{} // the question itself will tell what is wrong
	}
	writeJSON(w, http.StatusOK, answerer{Provider: set.ProviderName, Model: set.Model})
}

var guideProblems = map[error]string{
	errNotSetUp: string(guide.ProblemNotSetUp), guide.ErrNotInstalled: string(guide.ProblemNotInstalled), guide.ErrSignedOut: string(guide.ProblemSignedOut),
	guide.ErrRateLimited: "rate-limited", guide.ErrUnknownModel: "unknown-model", guide.ErrNoTools: "no-tools", guidance.ErrNoModel: "no-model",
}

// guideDetail is what the provider has said. The UI tells the problem in its own
// words, so they are left out here if there is more.
func guideDetail(err error) string {
	text := err.Error()
	for e := range guideProblems {
		if errors.Is(err, e) {
			if _, more, ok := strings.Cut(text, e.Error()+": "); ok && more != "" {
				return more
			}
		}
	}
	return text
}

// guideProblem names an error for the UI, which knows what to advise.
func guideProblem(err error) string {
	for e, name := range guideProblems {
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
	found := filesMeant(all, r.URL.Query().Get("path"), func(f string) bool { _, ok := s.byPath[f]; return ok })
	writeJSON(w, http.StatusOK, found)
}

// filesMeant finds the files a path in an answer may stand for. Models shorten paths,
// and sometimes begin them with the directory of the repository. Of several files
// those of the change are probably meant; if there are none, all are returned.
func filesMeant(all []string, written string, changed func(string) bool) []string {
	asked := strings.TrimPrefix(path.Clean("/"+written), "/")
	if slices.Contains(all, asked) {
		return []string{asked}
	}
	found, longest := []string{}, ""
	for _, f := range all {
		if strings.HasSuffix(f, "/"+asked) {
			found = append(found, f)
		}
		// A file at the top has only its name in common, which says too little.
		if strings.Contains(f, "/") && strings.HasSuffix(asked, "/"+f) && len(f) > len(longest) {
			longest = f
		}
	}
	if len(found) == 0 && longest != "" {
		return []string{longest}
	}
	if slices.ContainsFunc(found, changed) {
		found = slices.DeleteFunc(found, func(f string) bool { return !changed(f) })
	}
	return found
}
