package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/report"
	"github.com/igorrius/rabbithole/internal/store"
)

func (s *Server) reportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/report.md", s.handleReport)
	mux.HandleFunc("GET /api/report/translation", s.handleTranslation(false))
	mux.HandleFunc("POST /api/report/translation", s.handleTranslation(true))
}

type translationResp struct {
	// Language of the report by the settings, or "".
	Language string `json:"language"`
	Markdown string `json:"markdown"`
	// Bodies of the comments by ID.
	Bodies map[int64]string `json:"bodies"`
	// Missing is the number of texts that are not translated yet.
	Missing int `json:"missing"`
	// Problem says why there is no translation, see guideProblem.
	Problem string `json:"problem,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// handleTranslation returns the report in the language of the settings. Only
// with ask the model translates what is missing; that costs tokens.
func (s *Server) handleTranslation(ask bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		eff, err := s.effective(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		list, err := s.d.Store.ListComments(ctx, s.key, s.d.Res.HeadSHA)
		if err != nil {
			writeErr(w, err)
			return
		}
		resp := translationResp{Language: eff.ReportLanguage, Bodies: map[int64]string{}}
		if s.guide == nil || resp.Language == "" {
			writeJSON(w, http.StatusOK, resp)
			return
		}
		texts := make([]string, len(list))
		for i, c := range list {
			texts[i] = c.Body
		}
		if ask {
			if err := s.translate(ctx, texts, resp.Language); err != nil {
				resp.Problem, resp.Detail = guideProblem(err), err.Error()
			}
		}
		texts, resp.Missing, err = s.guide.Translated(ctx, texts, resp.Language)
		if err != nil {
			writeErr(w, err)
			return
		}
		for i := range list {
			list[i].Body = texts[i]
			resp.Bodies[list[i].ID] = texts[i]
		}
		resp.Markdown = report.Markdown(s.d.Res, list)
		writeJSON(w, http.StatusOK, resp)
	}
}

func (s *Server) translate(ctx context.Context, texts []string, lang string) error {
	if _, missing, err := s.guide.Translated(ctx, texts, lang); err == nil && missing == 0 {
		return nil // also works signed out
	}
	set, err := s.guideSettings(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.guideDone:
			cancel()
		case <-ctx.Done():
		}
	}()
	_, err = s.guide.Translate(ctx, texts, lang, set)
	if errors.Is(err, guidance.ErrTranslation) {
		// Models differ from run to run: a second try usually helps.
		_, err = s.guide.Translate(ctx, texts, lang, set)
	}
	return err
}

// effective returns the settings of this review with the defaults filled in.
func (s *Server) effective(ctx context.Context) (store.Settings, error) {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return store.Settings{}, err
	}
	review, err := s.d.Store.Settings(ctx, s.key)
	if err != nil {
		return store.Settings{}, err
	}
	return overlay(store.Settings(c.Defaults), review), nil
}
