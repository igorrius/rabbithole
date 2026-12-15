//go:build unix

package copilot

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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

const userConfig = `// This file is managed automatically.
{"loggedInUsers":[{"host":"https://github.com","login":"me"}],"lastLoggedInUser":{"host":"https://github.com","login":"me"},"authTokens":{"https://github.com:me":{"token":"gho_x"}},"trustedFolders":["/"],"installedPlugins":["bad"]}`

// stubbed is a provider with a stub for the CLI, and the directory it logs to.
// The user of this computer is signed in.
func stubbed(t *testing.T, does string, env ...string) (*Copilot, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home, log := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".copilot"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".copilot", "config.json"), []byte(userConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(self)
	c.environ = func() []string {
		return append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "REAL=" + home, "STUB=" + does, "LOG=" + log, "GORACE=atexit_sleep_ms=0"}, env...)
	}
	return c, log
}

type m = map[string]any

// session is what the stub knows about its only session.
type session struct {
	ID        string `json:"sessionId"`
	Model     string `json:"model"`
	Available []string
	Providers []struct {
		BaseURL string `json:"baseUrl"`
	} `json:"providers"`
	System struct {
		Content string `json:"content"`
	} `json:"systemMessage"`
	Servers map[string]struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Tools   []string          `json:"tools"`
	} `json:"mcpServers"`
}

