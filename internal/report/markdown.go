// Package report renders review comments as a Markdown report.
package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/store"
)

var sections = []struct{ kind, title string }{
	{"blocker", "Blockers"},
	{"question", "Questions"},
	{"remark", "Remarks"},
	{"note", "Notes"},
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// Markdown renders the report. Comments are grouped by kind and ordered by path and line.
func Markdown(res gitx.Resolved, comments []store.Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Review: %s → %s\n", res.HeadName(), res.BaseRef)
	if l := res.About.Link; l != "" {
		fmt.Fprintf(&b, "<%s>\n\n", l)
	}
	if len(comments) == 0 {
		fmt.Fprintf(&b, "`%s..%s` · 0 comments\n\n_No comments._\n", short(res.MergeBaseSHA), short(res.HeadSHA))
		return b.String()
	}
	byKind := map[string][]store.Comment{}
	for _, c := range comments {
		byKind[c.Kind] = append(byKind[c.Kind], c)
	}
	fmt.Fprintf(&b, "`%s..%s` · %d comments (%d blockers, %d questions, %d remarks, %d notes)\n",
		short(res.MergeBaseSHA), short(res.HeadSHA), len(comments),
		len(byKind["blocker"]), len(byKind["question"]), len(byKind["remark"]), len(byKind["note"]))
	for _, s := range sections {
		list := byKind[s.kind]
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Path != list[j].Path {
				return list[i].Path < list[j].Path
			}
			return list[i].Line < list[j].Line
		})
		fmt.Fprintf(&b, "\n## %s\n", s.title)
		for _, c := range list {
			b.WriteString(Item(c))
		}
	}
	return b.String()
}

// Item renders one comment as a Markdown bullet (also used for "copy for GitLab").
func Item(c store.Comment) string {
	loc := fmt.Sprintf("**%s:%d**", c.Path, c.Line)
	if c.Outdated {
		loc += " _(outdated)_"
	}
	body := strings.ReplaceAll(strings.TrimSpace(c.Body), "\n", "\n  ")
	return fmt.Sprintf("- %s — %s\n", loc, body)
}
