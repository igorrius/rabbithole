package server

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/tools"
)

// languageTool is what the settings show of a program a language needs.
type languageTool struct {
	Language string       `json:"language"` // ID
	Tool     tools.Tool   `json:"tool"`
	Found    *tools.Found `json:"found"`
	Problem  string       `json:"problem,omitempty"` // why one that is there cannot be used
	Package  *toolPackage `json:"package"`           // nil if it cannot be installed here
}

type toolPackage struct {
	URL  string `json:"url"`
	Size int64  `json:"size"` // unpacked
}

// installing lets one program be installed at a time.
var installing sync.Mutex

// installTimeout covers a slow network.
const installTimeout = 10 * time.Minute

func (s *Server) toolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools", s.handleTools)
	mux.HandleFunc("POST /api/tools/{id}/install", s.handleInstallTool)
}

func (s *Server) handleTools(w http.ResponseWriter, r *http.Request) {
	out := []languageTool{}
	for _, l := range lang.All() {
		if l.Server == nil {
			continue
		}
		t := languageTool{Language: l.ID, Tool: l.Server.Tool}
		if f, err := tools.Find(r.Context(), t.Tool, s.d.ConfigDir, "", s.d.Git.Root); err == nil {
			t.Found = &f
		} else if !errors.Is(err, tools.ErrMissing) || err.Error() != tools.ErrMissing.Error() {
			t.Problem = err.Error()
		}
		if p, ok := t.Tool.Installable(); ok {
			t.Package = &toolPackage{URL: p.URL, Size: p.Size}
		}
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleInstallTool installs a program into the directory of rabbithole. Only the
// page asks for it, after a click that shows what will be downloaded from where.
func (s *Server) handleInstallTool(w http.ResponseWriter, r *http.Request) {
	var tool *tools.Tool
	for _, l := range lang.All() {
		if l.Server != nil && l.Server.Tool.ID == r.PathValue("id") {
			tool = &l.Server.Tool
		}
	}
	if tool == nil {
		http.NotFound(w, r)
		return
	}
	installing.Lock()
	defer installing.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), installTimeout)
	defer cancel()
	f, err := tools.Install(ctx, *tool, s.d.ConfigDir, &http.Client{Timeout: installTimeout})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}
