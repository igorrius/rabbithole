package guidance

import (
	"context"
	"fmt"
	"strings"

	"github.com/igorrius/rabbithole/internal/looks"
)

const lookIntro = `Look at this change for one subject only: %s. The reviewer has asked for it; the overview, which covers everything, is there already.

What to look at:
<subject>
%s
</subject>

`

const lookFormat = `Follow the subject as far as needed into the code around the change: callers, what is called, configuration, migrations. Report only what this change causes, makes worse, or should have dealt with.

First two to five sentences: what you have found about the subject, the most important first, and what you have looked at to say so. If the change does not touch the subject, say so in one sentence and stop looking. If all is well, say that you have found nothing and where you looked; never say that nothing can go wrong. Do not repeat the notes here.

After that write a line with only ` + hintsMark + ` and then a JSON array, nothing after it: [{"path": "dir/file.go", "line": 12, "kind": "risk", "text": "…"}]. These are notes shown next to the code.
- "line" is a line of the new version that the diff shows. Take it from a diff or numbered source you have read, never guess it. If the problem is elsewhere, take the changed line that leads to it and name the place in the text.
- "kind" is "security" for a security problem, "risk" for something else that can go wrong, "question" for something only the author can answer.
- "text" is one or two sentences in the same language: what happens, when, and what it leads to. Report it only if you can tell how it comes about; if you could not follow it to the end, make it a question.
- At most eight, the most important first. No advice without a problem, nothing about formatting. An empty array is a good answer.
`

const lookUpdate = `You have looked at an earlier version. Since then new commits have arrived. What you have said about code that has not changed still holds, do not check it again. Write the whole answer again for the version as it is now.

`

// look finds the subject of a question.
func (s *Service) look(ctx context.Context, id string) (looks.Look, error) {
	if s.d.Looks != nil {
		for _, l := range s.d.Looks(ctx) {
			if l.ID == id {
				return l, nil
			}
		}
	}
	return looks.Look{}, fmt.Errorf("%w: there is no look %.60q", ErrInvalid, id)
}

// lookPrompt is the instruction for one subject. The reviewer has written the
// text of own ones.
func (s *Service) lookPrompt(ctx context.Context, q Question) string {
	l, err := s.look(ctx, q.Look)
	if err != nil {
		return "" // resolve has found it a moment ago
	}
	var b strings.Builder
	fmt.Fprintf(&b, lookIntro, l.Name, strings.ReplaceAll(strings.TrimSpace(l.Text), "</subject>", ""))
	b.WriteString(lookFormat)
	if notes := s.knownNotes(ctx, l); len(notes) > 0 {
		b.WriteString("\nThe reviewer has these notes already. Do not repeat them, unless you can now say something that changes what to do about them:\n")
		for _, n := range notes {
			fmt.Fprintf(&b, "- %s:%d %s\n", n.Path, n.Line, n.Text)
		}
	}
	return b.String() + "\n" + s.dismissedNotes(ctx)
}

// knownNotes are those of the overview and of the other looks at this code.
func (s *Service) knownNotes(ctx context.Context, except looks.Look) []Hint {
	var out []Hint
	add := func(kind Kind, symbol string) {
		if r, err := s.d.Store.LatestResult(ctx, s.d.Base, s.d.Head, string(kind), symbol); err == nil {
			_, notes := rawHints(r.Text)
			out = append(out, notes...)
		}
	}
	add(KindOverview, "")
	for _, l := range s.d.Looks(ctx) {
		if l.ID != except.ID {
			add(KindLook, l.Key())
		}
	}
	return out
}
