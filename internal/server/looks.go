package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/looks"
)

func (s *Server) lookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/looks", func(w http.ResponseWriter, r *http.Request) {
		c, err := config.Load(s.d.ConfigDir)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, looks.All(c.Looks))
	})
	// Saves one look of the user: a new one without an id.
	mux.HandleFunc("PUT /api/looks", func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r, 1<<16)
		if !ok {
			return
		}
		var in looks.Look
		if err := json.Unmarshal(body, &in); err != nil {
			http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
			return
		}
		in.Name, in.Text, in.Own = strings.TrimSpace(in.Name), strings.TrimSpace(in.Text), true
		if in.ID == "" {
			in.ID = strings.ToLower(rand.Text()[:12])
		}
		s.changeLooks(w, func(own []looks.Look) []looks.Look {
			for i := range own {
				if own[i].ID == in.ID {
					own[i] = in
					return own
				}
			}
			return append(own, in)
		})
	})
	mux.HandleFunc("DELETE /api/looks/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.changeLooks(w, func(own []looks.Look) []looks.Look {
			out := []looks.Look{}
			for _, l := range own {
				if l.ID != r.PathValue("id") {
					out = append(out, l)
				}
			}
			return out
		})
	})
}

// changeLooks saves the looks of the user, if they are valid, and answers with all.
func (s *Server) changeLooks(w http.ResponseWriter, change func([]looks.Look) []looks.Look) {
	var all []looks.Look
	var invalid error
	err := config.Update(s.d.ConfigDir, func(c *config.Config) {
		next := change(append([]looks.Look{}, c.Looks...))
		if invalid = looks.Validate(next); invalid == nil {
			c.Looks = next
		}
		all = looks.All(c.Looks)
	})
	switch {
	case err != nil:
		writeErr(w, err)
	case invalid != nil:
		http.Error(w, invalid.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, http.StatusOK, all)
	}
}

// looks are what the guide can look at.
func (s *Server) looks(context.Context) []looks.Look {
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return looks.Builtin()
	}
	return looks.All(c.Looks)
}
