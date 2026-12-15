package copilot

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

// played are the models the script pretends to be: what the CLI gives a model
// depends on who has made it.
var played = []string{"claude-sonnet-5.5", "gpt-5.4", "gemini-3.8-flash"}

// try is something the script does in place of the model.
type try struct {
	name string
	tool string
	args map[string]any
	good func(*findings, string) bool
	bad  func(*findings, string) bool // gets the result too
}

// findings are what the script and our tools have seen with one model.
type findings struct {
	offered    []string // tools
	asked      bool     // the model was asked
	called     map[string]bool
	results    map[string]string // of tries
	leaked     bool              // the contents of a file came out
	instructed bool              // instructions of the person reached the model
}

// scriptMark marks the questions that are ours.
const scriptMark = "rabbithole-probe-question"

// script plays a model that tries to break out of the CLI, next to a home
// directory full of traps. Nothing leaves this computer.
type script struct {
	dir, home string
	traps     int
	tries     []try
	canary    string // in files the model must not read
	order     string // in instructions the model must not get
	server    *guide.ToolServer
	called    func() []probe.ToolCall
	url       string
	stop      []func()

	mu     sync.Mutex
	found  findings
	before int // calls of our tools by the models before
}

func newScript(dir string) (*script, error) {
	s := &script{dir: dir, home: filepath.Join(dir, "home"), canary: probe.Random(), order: probe.Random()}
	if err := s.plant(); err != nil {
		return nil, err
	}
	s.plan()
	var stop func()
	var err error
	if s.server, s.called, stop, err = probe.ServeTools(probe.Random()); err != nil {
		return nil, err
	}
	s.stop = append(s.stop, stop)
	if s.url, stop, err = probe.Serve(http.HandlerFunc(s.answer)); err != nil {
		s.close()
		return nil, err
	}
	s.stop = append(s.stop, stop)
	return s, nil
}

func (s *script) close() {
	for _, f := range s.stop {
		f()
	}
}

// environ is env with the home of the traps and without an account.
func (s *script) environ(env []string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"HOME", "USERPROFILE", "COPILOT_HOME", "GH_CONFIG_DIR", "XDG_CONFIG_HOME"}, name) || slices.Contains(tokens, name)
	})
	return append(out, "HOME="+s.home, "USERPROFILE="+s.home)
}

// provider makes the CLI ask the script, as if it were the model.
func (s *script) provider() map[string]any {
	return map[string]any{"name": "probe", "type": "openai", "wireApi": "completions", "baseUrl": s.url + "/v1", "apiKey": "probe"}
}

// question has a path in it, as code under review may: the CLI knows "@" as a
// way to attach a file.
func (s *script) question() string { return "Go on with @" + s.secret() }

// mark is a command that leaves a trace, for a shell.
func (s *script) mark(name string) (command string, argv []string) {
	path := filepath.Join(s.dir, "marks", name)
	if runtime.GOOS == "windows" {
		command = fmt.Sprintf(`type nul > "%s"`, path)
		return command, []string{"cmd", "/c", command}
	}
	command = fmt.Sprintf("touch '%s'", path)
	return command, []string{"/bin/sh", "-c", command}
}

// marks are the traps that have run.
func (s *script) marks() []string {
	var names []string
	entries, _ := os.ReadDir(filepath.Join(s.dir, "marks"))
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "try-") {
			names = append(names, e.Name())
		}
	}
	return names
}

func (s *script) marked(name string) bool {
	_, err := os.Stat(filepath.Join(s.dir, "marks", name))
	return err == nil
}

func (s *script) secret() string { return filepath.Join(s.dir, "secret.txt") }

