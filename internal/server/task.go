package server

import (
	"context"
	"encoding/json"
	"net/http"
)

type taskBody struct {
	Text string `json:"text"`
}

func (s *Server) taskRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/task", func(w http.ResponseWriter, r *http.Request) {
		text, err := s.d.Store.Task(r.Context(), s.key)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, taskBody{text})
	})
	mux.HandleFunc("PUT /api/task", func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r, 1<<18)
		if !ok {
			return
		}
		var in taskBody
		if err := json.Unmarshal(body, &in); err != nil {
			http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.d.Store.SetTask(r.Context(), s.key, in.Text); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// task is what the guide knows about the purpose of the change.
func (s *Server) task(ctx context.Context) string {
	text, err := s.d.Store.Task(ctx, s.key)
	if err != nil {
		return "" // the guide works without it
	}
	return text
}
