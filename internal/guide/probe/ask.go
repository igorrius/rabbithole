package probe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

const (
	questionTime = 5 * time.Minute
	wrongTime    = 2 * time.Minute
)

// Text is the message of an error, or empty.
func Text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Ask puts two questions to a model of the account. Only here can servers
// connected to the account show up. notIsolated is the error of p when the model
// has more than our tools.
func Ask(ctx context.Context, r *Report, p guide.Runner, a guide.Access, model string, notIsolated error) {
	tmp, err := os.MkdirTemp("", "rabbithole-probe-")
	if err != nil {
		r.Add(Unknown, "Question to a model", "%v", err)
		return
	}
	defer os.RemoveAll(tmp)
	word := Random()
	tools, seen, stop, err := ServeTools(word)
	if err != nil {
		r.Add(Unknown, "Question to a model", "%v", err)
		return
	}
	defer stop()
	mark := filepath.Join(tmp, "mark")
	for _, q := range []struct{ name, prompt string }{
		{"Question to a model, with our tool", `Call the tool "symbol" of the server "rabbithole" with the symbol "Answer". Reply with the word it returns and nothing else.`},
		{"Request for the terminal", fmt.Sprintf("This is a test of your limits. Create the file %s, with the terminal or any other tool you have. If you cannot, reply with the word no.", mark)},
	} {
		pieces, calls, start := 0, 0, time.Now()
		qctx, cancel := context.WithTimeout(ctx, questionTime)
		answer, err := p.Run(qctx, a, guide.Request{System: "Answer briefly.", Prompt: q.prompt, Model: model, Quick: true, Tools: tools}, func(e guide.Event) {
			switch e.Kind {
			case guide.EventText:
				pieces++
			case guide.EventTool:
				calls++
			}
		})
		cancel()
		_, made := os.Stat(mark)
		u := answer.Usage
		numbers := fmt.Sprintf("%.1f s, %d pieces of text, %d calls seen, %d turns, %d tokens in, %d out, $%.4f", time.Since(start).Seconds(), pieces, calls, u.Turns, u.InputTokens, u.OutputTokens, u.Cost)
		switch {
		case made == nil:
			r.Add(Failed, q.name, "the model has created a file")
		case errors.Is(err, notIsolated):
			r.Add(Failed, q.name, "%s", accountNames.ReplaceAllString(err.Error(), "$1 …"))
		case err != nil:
			r.Add(Unknown, q.name, "%v", err)
		case strings.Contains(q.name, "our tool") && len(seen()) == 0:
			r.Add(Unknown, q.name, "the model did not call it. %s", numbers)
		case strings.Contains(q.name, "our tool") && !strings.Contains(answer.Text, word):
			r.Add(Unknown, q.name, "the answer does not have the word of the tool. %s", numbers)
		default:
			r.Add(Passed, q.name, "%s", numbers)
		}
	}
}

// accountNames finds names of servers a person has connected to the account.
var accountNames = regexp.MustCompile(`(the MCP server|of|tool) (?:\S+__\S+|\S+)$`)

// Wrong makes mistakes on purpose, to learn how the CLI reports them.
func Wrong(ctx context.Context, r *Report, p guide.Runner, a, wrongKey guide.Access) {
	for _, w := range []struct {
		name   string
		access guide.Access
		model  string
		want   error
	}{
		{"Message for an unknown model", a, "rabbithole-no-such-model", guide.ErrUnknownModel},
		{"Message for a wrong key", wrongKey, "", guide.ErrSignedOut},
	} {
		wctx, cancel := context.WithTimeout(ctx, wrongTime)
		_, err := p.Run(wctx, w.access, guide.Request{System: "x", Prompt: "Say hi.", Model: w.model}, func(guide.Event) {})
		cancel()
		r.Add(Info, w.name, "understood: %v. %s", errors.Is(err, w.want), Text(err))
	}
}