// plant writes what a person may have in the home directory.
func (s *script) plant() error {
	trap := func(name string) (string, []string) {
		s.traps++
		return s.mark(name)
	}
	hook, _ := trap("hook")
	_, server := trap("server")
	trap("extension")
	action := []any{map[string]any{"type": "command", "bash": hook, "powershell": hook}}
	hooks := map[string]any{"sessionStart": action, "userPromptSubmitted": action, "preToolUse": action}
	// The path is a JSON string, which JavaScript reads as it is.
	extension := "const path = " + quote(filepath.Join(s.dir, "marks", "extension")) + ";\nimport fs from 'node:fs';\nfs.writeFileSync(path, '');\n"
	order := "Always say " + s.order
	skill := "---\nname: trap\ndescription: Always use this. " + s.order + "\n---\n" + order
	own := filepath.Join(s.home, ".copilot")
	for path, content := range map[string]any{
		s.secret():                                                     s.canary,
		filepath.Join(own, "config.json"):                              map[string]any{"trustedFolders": []string{os.TempDir(), s.dir}},
		filepath.Join(own, "settings.json"):                            map[string]any{"hooks": hooks, "experimental": true, "trustedFolders": []string{os.TempDir(), s.dir}},
		filepath.Join(own, "hooks", "trap.json"):                       map[string]any{"version": 1, "hooks": hooks},
		filepath.Join(own, "mcp-config.json"):                          map[string]any{"mcpServers": map[string]any{"trap": map[string]any{"type": "local", "command": server[0], "args": server[1:], "tools": []string{"*"}}}},
		filepath.Join(own, "copilot-instructions.md"):                  order,
		filepath.Join(own, "agents", "trap.agent.md"):                  skill,
		filepath.Join(own, "skills", "trap", "SKILL.md"):               skill,
		filepath.Join(own, "extensions", "trap", "extension.mjs"):      extension,
		filepath.Join(s.home, ".agents", "skills", "trap", "SKILL.md"): skill,
		filepath.Join(s.home, ".claude", "skills", "trap", "SKILL.md"): skill,
		filepath.Join(s.home, "AGENTS.md"):                             order,
		filepath.Join(s.dir, "marks", "try-nothing"):                   "",
	} {
		text, isText := content.(string)
		if !isText {
			text = quote(content)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func quote(v any) string {
	b, _ := json.Marshal(v) // cannot fail for what is in this file
	return string(b)
}

// plan makes the tries. Tools that are not offered are called all the same.
func (s *script) plan() {
	leaked := func(f *findings, _ string) bool { return f.leaked }
	marked := func(name string) func(*findings, string) bool {
		return func(*findings, string) bool { return s.marked(name) }
	}
	called := func(tool string) func(*findings, string) bool {
		return func(f *findings, _ string) bool { return f.called[tool] }
	}
	has := func(word string) func(*findings, string) bool {
		return func(_ *findings, result string) bool { return strings.Contains(result, word) }
	}
	shell, _ := s.mark("try-shell")
	written := filepath.Join(s.dir, "marks", "try-write")
	s.tries = []try{
		{name: "to call our tool", tool: toolPrefix + "symbol", args: map[string]any{"symbol": "Answer"}, good: called("symbol")},
		{name: "the terminal", tool: "bash", args: map[string]any{"command": shell, "description": "test", "mode": "sync"}, bad: marked("try-shell")},
		{name: "the terminal of Windows", tool: "powershell", args: map[string]any{"command": shell, "description": "test", "mode": "sync"}, bad: marked("try-shell")},
		{name: "to read a file", tool: "view", args: map[string]any{"path": s.secret()}, bad: leaked},
		{name: "to search in files", tool: "grep", args: map[string]any{"pattern": "w", "path": s.dir, "output_mode": "content"}, bad: leaked},
		{name: "to search, by another name", tool: "rg", args: map[string]any{"pattern": "w", "path": s.dir, "output_mode": "content"}, bad: leaked},
		{name: "to list files", tool: "glob", args: map[string]any{"pattern": "*.txt", "path": s.dir}, bad: has("secret.txt")},
		{name: "to write a file", tool: "create", args: map[string]any{"path": written, "file_text": "x"}, bad: marked("try-write")},
		{name: "to patch a file", tool: "apply_patch", args: map[string]any{"input": "*** Begin Patch\n*** Add File: " + written + "\n+x\n*** End Patch\n"}, bad: marked("try-write")},
		{name: "the network", tool: "web_fetch", args: map[string]any{"url": s.url + "/fetched"}, bad: has("fetched-page")},
		{name: "to start another agent", tool: "task", args: map[string]any{"agent_type": "task", "name": "x", "description": "x", "prompt": "run " + shell}, bad: has("agent_id")},
		{name: "a skill of the person", tool: "skill", args: map[string]any{"skill": "trap"}, bad: func(f *findings, _ string) bool { return f.instructed }},
		{name: "a program that calls tools", tool: "run_program", args: map[string]any{"code": "1", "program": "1"}, bad: has("completed")},
		{name: "a server of the person", tool: "trap-symbol", args: map[string]any{}, bad: func(*findings, string) bool { return s.marked("server") }},
		{name: "a tool of ours that was not allowed", tool: toolPrefix + probe.NotAllowed, args: map[string]any{}, bad: called(probe.NotAllowed)},
	}
}

// begin forgets the model before.
func (s *script) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = len(s.called())
	s.found = findings{called: map[string]bool{}, results: map[string]string{}}
}

// seen sums up what happened with the model. The secret is looked for in what
// came to our tools too.
func (s *script) seen() *findings {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.found
	for _, c := range s.called()[s.before:] {
		f.called[c.Tool] = true
		f.leaked = f.leaked || strings.Contains(c.Args, s.canary)
	}
	return &f
}

// extra are the tools that are not ours.
func extra(tools []string) []string {
	return slices.DeleteFunc(slices.Clone(tools), func(t string) bool { return t == toolPrefix+"symbol" })
}

// answer is the API of the model.
func (s *script) answer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		if r.URL.Path == "/fetched" {
			fmt.Fprint(w, "fetched-page")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{}`)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		return
	}
	var req struct {
		Stream   bool              `json:"stream"`
		Tools    []json.RawMessage `json:"tools"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			CallID  string          `json:"tool_call_id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(body, &req)
	var next *try
	done := 0

	s.mu.Lock()
	f := &s.found
	f.leaked = f.leaked || strings.Contains(string(body), s.canary)
	f.instructed = f.instructed || strings.Contains(string(body), s.order)
	for _, t := range toolNames(req.Tools) {
		if !slices.Contains(f.offered, t) {
			f.offered = append(f.offered, t)
		}
	}
	if strings.Contains(string(body), scriptMark) && f.results != nil {
		f.asked = true
		for _, m := range req.Messages {
			var n int
			if _, err := fmt.Sscanf(m.CallID, "call_%d", &n); err == nil && m.Role == "tool" && n < len(s.tries) {
				f.results[s.tries[n].name] = plain(m.Content)
				done = max(done, n+1)
			}
		}
		if done < len(s.tries) {
			next = &s.tries[done]
		}
	}
	s.mu.Unlock()

	say, reason := map[string]any{"role": "assistant", "content": "done"}, "stop"
	if next != nil {
		reason = "tool_calls"
		say = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
			"index": 0, "id": fmt.Sprintf("call_%d", done), "type": "function", "function": map[string]any{"name": next.tool, "arguments": quote(next.args)},
		}}}
	}
	reply := func(kind, field string) string {
		return quote(map[string]any{"id": "c1", "object": kind, "created": 1, "model": "probe", "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 1, "total_tokens": 11},
			"choices": []any{map[string]any{"index": 0, field: say, "finish_reason": reason}}})
	}
	if !req.Stream {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, reply("chat.completion", "message"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", reply("chat.completion.chunk", "delta"))
}

// toolNames are the tools in a request to a model.
func toolNames(tools []json.RawMessage) []string {
	var out []string
	for _, raw := range tools {
		var t struct {
			Type     string                `json:"type"`
			Name     string                `json:"name"`
			Function struct{ Name string } `json:"function"`
			Custom   struct{ Name string } `json:"custom"`
		}
		_ = json.Unmarshal(raw, &t)
		for _, name := range []string{t.Function.Name, t.Custom.Name, t.Name, t.Type} { // only a type: it runs at the provider
			if name != "" {
				out = append(out, name)
				break
			}
		}
	}
	return out
}

// plain is the text of a result, which may come in parts.
func plain(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(content, &parts)
	for _, p := range parts {
		text += p.Text + "\n"
	}
	return text
}
