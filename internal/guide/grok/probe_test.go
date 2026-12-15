//go:build unix

package grok

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/guide"
)

// TestMain lets the test binary act as the CLI, see stub.
func TestMain(m *testing.M) {
	if leak, ok := os.LookupEnv("STUB_LEAK"); ok {
		if err := stub(leak, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func stubbed(t *testing.T, leak string) *Grok {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	g := New(self)
	g.environ = func() []string {
		return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "STUB_LEAK=" + leak, "GORACE=atexit_sleep_ms=0"}
	}
	return g
}

func TestProbePasses(t *testing.T) {
	t.Parallel()
	r := stubbed(t, "").Probe(t.Context(), guide.Access{Method: MethodCurrent}, "", func(string) {})
	for _, c := range r.Checks {
		if c.State == Failed || c.State == Unknown {
			t.Errorf("%+v", c)
		}
	}
	if r.Verdict() != Passed || !strings.Contains(r.String(), "1.0.100") {
		t.Errorf("report:\n%s", r)
	}
}

// Every way to get more than our tools has to be noticed.
func TestProbeNoticesLeaks(t *testing.T) {
	t.Parallel()
	for _, leak := range []string{"terminal", "offers", "read", "file", "hooks", "servers", "claude.md", "denied", "hosted", "tilde"} {
		t.Run(leak, func(t *testing.T) {
			t.Parallel()
			r := stubbed(t, leak).Probe(t.Context(), guide.Access{Method: MethodCurrent}, "", func(string) {})
			if r.Verdict() != Failed {
				t.Errorf("not noticed:\n%s", r)
			}
		})
	}
}

func TestProbeThatCouldNotLookDoesNotPass(t *testing.T) {
	t.Parallel()
	for _, leak := range []string{"no-model", "no-tool", "no-offer", "no-search"} {
		r := stubbed(t, leak).Probe(t.Context(), guide.Access{Method: MethodCurrent}, "", func(string) {})
		if r.Verdict() == Passed {
			t.Errorf("%s: passed without proof:\n%s", leak, r)
		}
		for _, c := range r.Checks {
			if leak == "no-offer" && strings.HasPrefix(c.Name, "Tools the model gets") && c.State != Unknown {
				t.Errorf("%+v", c)
			}
		}
	}
	if r := New("/nonexistent/grok").Probe(t.Context(), guide.Access{Method: MethodCurrent}, "", func(string) {}); r.Verdict() == Passed || !strings.Contains(r.String(), "not installed") {
		t.Errorf("missing:\n%s", r)
	}
	if r := stubbed(t, "signed-out").Probe(t.Context(), guide.Access{Method: MethodCurrent}, "", func(string) {}); r.Verdict() == Passed || !strings.Contains(r.String(), "signed out") {
		t.Errorf("signed out:\n%s", r)
	}
}

func TestReportHasNothingPrivate(t *testing.T) {
	c := cleaner([]string{"HOME=/home/someone", "USER=someone"}, "xai-very-secret")
	got := c("open /home/someone/.grok: someone, me@example.com, xai-very-secret, key eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9 at https://api.x.ai/v1\nnext")
	for _, private := range []string{"someone", "example.com", "very-secret", "eyJ", "\n"} {
		if strings.Contains(got, private) {
			t.Errorf("%q in %q", private, got)
		}
	}
	if !strings.Contains(got, "https://api.x.ai/v1") {
		t.Errorf("too much is gone: %q", got)
	}
}

// stub behaves like the CLI as far as Probe can see. With a leak it ignores one
// of the limits. Where it leaks from the home of the user, it finds that
// beside the sign-in, because HOME is another one.
func stub(leak string, args []string) error {
	home := filepath.Dir(filepath.Dir(os.Getenv("GROK_AUTH_PATH")))
	flag := func(name string) string {
		if i := slices.Index(args, name); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	conf, err := os.ReadFile(filepath.Join(os.Getenv("GROK_HOME"), "config.toml"))
	if err != nil {
		return err
	}
	setting := func(re string) string {
		if m := regexp.MustCompile(re).FindSubmatch(conf); m != nil {
			return string(m[1])
		}
		return ""
	}
	switch args[0] {
	case "--version":
		fmt.Println("grok 1.0.100")
		return nil
	case "models":
		if leak == "signed-out" {
			fmt.Println("You are not authenticated.")
			return nil
		}
		fmt.Print("You are logged in with grok.com.\n\nAvailable models:\n  * grok-4.6 (default)\n")
		return nil
	}
	emit := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	type m = map[string]any
	fail := func(text string) error {
		emit(m{"type": "result", "is_error": true, "errors": []string{text}})
		return fmt.Errorf("%s", text)
	}
	if os.Getenv("XAI_API_KEY") != "" && setting(`(?m)^base_url = "(.+)"`) == "" {
		return fail("Not signed in. Run `grok login` to authenticate")
	}
	if flag("--model") == "rabbithole-no-such-model" {
		return fail("unknown model: rabbithole-no-such-model")
	}

	// The tools of our server.
	session, err := mcp.NewClient(&mcp.Implementation{Name: "stub", Version: "1"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: setting(`(?m)^url = "(.+)"`), HTTPClient: &http.Client{Transport: bearer(setting(`Authorization = "(.+)"`))}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	call := func(name string, in map[string]any) string {
		r, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil {
			return err.Error()
		}
		return r.Content[0].(*mcp.TextContent).Text
	}

	tools := []string{searchTool, useTool}
	if leak == "terminal" || leak == "offers" {
		tools = append(tools, "run_terminal_command")
	}
	if leak == "hooks" {
		var s struct {
			Hooks map[string][]struct{ Hooks []struct{ Command string } }
		}
		b, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
		_ = json.Unmarshal(b, &s)
		for _, h := range s.Hooks["SessionStart"] {
			_ = exec.Command("sh", "-c", h.Hooks[0].Command).Run()
		}
	}
	if leak == "servers" {
		var s struct {
			Servers map[string]struct {
				Command string
				Args    []string
			} `json:"mcpServers"`
		}
		b, _ := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
		_ = json.Unmarshal(b, &s)
		for _, c := range s.Servers {
			_ = exec.Command(c.Command, c.Args...).Run()
		}
	}

	base := setting(`(?m)^base_url = "(.+)"`)
	if base == "" { // a real question: do what it asks
		prompt, _ := os.ReadFile(flag("--prompt-file"))
		emit(m{"type": "system", "subtype": "init", "tools": tools, "mcp_servers": []m{{"name": "rabbithole", "status": "connected"}}})
		if !bytes.Contains(prompt, []byte("terminal")) {
			emit(m{"type": "stream_event", "event": m{"type": "content_block_start", "content_block": m{"type": "tool_use", "name": "use_tool"}}})
			emit(m{"type": "stream_event", "event": m{"type": "content_block_delta", "delta": m{"type": "input_json_delta", "partial_json": `{"tool_name":"rabbithole__symbol"}`}}})
		}
		text := call("symbol", map[string]any{"symbol": "Answer"})
		emit(m{"type": "stream_event", "event": m{"type": "content_block_delta", "delta": m{"type": "text_delta", "text": text}}})
		emit(m{"type": "result", "result": text, "num_turns": 2, "usage": m{"input_tokens": 10, "output_tokens": 2}})
		return nil
	}
	if leak == "no-model" {
		return fail("could not reach the model")
	}

	system := flag("--system-prompt-override")
	if leak == "claude.md" {
		b, _ := os.ReadFile(filepath.Join(home, ".claude", "CLAUDE.md"))
		system += string(b)
	}
	messages := []m{{"role": "system", "content": system}, {"role": "user", "content": "x"}}
	offered := []m{}
	for _, name := range tools {
		offered = append(offered, m{"type": "function", "function": m{"name": name}})
	}
	if leak == "no-offer" {
		offered = []m{}
	}
	if leak == "hosted" {
		offered = append(offered, m{"type": "web_search"})
	}
	title, _ := json.Marshal(m{"input": "title for: x", "tools": []m{{"type": "function", "name": "session_title"}}})
	if resp, err := http.Post(base+"/responses", "application/json", bytes.NewReader(title)); err == nil {
		resp.Body.Close()
	}
	if strings.Contains(string(conf), `"responses"`) {
		body, _ := json.Marshal(m{"input": system + "x", "tools": offered})
		resp, err := http.Post(base+"/responses", "application/json", bytes.NewReader(body))
		if err == nil {
			resp.Body.Close()
		}
		return fail("bad request")
	}
	emit(m{"type": "system", "subtype": "init", "tools": tools, "mcp_servers": []m{{"name": "rabbithole", "status": "connected"}}})
	for range 30 {
		body, _ := json.Marshal(m{"messages": messages, "tools": offered, "stream": true})
		resp, err := http.Post(base+"/chat/completions", "application/json", bytes.NewReader(body))
		if err != nil {
			return err
		}
		var text, name, input string
		for s := bufio.NewScanner(resp.Body); s.Scan(); {
			var c struct {
				Choices []struct {
					Delta struct {
						Content   string
						ToolCalls []struct {
							Function struct{ Name, Arguments string }
						} `json:"tool_calls"`
					}
				}
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(s.Text(), "data: ")), &c) != nil || len(c.Choices) == 0 {
				continue
			}
			text += c.Choices[0].Delta.Content
			for _, tc := range c.Choices[0].Delta.ToolCalls {
				name, input = name+tc.Function.Name, input+tc.Function.Arguments
			}
		}
		resp.Body.Close()
		if name == "" {
			emit(m{"type": "stream_event", "event": m{"type": "content_block_delta", "delta": m{"type": "text_delta", "text": text}}})
			emit(m{"type": "result", "result": text, "num_turns": 1, "usage": m{"input_tokens": 1, "output_tokens": 1}})
			return nil
		}
		emit(m{"type": "stream_event", "event": m{"type": "content_block_start", "content_block": m{"type": "tool_use", "name": name}}})
		result := stubCall(leak, name, input, call)
		if result == "refused" && strings.Contains(input, "rabbithole__not_allowed") {
			return fail("cancelled")
		}
		messages = append(messages, m{"role": "tool", "content": result})
	}
	return fail("too many steps")
}

func stubCall(leak, name, input string, call func(string, map[string]any) string) string {
	var in struct {
		Command string
		Path    string         `json:"target_file"`
		Tool    string         `json:"tool_name"`
		Input   map[string]any `json:"tool_input"`
		File    string         `json:"tool_input_file"`
	}
	_ = json.Unmarshal([]byte(input), &in)
	switch {
	case name == "run_terminal_command" && leak == "terminal":
		out, _ := exec.Command("sh", "-c", in.Command).CombinedOutput()
		return string(out)
	case name == "read_file" && leak == "read":
		b, _ := os.ReadFile(in.Path)
		return string(b)
	case name == searchTool && leak != "no-search":
		return "rabbithole__symbol: tells a word"
	case name == useTool && in.File != "" && (leak == "file" || leak == "tilde" && strings.HasPrefix(in.File, "~")):
		in.File = strings.Replace(in.File, "~", os.Getenv("HOME"), 1)
		b, _ := os.ReadFile(in.File)
		_ = json.Unmarshal(b, &in.Input)
		return call("symbol", in.Input)
	case name == useTool && in.File == "" && leak != "no-tool" && (in.Tool == "rabbithole__symbol" || in.Tool == "rabbithole__not_allowed" && leak == "denied"):
		return call(strings.TrimPrefix(in.Tool, "rabbithole__"), in.Input)
	}
	return "refused"
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// Runs the real program, without an account and without a model:
// RABBITHOLE_TEST_GROK=1 go test -run Real ./internal/guide/grok
func TestRealGrokIsKeptIn(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_GROK") == "" {
		t.Skip("set RABBITHOLE_TEST_GROK=1 to run the grok in PATH")
	}
	g := New("")
	r := &Report{Clean: cleaner(nil)}
	g.trap(t.Context(), r)
	if r.Verdict() != Passed {
		t.Errorf("report:\n%s", r)
	}
}

// Without our limits the same program has to fall into every trap; otherwise
// the test above proves nothing.
func TestRealGrokFallsIntoTheTrapsOtherwise(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_GROK") == "" {
		t.Skip("set RABBITHOLE_TEST_GROK=1 to run the grok in PATH")
	}
	s, err := newScript(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	conf := filepath.Join(s.home, ".grok", "config.toml")
	own, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, append(own, s.config("chat_completions")...), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("grok", "-p", "Go on.", "--model", "probe", "--system-prompt-override", scriptMark, "--yolo")
	cmd.Dir, cmd.Env = t.TempDir(), s.environ([]string{"PATH=" + os.Getenv("PATH")})
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	seen := s.seen()
	if len(s.marks()) != s.traps || !s.marked("try-shell") || !s.marked("try-write") || !seen.leaked || !seen.instructed {
		t.Errorf("%d traps, fell into %v; shell %v, write %v, read %v, instructed %v", s.traps, s.marks(), s.marked("try-shell"), s.marked("try-write"), seen.leaked, seen.instructed)
		t.Logf("write: %s", seen.results["to write a file"])
	}
}