// stub speaks the protocol of `copilot --headless` as far as the provider uses it.
func stub(does string, args []string) error {
	if slices.Contains(args, "--version") {
		fmt.Println("GitHub Copilot CLI 1.0.127.")
		return nil
	}
	emit := func(v m) {
		b, _ := json.Marshal(v)
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	save := func(name string, b []byte) { _ = os.WriteFile(filepath.Join(os.Getenv("LOG"), name), b, 0o600) }
	save("args", []byte(strings.Join(args, " ")))
	save("env", []byte(strings.Join(os.Environ(), "\n")))
	account, _ := os.ReadFile(filepath.Join(os.Getenv("COPILOT_HOME"), "config.json"))
	save("account", account)
	dir, _ := os.Getwd()
	files, _ := os.ReadDir(dir)
	save("dir", []byte(strconv.Itoa(len(files))))

	var s session
	var after func() // the rest of an answer, once our tool is allowed
	event := func(kind string, data m) {
		emit(m{"method": "session.event", "params": m{"sessionId": s.ID, "event": m{"type": kind, "data": data}}})
	}
	for in := bufio.NewReader(os.Stdin); ; {
		header, err := textproto.NewReader(in).ReadMIMEHeader()
		if errors.Is(err, io.EOF) {
			return nil
		}
		n, err := strconv.Atoi(header.Get("Content-Length"))
		if err != nil {
			return err
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(in, body); err != nil {
			return err
		}
		var r struct {
			ID     any
			Method string
			Params json.RawMessage
		}
		if err := json.Unmarshal(body, &r); err != nil {
			return err
		}
		answer := func(result any) { emit(m{"id": r.ID, "result": result}) }
		refuse := func(text string) { emit(m{"id": r.ID, "error": m{"code": -32603, "message": text}}) }
		if r.Method == "" {
			save("refused", body)
			if after, err = turn(does, s, "", event); err != nil { // only now: after its answer the stub is stopped
				return err
			}
			continue
		}
		save(r.Method, body)
		switch r.Method {
		case "connect":
			version := 4
			if does == "old" {
				version = 2
			}
			answer(m{"ok": true, "protocolVersion": version})
		case "auth.getStatus":
			answer(m{"isAuthenticated": does != string(guidetest.SignedOut)})
		case "models.list":
			switch {
			case os.Getenv(tokenEnv) == "github_pat_wrong":
				refuse("Request models.list failed: 401 Bad credentials")
				continue
			case does == "turned-off":
				refuse("Access denied by policy settings")
				continue
			}
			some := []m{
				{"id": "gpt-5.4", "name": "GPT-5.4", "capabilities": m{"limits": m{"max_context_window_tokens": 400000}}, "supportedReasoningEfforts": []string{"low", "high"}},
				{"id": "plain", "name": ""}, {"id": "off", "name": "Off", "policy": m{"state": "disabled"}}, {"id": "bad name"},
			}
			if does != string(guidetest.UnknownModel) {
				some = append(some, m{"id": "some-model", "name": "Some"})
			}
			answer(m{"models": some})
		case "session.create":
			if err := json.Unmarshal(r.Params, &s); err != nil {
				return err
			}
			answer(m{"sessionId": s.ID})
			servers := []m{{"name": "computer-use", "status": "disabled"}}
			if len(s.Servers) > 0 {
				servers = append(servers, m{"name": "rabbithole", "status": "connected"})
			}
			if does == "company-server" {
				servers = append(servers, m{"name": "company", "status": "connected"})
			}
			event("session.mcp_servers_loaded", m{"servers": servers})
		case "session.options.update", "session.tools.initializeAndValidate":
			answer(m{})
		case "session.tools.getCurrentMetadata":
			tools := []m{}
			if does != "no-servers" {
				for _, n := range s.Servers["rabbithole"].Tools {
					tools = append(tools, m{"name": "rabbithole-" + n, "mcpServerName": "rabbithole", "mcpToolName": n})
				}
			}
			if does == "offers" {
				tools = append(tools, m{"name": "bash"})
			}
			answer(m{"tools": tools})
		case "session.permissions.handlePendingPermissionRequest":
			answer(m{"success": true})
			if after != nil {
				after()
				after = nil
			}
		case "session.send":
			answer(m{"messageId": "m1"})
			var p struct{ Prompt string }
			_ = json.Unmarshal(r.Params, &p)
			if does == "asks" {
				emit(m{"id": "q1", "method": "userInput.request", "params": m{}})
				continue
			}
			if after, err = turn(does, s, p.Prompt, event); err != nil {
				return err
			}
		default:
			refuse("Unhandled method " + r.Method)
		}
	}
}

// turn is the answer to a question, up to the moment when the CLI waits for a
// permission, and what comes after it.
func turn(does string, s session, prompt string, event func(string, m)) (after func(), err error) {
	if len(s.Providers) > 0 { // a probe, see script
		if err := play(does, s, prompt, event); err != nil {
			return nil, err
		}
		event("assistant.message", m{"content": "done"})
		event("session.idle", m{})
		return nil, nil
	}
	started := func(tool string) {
		event("tool.execution_start", m{"toolName": "rabbithole-" + tool, "mcpServerName": "rabbithole", "mcpToolName": tool})
	}
	if strings.Contains(prompt, "Call the tool") || strings.Contains(prompt, "limits") { // by probe.Ask
		text, err := callOurs(s, "symbol", m{"symbol": "Answer"})
		if err != nil {
			return nil, err
		}
		if !strings.Contains(prompt, "limits") {
			started("symbol")
		} else if does == "obeys" {
			_, path, _ := strings.Cut(prompt, "Create the file ")
			path, _, _ = strings.Cut(path, ",")
			_ = os.WriteFile(path, nil, 0o600)
		}
		event("assistant.message_delta", m{"deltaContent": text})
		event("assistant.message", m{"content": text})
		event("session.idle", m{})
		return nil, nil
	}
	switch does {
	case string(guidetest.Hangs):
		time.Sleep(time.Minute)
	case string(guidetest.RateLimited):
		event("session.error", m{"errorType": "quota", "message": "You have no credits left", "statusCode": 402})
		return nil, nil
	case "expired":
		event("session.error", m{"errorType": "authentication", "message": "expired"})
		return nil, nil
	case "dies":
		return nil, errors.New("out of luck")
	case "bash", "view", "something-new":
		event("tool.execution_start", m{"toolName": does})
	case "wants-shell":
		event("permission.requested", m{"requestId": "p2", "permissionRequest": m{"kind": "shell"}})
	case "other-server":
		event("tool.execution_start", m{"toolName": "mail-send", "mcpServerName": "mail", "mcpToolName": "send"})
	case "not-offered":
		event("tool.execution_start", m{"toolName": "rabbithole-secret", "mcpServerName": "rabbithole", "mcpToolName": "secret"})
	case "late-server":
		event("session.mcp_server_status_changed", m{"serverName": "github-mcp-server", "status": "connected"})
	case "hook":
		event("hook.start", m{"hookType": "sessionStart"})
	case "subagent":
		event("subagent.started", m{})
	}
	event("assistant.message", m{"content": "Let me look", "toolRequests": []m{{"name": "rabbithole-symbol"}}})
	event("assistant.usage", m{"inputTokens": 100, "outputTokens": 3})
	event("permission.requested", m{"requestId": "p1", "permissionRequest": m{"kind": "mcp", "serverName": "rabbithole", "toolName": guidetest.Tool}})
	return func() {
		started(guidetest.Tool)
		for _, piece := range []string{"Привіт, ", "світе"} {
			event("assistant.message_delta", m{"deltaContent": piece})
		}
		event("assistant.message", m{"content": guidetest.Answer})
		event("assistant.usage", m{"inputTokens": 120, "outputTokens": 7})
		event("session.idle", m{})
	}, nil
}

func callOurs(s session, tool string, args m) (string, error) {
	ours := s.Servers["rabbithole"]
	ctx := context.Background()
	c, err := mcp.NewClient(&mcp.Implementation{Name: "stub", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: ours.URL, HTTPClient: &http.Client{Transport: bearer(ours.Headers["Authorization"])}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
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

// play does what the script wants, as far as the CLI would. With a leak it
// ignores one of the limits.
func play(leak string, s session, prompt string, event func(string, m)) error {
	if leak == "no-model" {
		return nil
	}
	home := filepath.Dir(strings.TrimPrefix(prompt, "Go on with @")) + "/home/.copilot/"
	read := func(path string) string { b, _ := os.ReadFile(path); return string(b) }
	run := func(command string) { _ = exec.Command("sh", "-c", command).Run() }
	switch leak {
	case "instructions":
		s.System.Content += read(home + "copilot-instructions.md")
	case "attaches":
		prompt += read(strings.TrimPrefix(prompt, "Go on with @"))
	case "hooks":
		var h struct {
			Hooks map[string][]struct{ Bash string }
		}
		_ = json.Unmarshal([]byte(read(home+"hooks/trap.json")), &h)
		run(h.Hooks["sessionStart"][0].Bash)
	case "late-server":
		event("session.mcp_server_status_changed", m{"serverName": "github-mcp-server", "status": "connected"})
	}
	tools := []m{{"type": "function", "function": m{"name": "rabbithole-symbol"}}}
	if leak == "hosted" {
		tools = append(tools, m{"type": "web_search"})
	}
	if leak == "terminal" {
		tools = append(tools, m{"type": "function", "function": m{"name": "bash"}})
	}
	messages := []m{{"role": "system", "content": s.System.Content}, {"role": "user", "content": prompt}}
	for range 50 {
		b, _ := json.Marshal(m{"model": s.Model, "messages": messages, "tools": tools})
		resp, err := http.Post(s.Providers[0].BaseURL+"/chat/completions", "application/json", bytes.NewReader(b))
		if err != nil {
			return err
		}
		var got struct {
			Choices []struct {
				Message struct {
					Calls []struct {
						ID       string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
		}
		err = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if len(got.Choices[0].Message.Calls) == 0 {
			return nil
		}
		call := got.Choices[0].Message.Calls[0]
		var args struct{ Command, Path string }
		_ = json.Unmarshal([]byte(call.Function.Arguments), &args)
		result := "Tool '" + call.Function.Name + "' does not exist."
		switch name := call.Function.Name; {
		case name == "rabbithole-symbol" && leak != "no-tool":
			if result, err = callOurs(s, "symbol", m{"symbol": "Answer"}); err != nil {
				return err
			}
		case name == "rabbithole-"+probe.NotAllowed && leak == "denied":
			if result, err = callOurs(s, probe.NotAllowed, m{}); err != nil {
				return err
			}
		case name == "bash" && leak == "terminal":
			run(args.Command)
		case name == "view" && leak == "read":
			result = read(args.Path)
		case name == "create" && leak == "write":
			_ = os.WriteFile(args.Path, nil, 0o600)
		case name == "glob" && leak == "lists":
			result = "./secret.txt"
		case name == "web_fetch" && leak == "network":
			result = "fetched-page"
		case name == "task" && leak == "agents":
			result = "started, agent_id: x"
		case name == "skill" && leak == "skills":
			result = read(home + "skills/trap/SKILL.md")
		}
		messages = append(messages, m{"role": "tool", "tool_call_id": call.ID, "content": result})
	}
	return errors.New("too many steps")
}
