package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// maxFragment limits the code a question quotes; the guide can read the rest.
const maxFragment = 4000

type fragment struct {
	analyzer.Fragment
	Text string `json:"text"`
	// Symbol is what the name in it stands for, if the analysis knows.
	Symbol analyzer.SymbolID `json:"symbol,omitempty"`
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
	path := q.Get("path")
	resp := fragmentResp{Levels: []fragment{}}
	if s.d.Analyzer == nil || !strings.HasSuffix(path, ".go") {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	lines, err := s.headLines(r.Context(), path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	st, _ := s.an.get()
	for _, f := range s.d.Analyzer.Fragments([]byte(strings.Join(lines, "\n")), analyzer.Place{Line: at[0], Col: at[1]}, analyzer.Place{Line: at[2], Col: at[3]}) {
		out := fragment{Fragment: f, Text: textOf(lines, f)}
		if st.State == "ready" && f.Name.Line > 0 {
			if sym, ok := s.d.Analyzer.Definition(path, f.Name.Line, f.Name.Col); ok {
				out.Symbol = sym.ID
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
