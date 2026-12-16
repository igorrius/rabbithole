package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guidance"
)

// maxPlaces limits the places listed for one marker.
const maxPlaces = 20

type markerKind struct {
	analyzer.MarkerKind
	On bool `json:"on"`
	// Own: it is a rule of the user. Failed says why it has not run here.
	Own    bool   `json:"own,omitempty"`
	Failed string `json:"failed,omitempty"`
}

type marker struct {
	ID     string         `json:"id"` // the same for the same marker of a commit
	Kind   string         `json:"kind"`
	Path   string         `json:"path"`
	Line   int            `json:"line"`
	HunkID string         `json:"hunkId"` // "" on an unchanged line
	Text   string         `json:"text"`
	Places []linkedSymbol `json:"places"` // the first ones
	Total  int            `json:"total"`
	// Done says how the reviewer has dealt with it, as with notes of the guide.
	Done string `json:"done,omitempty"`
}

type markersResp struct {
	Kinds   []markerKind `json:"kinds"`
	Markers []marker     `json:"markers"` // also those of kinds that are off
}

func (s *Server) markerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/markers", func(w http.ResponseWriter, r *http.Request) {
		if st, _ := s.an.get(); st.State == "running" {
			http.Error(w, "analysis is running", http.StatusConflict)
			return
		}
		s.handleMarkers(w, r)
	})
	mux.HandleFunc("PUT /api/markers", s.handleSetMarkers)
}

func (s *Server) handleMarkers(w http.ResponseWriter, r *http.Request) {
	resp, err := s.markersAsTheyAre(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// markersAsTheyAre returns all markers with what became of them.
func (s *Server) markersAsTheyAre(ctx context.Context) (markersResp, error) {
	resp := markersResp{Kinds: []markerKind{}, Markers: []marker{}}
	c, err := config.Load(s.d.ConfigDir)
	if err != nil {
		return resp, err
	}
	for _, k := range s.markerKinds() {
		resp.Kinds = append(resp.Kinds, markerKind{MarkerKind: k, On: !slices.Contains(c.MarkersOff, k.ID)})
	}
	all, own, err := s.allMarkers(ctx)
	if err != nil {
		return resp, err
	}
	for _, k := range own {
		k.On = !slices.Contains(c.MarkersOff, k.ID)
		resp.Kinds = append(resp.Kinds, k)
	}
	resp.Markers = append(resp.Markers, all...)
	if s.guide != nil {
		hints := make([]guidance.Hint, len(all))
		for i, x := range all {
			hints[i] = guidance.Hint{ID: x.ID, Path: x.Path, Line: x.Line, HunkID: x.HunkID, Kind: guidance.KindMarker, Text: x.Text}
		}
		for i, h := range s.guide.Finished(ctx, hints) {
			resp.Markers[i].Done = h.Done
		}
	}
	return resp, nil
}

type namedMarker struct {
	marker
	name string // of its kind
}

// currentMarkers are those the reviewer still has to look at.
func (s *Server) currentMarkers(ctx context.Context) ([]namedMarker, error) {
	all, err := s.markersAsTheyAre(ctx)
	if err != nil {
		return nil, err
	}
	var out []namedMarker
	for _, m := range all.Markers {
		if i := slices.IndexFunc(all.Kinds, func(k markerKind) bool { return k.ID == m.Kind }); i >= 0 && all.Kinds[i].On && m.Done == "" {
			out = append(out, namedMarker{m, all.Kinds[i].Name})
		}
	}
	return out, nil
}

// forgetMarkers has them looked for again after a rule has changed.
func (s *Server) forgetMarkers() {
	s.markersMu.Lock()
	defer s.markersMu.Unlock()
	s.markers, s.ruleKinds = nil, nil
}

// allMarkers finds the markers when they are asked for first; the commit never
// changes. It also returns the kinds of own rules.
func (s *Server) allMarkers(ctx context.Context) ([]marker, []markerKind, error) {
	s.markersMu.Lock()
	defer s.markersMu.Unlock()
	if s.markers != nil {
		return s.markers, s.ruleKinds, nil
	}
	var list []analyzer.Marker
	st, _ := s.an.get()
	if m, ok := s.d.Analyzer.(analyzer.Marking); ok && st.State == "ready" {
		var err error
		if list, err = m.Markers(ctx, s.files, s.an.symbols); err != nil {
			return nil, nil, fmt.Errorf("find markers: %w", err)
		}
	}
	aside, err := s.outsideMarkers(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("find markers: %w", err)
	}
	kinds, ruled, err := s.ruleMarkers(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("run the rules: %w", err)
	}
	list = append(append(list, aside...), ruled...)
	hunks := s.hunksByLine()
	out := make([]marker, 0, len(list))
	for _, x := range list {
		id := sha256.Sum256(fmt.Appendf(nil, "%s\n%s\n%d\n%s", x.Kind, x.Path, x.Line, x.Text))
		places := s.link(x.Places, func(e analyzer.Edge) analyzer.SymbolID { return e.From })
		out = append(out, marker{ID: "m" + hex.EncodeToString(id[:6]), Kind: x.Kind, Path: x.Path, Line: x.Line, Text: x.Text,
			HunkID: hunks[lineAt{x.Path, x.Line}], Places: places[:min(len(places), maxPlaces)], Total: len(places)})
	}
	s.markers, s.ruleKinds = out, kinds
	return out, kinds, nil
}

type lineAt struct {
	path string
	line int
}

// hunksByLine tells which change a line of the new side belongs to.
func (s *Server) hunksByLine() map[lineAt]string {
	out := map[lineAt]string{}
	for _, f := range s.files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind != diffparse.KindDel {
					out[lineAt{f.NewPath, l.NewNo}] = h.ID
				}
			}
		}
	}
	return out
}

// handleSetMarkers saves which kinds are not shown, for all reviews.
func (s *Server) handleSetMarkers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Off []string `json:"off"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	known := []string{}
	for _, k := range s.markerKinds() {
		known = append(known, k.ID)
	}
	for _, id := range in.Off {
		if !slices.Contains(known, id) && !strings.HasPrefix(id, ruleKind) {
			http.Error(w, fmt.Sprintf("there is no kind of markers called %.40q", id), http.StatusBadRequest)
			return
		}
	}
	if err := config.Update(s.d.ConfigDir, func(c *config.Config) { c.MarkersOff = in.Off }); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
