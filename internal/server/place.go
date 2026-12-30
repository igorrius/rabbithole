package server

import (
	"encoding/json"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// movePlace brings the lines of a saved place to where they are in a newer
// commit, and its files to their new names. The rest of it belongs to the UI and
// stays as it is, also files that are gone: the UI drops them.
func movePlace(saved json.RawMessage, delta []diffparse.FileDiff) json.RawMessage {
	var place map[string]json.RawMessage
	if json.Unmarshal(saved, &place) != nil {
		return saved
	}
	for _, key := range []string{"stack", "future"} {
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
	b, err := json.Marshal(place)
	if err != nil {
		return saved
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
