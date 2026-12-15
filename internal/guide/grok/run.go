package grok

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

// ErrNotIsolated means that the CLI gives the model more than our tools.
var ErrNotIsolated = errors.New("Grok Build gives the model more than the tools of rabbithole, so it was stopped") //nolint:staticcheck // begins with a name

// The CLI offers tools of servers only through these two.
const (
	searchTool = "search_tool"
	useTool    = "use_tool"
)

// streamLine is the part of a line of streaming-messages-json that matters here.
type streamLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`

	// Of the first line.
	Tools   []string `json:"tools"`
	Servers []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"mcp_servers"`

	Event struct {
		Type         string `json:"type"`
		Index        int    `json:"index"`
		ContentBlock struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content_block"`
		Delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	} `json:"event"`

	// Of the last line, with the type "result".
	IsError  bool     `json:"is_error"`
	Errors   []string `json:"errors"`
	Result   string   `json:"result"`
	NumTurns int      `json:"num_turns"`
	Cost     float64  `json:"total_cost_usd"` // 0 if it is not known
	Usage    struct {
		Input         int `json:"input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		Output        int `json:"output_tokens"`
	} `json:"usage"`
}

// arguments of a question. Several of them alone would be enough to keep the
// model away from files and the terminal; a later version may change one.
func arguments(r guide.Request, promptFile string) []string {
	args := []string{
		"--prompt-file", promptFile, "--verbatim", "--output-format", "streaming-messages-json", "--include-partial-messages",
		"--tools", searchTool + "," + useTool, // an empty list would mean all tools
		"--permission-mode", "dontAsk", "--no-subagents", "--no-plan", "--disable-web-search", "--no-auto-update",
	}
	// Read is also about use_tool, which can take its arguments from a file. It
	// needs paths: without one it would deny search_tool too.
	for _, tool := range []string{"Bash", "Read(**)", "Read(/**)", "Read(~**)", "Edit", "Grep", "WebFetch", "WebSearch"} {
		args = append(args, "--deny", tool)
	}
	if r.Tools != nil {
		for _, name := range r.Tools.Names {
			args = append(args, "--allow", "MCPTool("+toolPrefix+name+")")
		}
	}
	if r.System != "" {
		args = append(args, "--system-prompt-override", r.System)
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.Quick {
		args = append(args, "--effort", "low")
	}
	return args
}

// Run implements guide.Runner.
func (g *Grok) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	b, err := g.newBox(a, r.Tools)
	if err != nil {
		return guide.Answer{}, fmt.Errorf("ask Grok Build: %w", err)
	}
	defer b.remove()
	prompt := filepath.Join(b.tmp, "prompt.txt") // the CLI does not read a question from its input
	if err := os.WriteFile(prompt, []byte(r.Prompt), 0o600); err != nil {
		return guide.Answer{}, fmt.Errorf("ask Grok Build: %w", err)
	}
	cmd := b.command(ctx, g.binary, arguments(r, prompt)...)
	stderr := &cli.TailBuffer{Max: 2000}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return guide.Answer{}, fmt.Errorf("ask Grok Build: %w", err)
	}
	if err := cmd.Start(); err != nil {
		if notInstalled(err) {
			return guide.Answer{}, fmt.Errorf("%w. %s", guide.ErrNotInstalled, getIt)
		}
		return guide.Answer{}, fmt.Errorf("ask Grok Build: %w", err)
	}
	last, readErr := readStream(out, g.foreign, on)
	if readErr != nil {
		_ = cmd.Cancel() // nobody reads the output any more, or nobody should go on
	} else if last != nil {
		late := time.AfterFunc(2*time.Second, func() { _ = cmd.Cancel() })
		defer late.Stop()
	}
	waitErr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return guide.Answer{}, ctx.Err()
	case errors.Is(readErr, ErrNotIsolated):
		return guide.Answer{}, readErr
	case last == nil && (readErr != nil || waitErr != nil):
		return guide.Answer{}, fmt.Errorf("grok failed: %w: %s", errors.Join(readErr, waitErr), strings.TrimSpace(stderr.String()))
	case last == nil:
		return guide.Answer{}, errors.New("grok ended without an answer")
	}
	u := last.Usage
	usage := guide.Usage{InputTokens: u.Input + u.CacheCreation + u.CacheRead, OutputTokens: u.Output, Turns: last.NumTurns, Cost: last.Cost}
	switch {
	case last.IsError:
		return guide.Answer{Usage: usage}, explain(*last)
	case strings.TrimSpace(last.Result) == "":
		return guide.Answer{Usage: usage}, errors.New("the answer is empty")
	}
	return guide.Answer{Text: last.Result, Usage: usage}, nil
}

// readStream reports events until the output ends and returns the result line.
// It fails as soon as the model has a tool that is not ours, unless foreign is
// there to be told.
func readStream(r io.Reader, foreign func(string), on func(guide.Event)) (*streamLine, error) {
	calls := map[int]bool{} // blocks that call use_tool; what they call is in their input
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		var l streamLine
		if json.Unmarshal(line, &l) == nil { // lines of other types may look different in later versions
			if l.Type == "result" {
				return &l, nil // whatever still holds the output open does not matter
			}
			if bad := notOurs(l); bad != "" && foreign != nil {
				foreign(bad)
			} else if bad != "" {
				return nil, fmt.Errorf("%w: %s", ErrNotIsolated, bad)
			}
			on(event(l, calls))
		}
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// event says what a line means for the person who waits.
func event(l streamLine, calls map[int]bool) guide.Event {
	e := l.Event
	switch {
	case e.Type == "message_start":
		clear(calls)
	case e.Type == "content_block_start" && e.ContentBlock.Type == "tool_use":
		calls[e.Index] = e.ContentBlock.Name == useTool
		if name, ours := strings.CutPrefix(e.ContentBlock.Name, toolPrefix); ours {
			return guide.Event{Kind: guide.EventTool, Tool: name}
		}
	case e.Type == "content_block_delta" && e.Delta.Type == "text_delta":
		return guide.Event{Kind: guide.EventText, Text: e.Delta.Text}
	case e.Type == "content_block_delta" && e.Delta.Type == "input_json_delta" && calls[e.Index]: // all of the input comes at once
		var call struct {
			Tool string `json:"tool_name"`
		}
		if json.Unmarshal([]byte(e.Delta.PartialJSON), &call) == nil {
			if name, ours := strings.CutPrefix(call.Tool, toolPrefix); ours {
				return guide.Event{Kind: guide.EventTool, Tool: name}
			}
		}
	}
	return guide.Event{Kind: guide.EventAlive}
}

// notOurs names what a line shows that the model must not have, or returns "".
func notOurs(l streamLine) string {
	ours := func(tool string) bool {
		return tool == searchTool || tool == useTool || strings.HasPrefix(tool, toolPrefix)
	}
	if l.Type == "system" && l.Subtype == "init" {
		if i := slices.IndexFunc(l.Tools, func(t string) bool { return !ours(t) }); i >= 0 {
			return "the tool " + l.Tools[i]
		}
		for _, s := range l.Servers {
			if s.Name != serverName && s.Status != "disabled" {
				return "the MCP server " + s.Name
			}
		}
	}
	switch b := l.Event.ContentBlock; {
	case b.Type == "server_tool_use", b.Type == "tool_use" && !ours(b.Name):
		return "a call of " + b.Name
	}
	return ""
}

// explain turns a failed result into an error a person can act on. The CLI
// gives only texts.
func explain(l streamLine) error {
	text := cmp.Or(strings.Join(l.Errors, "; "), l.Result)
	lower := strings.ToLower(text)
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(lower, p) })
	}
	switch {
	case has("not signed in", "grok login", "unauthorized", "status 401", "invalid api key", "incorrect api key"):
		return fmt.Errorf("%w: %s", guide.ErrSignedOut, text)
	case has("rate limit", "usage limit", "free usage", "free limit", "status 429", "credits"):
		return fmt.Errorf("%w: %s", guide.ErrRateLimited, text)
	case has("model") && has("unknown", "not found", "does not exist", "not available", "invalid model"):
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, text)
	}
	return errors.New(cmp.Or(text, "grok reported an error without a reason"))
}
