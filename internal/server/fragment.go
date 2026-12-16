package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
)

// maxFragment limits the code a question quotes; the guide can read the rest.
const maxFragment = 4000

type fragment struct {
	analyzer.Fragment
	Text string `json:"text"`
	// Symbol is what the name in it stands for, if the analysis knows.
	Symbol analyzer.SymbolID `json:"symbol,omitempty"`
	// Declared: the name is declared on this very line, so there is no definition to go to.
	Declared bool `json:"declared,omitempty"`
}

type fragmentResp struct {
	// Levels are whole pieces of syntax, the smallest first; empty if nothing is there.
	Levels []fragment `json:"levels"`
	// Within is the declaration around them, or null.
	Within *analyzer.Symbol `json:"within"`
}

// handleFragment finds the whole pieces of syntax around a place or a selection.
// It works while the analysis runs, without the meaning of names.
func (s *Server) handleFragment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var at [4]int
	for i, name := range []string{"line", "col", "toLine", "toCol"} {
		n, err := strconv.Atoi(q.Get(name))
		if err != nil {
			http.Error(w, name+" must be a number", http.StatusBadRequest)
			return
		}
		at[i] = n
	}
	resp := fragmentResp{Levels: []fragment{}}
	files, err := s.headFiles(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	i, ok := slices.BinarySearch(files, q.Get("path"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	path := files[i]
	if s.d.Analyzer == nil || !lang.Known(path) {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	lines, err := s.headLines(r.Context(), path)
	if err != nil {
		writeErr(w, err)
		return
	}
	st, _ := s.an.get()
	for _, f := range s.d.Analyzer.Fragments(path, []byte(strings.Join(lines, "\n")), analyzer.Place{Line: at[0], Col: at[1]}, analyzer.Place{Line: at[2], Col: at[3]}) {
		out := fragment{Fragment: f, Text: textOf(lines, f)}
		if st.State == "ready" && f.Name.Line > 0 {
			if sym, ok := s.d.Analyzer.Definition(path, f.Name.Line, f.Name.Col); ok {
				out.Symbol = sym.ID
				out.Declared = !sym.Loc.External && sym.Loc.Path == path && sym.Loc.Line == f.Name.Line
			}
		}
		resp.Levels = append(resp.Levels, out)
	}
	if st.State == "ready" && len(resp.Levels) > 0 {
		if sym, ok := s.d.Analyzer.At(path, resp.Levels[0].From.Line); ok {
			resp.Within = &sym
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// headFiles lists the files of the head commit, sorted. The commit never changes,
// so git is asked once.
func (s *Server) headFiles(ctx context.Context) ([]string, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	if s.allFiles == nil {
		all, err := s.d.Git.AllFiles(ctx, s.d.Res.HeadSHA)
		if err != nil {
			return nil, err
		}
		slices.Sort(all)
		s.allFiles = all
	}
	return s.allFiles, nil
}

func textOf(lines []string, f analyzer.Fragment) string {
	part := append([]string(nil), lines[f.From.Line-1:min(f.To.Line, len(lines))]...)
	last := len(part) - 1
	part[last] = part[last][:min(f.To.Col-1, len(part[last]))]
	part[0] = part[0][min(f.From.Col-1, len(part[0])):]
	text := strings.Join(part, "\n")
	if len(text) > maxFragment {
		text = strings.ToValidUTF8(text[:maxFragment], "") + "…"
	}
	return text
}
