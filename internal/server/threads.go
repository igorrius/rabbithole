package server

import (
	"errors"
	"io"
	"net/http"
)

func (s *Server) threadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/threads", func(w http.ResponseWriter, r *http.Request) {
		l, err := s.d.Store.Threads(r.Context(), s.key)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, l)
	})
	mux.HandleFunc("PUT /api/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r, maxThread)
		if !ok {
			return
		}
		if err := s.d.Store.SetThread(r.Context(), s.key, r.PathValue("id"), body); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.d.Store.DeleteThread(r.Context(), s.key, r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// maxThread is more than the longest conversation the guide takes part in.
const maxThread = 1 << 20

// readBody reads a request of limited size, or answers with the problem.
func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err == nil {
		return body, true
	}
	code := http.StatusBadRequest
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		code = http.StatusRequestEntityTooLarge
	}
	http.Error(w, err.Error(), code)
	return nil, false
}
