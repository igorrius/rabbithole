// Package history finds files that usually change together. What is missing in a
// change cannot be seen in its diff, but earlier changes tell.
package history

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

const (
	minTogether = 4
	minShare    = 0.7
	// minLift: a file that changes all the time is in every change, not with this one.
	minLift = 3
	// maxFiles: a change of everything, such as a new formatter, says nothing.
	maxFiles = 40
	maxFound = 8
)

// Companion is a file that usually changes with one of the change, but has not.
type Companion struct {
	Path string `json:"path"`
	// With is the changed file: in Together of its Of earlier changes Path changed too.
	With     string `json:"with"`
	Together int    `json:"together"`
	Of       int    `json:"of"`
}

// Companions looks for files missing in a change. changes are the files of earlier
// ones, changed those of this one by their old names; exists tells what is still there.
func Companions(changes [][]string, changed []string, exists func(string) bool) []Companion {
	total := 0
	of := map[string]int{}
	together := map[string]map[string]int{}
	for _, files := range changes {
		if len(files) > maxFiles {
			continue
		}
		total++
		for _, f := range files {
			of[f]++
		}
		for _, f := range changed {
			if !slices.Contains(files, f) {
				continue
			}
			if together[f] == nil {
				together[f] = map[string]int{}
			}
			for _, other := range files {
				together[f][other]++
			}
		}
	}
	best := map[string]Companion{}
	for _, f := range changed {
		for other, n := range together[f] {
			share := float64(n) / float64(of[f])
			if n < minTogether || share < minShare || share < minLift*float64(of[other])/float64(total) || slices.Contains(changed, other) || byProduct(other) || !exists(other) {
				continue
			}
			c := Companion{Path: other, With: f, Together: n, Of: of[f]}
			if was, ok := best[other]; !ok || better(c, was) < 0 {
				best[other] = c
			}
		}
	}
	out := []Companion{}
	for _, c := range best {
		out = append(out, c)
	}
	slices.SortFunc(out, better)
	return out[:min(len(out), maxFound)]
}

func better(a, b Companion) int {
	share := func(c Companion) float64 { return float64(c.Together) / float64(c.Of) }
	return cmp.Or(cmp.Compare(share(b), share(a)), cmp.Compare(b.Together, a.Together), cmp.Compare(a.Path, b.Path), cmp.Compare(a.With, b.With))
}

// byProduct reports whether a file only follows others and is written by programs.
func byProduct(p string) bool {
	base := strings.ToLower(path.Base(p))
	return base == "go.sum" || base == "go.work.sum" || strings.HasSuffix(base, ".lock") || strings.HasSuffix(base, "-lock.json") || strings.HasSuffix(base, "-lock.yaml") || strings.HasPrefix(base, "changelog")
}
