package claude

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

const (
	serverName = "rabbithole"
	toolPrefix = "mcp__" + serverName + "__"
)

// streamLine is the part of a stream-json line that matters here.
type streamLine struct {
	Type  string `json:"type"`
	Event struct {
		Type         string `json:"type"`
		ContentBlock struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content_block"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`

	// Of the last line, with the type "result".
	IsError        bool     `json:"is_error"`
	APIErrorStatus int      `json:"api_error_status"`
	Result         string   `json:"result"`
	Errors         []string `json:"errors"` // instead of Result, if the CLI itself has failed
	NumTurns       int      `json:"num_turns"`
	Usage          struct {
		Input         int `json:"input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		Output        int `json:"output_tokens"`
	} `json:"usage"`
}

// Run implements guide.Runner. The CLI runs in an empty directory with all
// settings, hooks, built-in tools and other servers turned off.
func (c *Claude) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	tmp, err := os.MkdirTemp("", "rabbithole-claude-")
	if err != nil {
		return guide.Answer{}, fmt.Errorf("ask Claude: %w", err)
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "empty")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return guide.Answer{}, fmt.Errorf("ask Claude: %w", err)
	}
	if c.workDir != "" {
		dir = c.workDir
	}
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--setting-sources", "", "--strict-mcp-config", "--tools", "", "--permission-prompts", "none",
		"--disable-slash-commands", "--no-session-persistence",
	}
	if r.System != "" {
		args = append(args, "--system-prompt", r.System)
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.Quick {
		args = append(args, "--effort", "low")
	}
	if r.Tools != nil {
		file := filepath.Join(tmp, "mcp.json")
		if err := writeMCPConfig(file, *r.Tools); err != nil {
			return guide.Answer{}, fmt.Errorf("ask Claude: %w", err)
		}
		names := make([]string, len(r.Tools.Names))
		for i, n := range r.Tools.Names {
			names[i] = toolPrefix + n
		}
		args = append(args, "--mcp-config", file, "--allowedTools", strings.Join(names, ","))
	}

	cmd := c.command(ctx, a, dir, args...)
	cli.KillGroup(cmd)
	cmd.Stdin = strings.NewReader(r.Prompt)
	stderr := &cli.TailBuffer{Max: 2000}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return guide.Answer{}, fmt.Errorf("ask Claude: %w", err)
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return guide.Answer{}, fmt.Errorf("%w. %s", guide.ErrNotInstalled, getIt)
		}
		return guide.Answer{}, fmt.Errorf("ask Claude: %w", err)
	}
	last, readErr := readStream(out, on)
	if readErr != nil {
		_ = cmd.Cancel() // nobody reads the output any more
	} else if last != nil {
		late := time.AfterFunc(2*time.Second, func() { _ = cmd.Cancel() })
		defer late.Stop()
	}
	waitErr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return guide.Answer{}, ctx.Err()
	case last == nil && (readErr != nil || waitErr != nil):
		return guide.Answer{}, fmt.Errorf("claude failed: %w: %s", errors.Join(readErr, waitErr), strings.TrimSpace(stderr.String()))
	case last == nil:
		return guide.Answer{}, errors.New("claude ended without an answer")
	case last.IsError:
		return guide.Answer{}, explain(*last)
	case strings.TrimSpace(last.Result) == "":
		return guide.Answer{}, errors.New("the answer is empty")
	}
	u := last.Usage
	return guide.Answer{Text: last.Result, Usage: guide.Usage{InputTokens: u.Input + u.CacheCreation + u.CacheRead, OutputTokens: u.Output, Turns: last.NumTurns}}, nil
}

// readStream reports events until the output ends and returns the result line.
func readStream(r io.Reader, on func(guide.Event)) (*streamLine, error) {
	var last *streamLine
	br := bufio.NewReader(r) // lines can be megabytes long
	for {
		line, err := br.ReadBytes('\n')
		var l streamLine
		if json.Unmarshal(line, &l) == nil { // lines of other types may look different in later versions
			switch {
			case l.Type == "result":
				return &l, nil // whatever still holds the output open does not matter
			case l.Type == "stream_event" && l.Event.Type == "content_block_start" && l.Event.ContentBlock.Type == "tool_use":
				on(guide.Event{Kind: guide.EventTool, Tool: strings.TrimPrefix(l.Event.ContentBlock.Name, toolPrefix)})
			case l.Type == "stream_event" && l.Event.Type == "content_block_delta" && l.Event.Delta.Type == "text_delta":
				on(guide.Event{Kind: guide.EventText, Text: l.Event.Delta.Text})
			default:
				on(guide.Event{Kind: guide.EventAlive})
			}
		}
		if errors.Is(err, io.EOF) {
			return last, nil
		}
		if err != nil {
			return last, err
		}
	}
}

// explain turns a failed result into an error a person can act on.
func explain(l streamLine) error {
	reason := cmp.Or(l.Result, strings.Join(l.Errors, "; "))
	text := strings.ToLower(reason)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	switch {
	case l.APIErrorStatus == 401 || has("not logged in", "/login", "failed to authenticate", "invalid api key"):
		return fmt.Errorf("%w: %s", guide.ErrSignedOut, reason)
	case l.APIErrorStatus == 429 || has("session limit", "usage limit", "weekly limit", "rate limit", "hit your limit", "hour limit", "credit balance", "out of usage", "usage credits"):
		return fmt.Errorf("%w: %s", guide.ErrRateLimited, reason)
	case has("issue with the selected model"):
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, reason)
	}
	return errors.New(cmp.Or(reason, "claude reported an error without a reason"))
}

func writeMCPConfig(file string, t guide.ToolServer) error {
	type server struct {
		Type    string            `json:"type"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	}
	b, err := json.Marshal(map[string]map[string]server{"mcpServers": {
		serverName: {Type: "http", URL: t.URL, Headers: map[string]string{"Authorization": "Bearer " + t.Token}},
	}})
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o600)
}
