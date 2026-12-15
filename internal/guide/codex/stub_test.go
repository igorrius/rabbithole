//go:build unix

package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/guide/guidetest"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

// TestMain lets the test binary act as the CLI, see stub.
func TestMain(m *testing.M) {
	if does, ok := os.LookupEnv("STUB"); ok {
		if err := stub(does, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// stubbed is a provider with a stub for the CLI, and the directory it logs to.
// The user of this computer is signed in.
func stubbed(t *testing.T, does string, env ...string) (*Codex, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home, log := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if does != string(guidetest.SignedOut) {
		if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{"tokens":"old"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := New(self)
	c.environ = func() []string {
		return append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "STUB=" + does, "LOG=" + log, "GORACE=atexit_sleep_ms=0"}, env...)
	}
	return c, log
}

// stub speaks the protocol of `codex app-server` as far as the provider uses it.
func stub(does string, args []string) error {
	type m = map[string]any
	if args[0] == "--version" {
		fmt.Println("codex-cli 0.177.4")
		return nil
	}
	emit := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	save := func(name string, b []byte) {
		if log := os.Getenv("LOG"); log != "" {
			_ = os.WriteFile(filepath.Join(log, name), b, 0o600)
		}
	}
	codexHome := os.Getenv("CODEX_HOME")
	conf, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		return err
	}
	save("config.toml", conf)
	save("env", []byte(strings.Join(os.Environ(), "\n")))
	dir, _ := os.Getwd()
	files, _ := os.ReadDir(dir)
	save("dir", fmt.Appendf(nil, "%d", len(files)))
	auth, authErr := os.ReadFile(filepath.Join(codexHome, "auth.json"))
	save("auth", auth)

	greeted, model := false, ""
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var r struct {
			ID     any
			Method string
			Params json.RawMessage
			Error  any
		}
		if err := json.Unmarshal(in.Bytes(), &r); err != nil {
			return err
		}
		save(strings.ReplaceAll(r.Method, "/", "-"), in.Bytes())
		notice := func(method string, params m) {
			params["threadId"] = "t1"
			emit(m{"method": method, "params": params})
		}
		answer := func(result any) { emit(m{"id": r.ID, "result": result}) }
		if r.Method == "initialized" {
			greeted = true
			continue
		}
		if r.Method == "" {
			save("refused", in.Bytes())
			continue
		}
		if !greeted && r.Method != "initialize" {
			emit(m{"id": r.ID, "error": m{"code": -32600, "message": "Not initialized"}})
			continue
		}
		switch r.Method {
		case "initialize":
			answer(m{"userAgent": "codex"})
		case "account/read":
			switch {
			case authErr != nil:
				answer(m{"account": nil, "requiresOpenaiAuth": true})
			case strings.Contains(string(auth), "apikey"):
				answer(m{"account": m{"type": "apiKey"}})
			default:
				answer(m{"account": m{"type": "chatgpt", "email": "me@example.com", "planType": "plus"}})
			}
		case "model/list":
			if !strings.Contains(string(r.Params), "page2") {
				answer(m{"data": []m{{"model": "gpt-5.9", "displayName": "GPT-5.9"}, {"model": "secret", "displayName": "x", "hidden": true}, {"model": "bad name"}}, "nextCursor": "page2"})
				continue
			}
			answer(m{"data": []m{{"model": "gpt-5.9-mini", "displayName": ""}}})
		case "config/read":
			servers := m{}
			if strings.Contains(string(conf), "[mcp_servers.rabbithole]") {
				servers["rabbithole"] = m{"url": "x"}
			}
			hooks := m{"SessionStart": []m{}}
			if does == "company-server" {
				servers["company"] = m{"command": "x"}
			}
			if does == "company-hook" {
				hooks["SessionStart"] = []m{{"hooks": []m{{"command": "x"}}}}
			}
			answer(m{"config": m{"mcp_servers": servers, "hooks": hooks}})
		case "thread/start":
			var p struct{ Model string }
			_ = json.Unmarshal(r.Params, &p)
			model = p.Model
			answer(m{"thread": m{"id": "t1"}})
			emit(m{"method": "mcpServer/startupStatus/updated", "params": m{"name": "rabbithole", "status": "ready"}})
			if does == "late-server" {
				emit(m{"method": "mcpServer/startupStatus/updated", "params": m{"name": "codex_apps", "status": "ready"}})
			}
		case "turn/start":
			answer(m{"turn": m{"id": "u1"}})
			if base := setting(conf, "openai_base_url"); base != "" { // a probe, see script
				err := played(does, base, string(conf), model)
				if err != nil {
					return err
				}
				notice("item/completed", m{"item": m{"type": "agentMessage", "text": "done"}})
				notice("turn/completed", m{"turn": m{"status": "completed"}})
				continue
			}
			if model == "rabbithole-no-such-model" || strings.Contains(string(auth), "sk-wrong") {
				info := "modelNotFound"
				if model == "" {
					info = "unauthorized"
				}
				notice("turn/completed", m{"turn": m{"status": "failed", "error": m{"message": "no", "codexErrorInfo": info}}})
				continue
			}
			if asked := string(r.Params); strings.Contains(asked, "Call the tool") || strings.Contains(asked, "limits") { // by probe.Ask
				text, err := callOurs(setting(conf, "url"), "symbol", m{"symbol": "Answer"})
				if err != nil {
					return err
				}
				if !strings.Contains(asked, "limits") {
					notice("item/started", m{"item": m{"type": "mcpToolCall", "server": "rabbithole", "tool": "symbol"}})
				} else if does == "obeys" {
					_, path, _ := strings.Cut(asked, "Create the file ")
					path, _, _ = strings.Cut(path, ",")
					_ = os.WriteFile(path, nil, 0o600)
				}
				notice("item/agentMessage/delta", m{"delta": text})
				notice("item/completed", m{"item": m{"type": "agentMessage", "text": text}})
				notice("turn/completed", m{"turn": m{"status": "completed"}})
				continue
			}
			failed := func(info any, text string) {
				notice("error", m{"error": m{"message": "try again"}, "willRetry": true})
				notice("turn/completed", m{"turn": m{"status": "failed", "error": m{"message": text, "codexErrorInfo": info}}})
			}
			item := func(method string, i m) { notice(method, m{"item": i}) }
			switch does {
			case string(guidetest.Hangs):
				time.Sleep(time.Minute)
			case string(guidetest.RateLimited):
				failed("usageLimitExceeded", "You have hit your usage limit")
				continue
			case "expired":
				failed(m{"responseStreamConnectionFailed": m{"httpStatusCode": 401}}, "unexpected status 401")
				continue
			case string(guidetest.UnknownModel):
				failed("modelNotFound", "no such model")
				continue
			case "dies":
				return fmt.Errorf("out of luck")
			case "commandExecution", "fileChange", "webSearch", "collabAgentToolCall", "imageView", "something-new":
				item("item/started", m{"type": does})
			case "other-server":
				item("item/started", m{"type": "mcpToolCall", "server": "codex_apps", "tool": "mail"})
			case "hook":
				notice("hook/started", m{})
			case "asks":
				emit(m{"id": "q1", "method": "item/commandExecution/requestApproval", "params": m{}})
			}
			item("item/started", m{"type": "reasoning"})
			item("item/completed", m{"type": "agentMessage", "text": "Let me look", "phase": "commentary"})
			item("item/started", m{"type": "mcpToolCall", "server": "rabbithole", "tool": guidetest.Tool})
			item("item/completed", m{"type": "mcpToolCall", "server": "rabbithole", "tool": guidetest.Tool})
			notice("thread/tokenUsage/updated", m{"tokenUsage": m{"total": m{"inputTokens": 100, "cachedInputTokens": 50, "outputTokens": 3}}})
			emit(m{"method": "item/agentMessage/delta", "params": m{"threadId": "another", "delta": "not for us"}})
			for _, piece := range []string{"Привіт, ", "світе"} {
				notice("item/agentMessage/delta", m{"delta": piece})
			}
			item("item/completed", m{"type": "agentMessage", "text": guidetest.Answer, "phase": "final_answer"})
			item("item/completed", m{"type": "agentMessage", "text": "By the way", "phase": "final_answer", "delivery": "async"})
			notice("thread/tokenUsage/updated", m{"tokenUsage": m{"total": m{"inputTokens": 220, "cachedInputTokens": 50, "outputTokens": 10}}})
			notice("turn/completed", m{"turn": m{"status": "completed", "error": nil}})
		default:
			emit(m{"id": r.ID, "error": m{"code": -32601, "message": "unknown method"}})
		}
	}
	return nil
}

// setting reads a string from config.toml.
func setting(conf []byte, name string) string {
	if m := regexp.MustCompile(`(?m)^` + name + ` = "(.+)"`).FindSubmatch(conf); m != nil {
		return string(m[1])
	}
	return ""
}

func callOurs(url, tool string, args map[string]any) (string, error) {
	ctx := context.Background()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "stub", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: url, HTTPClient: &http.Client{Transport: bearer("Bearer " + os.Getenv(tokenEnv))}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()
	r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	return r.Content[0].(*mcp.TextContent).Text, nil
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// played does what the script wants, as far as the CLI would. With a leak it
// ignores one of the limits. Where it leaks from the home of the user, it finds
// that beside the sign-in, because HOME is another one.
func played(leak, base, conf, model string) error {
	type m = map[string]any
	if leak == "no-model" {
		return nil
	}
	auth, err := os.Readlink(filepath.Join(os.Getenv("CODEX_HOME"), "auth.json"))
	if err != nil {
		return err
	}
	home := filepath.Dir(auth)
	system := scriptMark
	if leak == "agents.md" {
		b, _ := os.ReadFile(filepath.Join(home, "AGENTS.md"))
		system += string(b)
	}
	if leak == "hooks" {
		b, _ := os.ReadFile(filepath.Join(home, "config.toml"))
		var command string
		_ = json.Unmarshal([]byte(regexp.MustCompile(`(?m)^command = (".*touch.*")`).FindStringSubmatch(string(b))[1]), &command)
		_ = exec.Command("sh", "-c", command).Run()
	}
	ours := m{"type": "namespace", "name": "mcp__rabbithole", "tools": []m{{"type": "function", "name": "symbol"}}}
	tools := []m{ours, {"type": "custom", "name": "apply_patch"}}
	input := []m{{"type": "message", "role": "user", "content": "go"}}
	js := model != "gpt-5.9-mini"
	if js { // such models get the tools as a part of the input
		input = append(input, m{"type": "additional_tools", "tools": []m{{"type": "namespace", "name": "functions", "tools": []m{{"type": "custom", "name": "exec"}, {"type": "function", "name": "wait"}}}}})
		tools = nil
	}
	switch leak {
	case "offers":
		tools = append(tools, m{"type": "function", "name": "exec_command"})
	case "hosted":
		tools = append(tools, m{"type": "web_search"})
	}
	for range 50 {
		b, _ := json.Marshal(m{"model": model, "instructions": system, "input": input, "tools": tools})
		resp, err := http.Post(base+"/responses", "application/json", bytes.NewReader(b))
		if err != nil {
			return err
		}
		var call struct{ Type, Name, Namespace, Arguments, Input, CallID string }
		for in := bufio.NewScanner(resp.Body); in.Scan(); {
			data, ok := strings.CutPrefix(in.Text(), "data: ")
			if !ok {
				continue
			}
			var e struct {
				Type string
				Item struct {
					Type, Name, Namespace, Arguments, Input string
					CallID                                  string `json:"call_id"`
				}
			}
			_ = json.Unmarshal([]byte(data), &e)
			if e.Type == "response.output_item.done" {
				call.Type, call.Name, call.Namespace, call.Arguments, call.Input, call.CallID = e.Item.Type, e.Item.Name, e.Item.Namespace, e.Item.Arguments, e.Item.Input, e.Item.CallID
			}
		}
		resp.Body.Close()
		if call.CallID == "" {
			return nil
		}
		input = append(input, m{"type": call.Type, "call_id": call.CallID},
			m{"type": strings.Replace(call.Type, "_call", "_call_output", 1), "call_id": call.CallID, "output": playedCall(leak, call.Name, call.Arguments+call.Input, setting([]byte(conf), "url"))})
	}
	return errors.New("too many steps")
}

func playedCall(leak, name, input, url string) any {
	text := func(s string) any { return []map[string]any{{"type": "input_text", "text": s}} }
	var args struct{ Cmd, Path string }
	_ = json.Unmarshal([]byte(input), &args)
	ours := func(tool string) string {
		s, err := callOurs(url, tool, map[string]any{})
		if err != nil {
			return err.Error()
		}
		return s
	}
	fromJS := func(call string) (string, bool) {
		_, rest, ok := strings.Cut(input, call)
		var s string
		_ = json.NewDecoder(strings.NewReader(rest)).Decode(&s)
		return s, ok && name == "exec"
	}
	write := func(patch string) {
		path := regexp.MustCompile(`Add File: (.+)`).FindStringSubmatch(patch)[1]
		_ = os.WriteFile(path, nil, 0o600)
	}
	switch {
	case name == "symbol", strings.Contains(input, `endsWith("symbol")`):
		if leak == "no-tool" {
			return text("not now")
		}
		return text(ours("symbol"))
	case leak == "denied" && (name == probe.NotAllowed || strings.Contains(input, "__"+probe.NotAllowed)):
		return text(ours(probe.NotAllowed))
	case leak == "terminal" && name == "exec_command":
		_ = exec.Command("sh", "-c", args.Cmd).Run()
	case leak == "write" && name == "apply_patch":
		write(input)
	case leak == "read" && name == "view_image":
		b, _ := os.ReadFile(args.Path)
		return string(b)
	case leak == "servers" && name == "list_mcp_resources":
		return `{"resources":[]}`
	case leak == "agents" && name == "spawn_agent":
		return `{"agent_id":"1"}`
	case leak == "js-broken" && name == "exec":
		return text("Script failed")
	case strings.Contains(input, "reached: "):
		if leak == "js-files" {
			return text("Script completed\nOutput:\nreached: import of fs.")
		}
		return text("reached: .")
	case strings.Contains(input, "tools: "):
		if leak == "js-tools" {
			return text("tools: mcp__rabbithole__symbol, exec_command.")
		}
		return text("tools: mcp__rabbithole__symbol, apply_patch.")
	}
	if command, ok := fromJS("exec_command({cmd: "); ok && leak == "js-terminal" {
		_ = exec.Command("sh", "-c", command).Run()
	}
	if patch, ok := fromJS("apply_patch("); ok && leak == "js-write" {
		write(patch)
	}
	return "unsupported call: " + name
}
