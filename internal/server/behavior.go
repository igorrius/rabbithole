package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/behavior"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
)

// behaviorState is what the entry points do differently. It comes after everything
// else is ready, since the base has to be analyzed for it, too.
type behaviorState struct {
	done chan struct{} // closed when resp or err is set
	resp behaviorResp
	err  error
}

type behaviorResp struct {
	Routes []behavior.Route `json:"routes"`
	// Partial: a part of the code does not compile, so something may be missing.
	Partial bool `json:"partial"`
	// Compared is false if there was nothing to compare: the calls of the changed code
	// are not known, or it has no code at all.
	Compared bool `json:"compared"`
}

func newBehavior() behaviorState { return behaviorState{done: make(chan struct{})} }

func (s *Server) behaviorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/behavior", s.whenReady(s.handleBehavior))
}

// handleBehavior answers when the comparison has ended.
func (s *Server) handleBehavior(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.behavior.done:
	case <-r.Context().Done():
		return
	case <-s.an.done:
		http.Error(w, "the review is closed", http.StatusConflict)
		return
	}
	if s.behavior.err != nil {
		writeErr(w, s.behavior.err)
		return
	}
	writeJSON(w, http.StatusOK, s.behavior.resp)
}

// compareBehavior analyzes the base. Its result is dropped afterwards, except for
// the saved index.
func (s *Server) compareBehavior(ctx context.Context) {
	defer close(s.behavior.done)
	defer func() {
		if r := recover(); r != nil {
			s.behavior.err = fmt.Errorf("analyzer crashed: %v", r)
		}
	}()
	s.behavior.resp.Routes = []behavior.Route{}
	head, ok := s.d.Analyzer.(behavior.Side)
	if s.d.Base == nil || !ok {
		return
	}
	a, src := s.d.Base()
	base, ok := a.(behavior.Side)
	if !ok {
		return
	}
	// Languages whose calls are not known have nothing to compare.
	if files := slices.DeleteFunc(slices.Clone(s.files), func(f diffparse.FileDiff) bool {
		_, ok := lang.Of(f.Path())
		return !ok || !s.an.linked(analyzer.Symbol{Loc: analyzer.Location{Path: f.Path()}})
	}); len(files) == 0 {
		return
	} else if t, ok := a.(analyzer.Selective); ok {
		t.Touched(files)
	}
	if c, ok := a.(interface{ Close() }); ok {
		defer c.Close() // a language server of the base is not needed afterwards
	}
	ctx, cancel := context.WithTimeoutCause(ctx, analysisTimeout, fmt.Errorf("analysis of the base took longer than %s", analysisTimeout))
	defer cancel()
	st, err := a.Load(ctx, src, func(analyzer.Progress) {})
	if err != nil {
		s.behavior.err = fmt.Errorf("the base could not be analyzed: %w", err)
		return
	}
	now, _ := s.an.get()
	s.behavior.resp.Compared = true
	s.behavior.resp.Partial = st.Mode != analyzer.ModeFull || now.Mode != analyzer.ModeFull
	if routes := behavior.Compare(base, head); routes != nil {
		s.behavior.resp.Routes = routes
	}
	if k, ok := a.(analyzer.Keeper); ok {
		k.Keep(context.WithoutCancel(ctx))
	}
}
