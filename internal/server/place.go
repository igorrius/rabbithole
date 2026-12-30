package server

import (
	"encoding/json"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// movePlace brings the lines of a saved place to where they are in a newer
// commit, and its files to their new names. The rest of it belongs to the UI and
// stays as it is, also files that are gone: the UI drops them. Functions that
// were opened stay so only if their code is the same.
func movePlace(saved json.RawMessage, delta []diffparse.FileDiff) json.RawMessage {
	var place map[string]json.RawMessage
	if json.Unmarshal(saved, &place) != nil {
		return saved
	}
	for _, key := range []string{"stack", "future", "spots", "drafts"} {
		var frames []map[string]any
		if json.Unmarshal(place[key], &frames) != nil {
			continue
		}
		for _, f := range frames {
			moveFrame(f, delta)
		}
		if b, err := json.Marshal(frames); err == nil {
			place[key] = b
		}
	}
	for _, key := range []string{"tabs", "usedTabs", "keptTabs", "whole"} {
		var paths []string
		if json.Unmarshal(place[key], &paths) != nil || paths == nil {
			continue
		}
		for i, path := range paths {
			if to, _, _ := diffparse.Follow(delta, path, 1); to != "" {
				paths[i] = to
			}
		}
		if b, err := json.Marshal(paths); err == nil {
			place[key] = b
		}
	}
	if same := stillOpened(place["opened"], delta); same != nil {
		place["opened"] = same
	} else {
		delete(place, "opened")
	}
	b, err := json.Marshal(place)
	if err != nil {
		return saved
	}
	return b
}

// stillOpened leaves out the functions of which a line has changed, and moves the
// others. Older versions saved only IDs, of which that cannot be known.
func stillOpened(saved json.RawMessage, delta []diffparse.FileDiff) json.RawMessage {
	type function struct {
		ID   string `json:"id"`
		Path string `json:"path"`
		From int    `json:"from"`
		To   int    `json:"to"`
	}
	var all []json.RawMessage
	if json.Unmarshal(saved, &all) != nil {
		return nil
	}
	same := []function{}
next:
	for _, raw := range all {
		var f function
		if json.Unmarshal(raw, &f) != nil || f.From < 1 || f.To < f.From {
			continue
		}
		path, from, _ := diffparse.Follow(delta, f.Path, f.From)
		for i := f.From; i <= f.To; i++ {
			// A line that was put in between moves those after it.
			if p, at, kept := diffparse.Follow(delta, f.Path, i); p == "" || !kept || at-from != i-f.From {
				continue next
			}
		}
		same = append(same, function{f.ID, path, from, from + f.To - f.From})
	}
	b, err := json.Marshal(same)
	if err != nil {
		return nil
	}
	return b
}

func moveFrame(f map[string]any, delta []diffparse.FileDiff) {
	path, _ := f["path"].(string)
	if path == "" {
		return
	}
	n, _ := f["line"].(float64)
	line := int(n)
	to, at, _ := diffparse.Follow(delta, path, max(1, line))
	if to == "" {
		return
	}
	f["path"] = to
	if f["side"] == "old" { // a deleted line is counted in the base
		return
	}
	if home, ok := f["home"].(float64); ok && home >= 1 {
		_, f["home"], _ = diffparse.Follow(delta, path, int(home))
	}
	if line < 1 { // wherever the file opens
		return
	}
	f["line"] = at
	if r, ok := f["range"].(map[string]any); ok {
		for _, end := range []string{"from", "to"} {
			if n, ok := r[end].(float64); ok {
				r[end] = max(1, int(n)+at-line)
			}
		}
	}
}

func withoutOpened(saved json.RawMessage) json.RawMessage {
	var place map[string]json.RawMessage
	if json.Unmarshal(saved, &place) != nil {
		return saved
	}
	delete(place, "opened")
	b, err := json.Marshal(place)
	if err != nil {
		return saved
	}
	return b
}
