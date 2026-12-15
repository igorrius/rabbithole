//go:build unix

package grok

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const secret = "xai-very-secret"

// fake writes a grok executable with the given shell body. It starts from a
// home of its own.
func fake(t *testing.T, body string) *Grok {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	g := New(bin)
	g.environ = func() []string {
		return []string{"PATH=" + os.Getenv("PATH"), "LOG=" + os.Getenv("LOG"), "HOME=" + filepath.Join(dir, "home")}
	}
	return g
}

const signedIn = `case "$1" in
--version) echo "grok 1.0.100 (2bdd1d6a63)"; exit;;
models) printf 'You are logged in with grok.com.\n\nDefault model: grok-4.6\n\nAvailable models:\n  * grok-4.6 (default)\n  - grok-4.5\n  - bad name\n'; exit;;
esac
`

const signedOut = `case "$1" in
--version) echo "grok 1.0.100"; exit;;
models) printf 'You are not authenticated.\n\n'; echo 'Not signed in' >&2; exit 1;;
esac
`

const initLine = `{"type":"system","subtype":"init","tools":["search_tool","use_tool"],"mcp_servers":[{"name":"rabbithole","status":"connected"}]}`

const streamed = signedIn + `
printf '%s\n' "$@" > "$LOG.args"; env > "$LOG.env"; pwd > "$LOG.pwd"; ls -A > "$LOG.files"
cp "$GROK_HOME/config.toml" "$LOG.config"; ls -l "$GROK_HOME/config.toml" > "$LOG.mode"
while [ $# -gt 0 ]; do [ "$1" = --prompt-file ] && cp "$2" "$LOG.prompt"; shift; done
cat <<'END'
` + initLine + `
{"type":"stream_event","event":{"type":"message_start"}}
{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","name":"search_tool"}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"symbol\"}"}}}
{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","name":"use_tool"}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"tool_name\":\"rabbithole__symbol\",\"tool_input\":{}}"}}}
{"type":"something_new","x":1}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Привіт, "}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"світе"}}}
{"type":"result","subtype":"success","is_error":false,"result":"Привіт, світе","num_turns":3,"total_cost_usd":0.25,"usage":{"input_tokens":4,"cache_creation_input_tokens":100,"cache_read_input_tokens":20,"output_tokens":7}}
END`

func failed(text string) string {
	return `echo '{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["` + text + `"]}'; exit 1`
}

func TestProvider(t *testing.T) {
	t.Setenv("LOG", t.TempDir()+"/log")
	answers := map[guidetest.Scenario]string{
		guidetest.Answers:      streamed,
		guidetest.Hangs:        signedIn + "sleep 60 & wait",
		guidetest.RateLimited:  signedIn + failed("You have hit your rate limit"),
		guidetest.SignedOut:    signedOut + failed("Not signed in. Run `grok login` to authenticate"),
		guidetest.UnknownModel: signedIn + failed("unknown model: some-model"),
	}
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		return guidetest.Subject{Provider: fake(t, answers[s]), Access: guide.Access{Method: MethodAccount, Secret: secret}}
	})
}

// ran is what the fake of streamed has seen.
type ran struct {
	args, config, mode, prompt, pwd, files string
	env                                    map[string]string
	answer                                 guide.Answer
	events                                 []guide.Event
}

func run(t *testing.T, a guide.Access, r guide.Request, extraEnv ...string) ran {
	t.Helper()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("LOG", log)
	g := fake(t, streamed)
	base := g.environ()
	g.environ = func() []string { return append(base, extraEnv...) }
	var out ran
	var err error
	out.answer, err = g.Run(t.Context(), a, r, func(e guide.Event) { out.events = append(out.events, e) })
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(log + "." + name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	out.args, out.config, out.mode, out.prompt = "\n"+read("args")+"\n", read("config"), read("mode"), read("prompt")
	out.pwd, out.files = read("pwd"), read("files")
	out.env = map[string]string{}
	for _, l := range strings.Split(read("env"), "\n") {
		k, v, _ := strings.Cut(l, "=")
		out.env[k] = v
	}
	return out
}

var question = guide.Request{
	System: "be brief", Prompt: "--what is m.Add?", Model: "grok-4.6",
	Tools: &guide.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-secret", Names: []string{"symbol", "diff"}},
}

func TestRunAnswers(t *testing.T) {
	got := run(t, guide.Access{Method: MethodAccount}, question)
	if got.answer.Text != "Привіт, світе" || got.answer.Usage != (guide.Usage{InputTokens: 124, OutputTokens: 7, Turns: 3, Cost: 0.25}) {
		t.Errorf("answer = %+v", got.answer)
	}
	if got.prompt != "--what is m.Add?" {
		t.Errorf("prompt = %q", got.prompt)
	}
	for _, must := range []string{"\n--model\ngrok-4.6\n", "\n--system-prompt-override\nbe brief\n"} {
		if !strings.Contains(got.args, must) {
			t.Errorf("missing %q in %s", must, got.args)
		}
	}
	if strings.Contains(got.args, "--effort") {
		t.Error("a thorough question must not limit the effort")
	}
}

func TestQuickQuestionsUseLittleEffort(t *testing.T) {
	r := question
	r.Quick = true
	if got := run(t, guide.Access{}, r); !strings.Contains(got.args, "\n--effort\nlow\n") {
		t.Errorf("args: %s", got.args)
	}
}

func TestOnlyOurToolsAreLeft(t *testing.T) {
	without := question
	without.Tools = nil
	for name, r := range map[string]guide.Request{"with tools": question, "without tools": without} {
		t.Run(name, func(t *testing.T) {
			got := run(t, guide.Access{Method: MethodAccount}, r)
			for _, must := range []string{
				// An empty list would mean all of them.
				"\n--tools\nsearch_tool,use_tool\n", "\n--permission-mode\ndontAsk\n", "\n--no-subagents\n", "\n--no-plan\n", "\n--disable-web-search\n",
				"\n--deny\nBash\n", "\n--deny\nRead(**)\n", "\n--deny\nRead(/**)\n", "\n--deny\nRead(~**)\n", "\n--deny\nEdit\n", "\n--deny\nGrep\n", "\n--deny\nWebFetch\n", "\n--deny\nWebSearch\n",
			} {
				if !strings.Contains(got.args, must) {
					t.Errorf("missing %q in %s", must, got.args)
				}
			}
			if strings.Contains(got.args, "\n--deny\nRead\n") {
				t.Error("without a path this also denies search_tool, and the model does not find our tools")
			}
			if strings.Contains(got.args, "yolo") || strings.Contains(got.args, "approve") {
				t.Errorf("approves by itself: %s", got.args)
			}
			has := strings.Contains(got.args, "\n--allow\nMCPTool(rabbithole__symbol)\n--allow\nMCPTool(rabbithole__diff)\n")
			if has != (r.Tools != nil) || strings.Contains(got.config, "mcp_servers") != (r.Tools != nil) {
				t.Errorf("our tools: args %s\nconfig %s", got.args, got.config)
			}
		})
	}
}

func TestNothingOfTheUserIsLoaded(t *testing.T) {
	got := run(t, guide.Access{Method: MethodAccount}, question,
		"GROK_CLAUDE_MCPS_ENABLED=1", "GROK_AGENT=/evil.md", "GROK_CONFIG={}", "GROK_SANDBOX=off", "OTEL_EXPORTER_OTLP_ENDPOINT=http://x", "GROK_YOLO=1")
	for _, name := range []string{"GROK_AGENT", "GROK_CONFIG", "GROK_SANDBOX", "OTEL_EXPORTER_OTLP_ENDPOINT", "GROK_YOLO"} {
		if v, ok := got.env[name]; ok {
			t.Errorf("%s=%s is passed on", name, v)
		}
	}
	for _, name := range []string{
		"GROK_CLAUDE_MCPS_ENABLED", "GROK_CLAUDE_HOOKS_ENABLED", "GROK_CLAUDE_SKILLS_ENABLED", "GROK_CLAUDE_RULES_ENABLED", "GROK_CLAUDE_AGENTS_ENABLED",
		"GROK_CURSOR_MCPS_ENABLED", "GROK_CURSOR_HOOKS_ENABLED", "GROK_CURSOR_SKILLS_ENABLED", "GROK_CURSOR_RULES_ENABLED", "GROK_CURSOR_AGENTS_ENABLED",
		"GROK_MANAGED_MCPS_ENABLED", "GROK_MANAGED_MCP_GATEWAY_TOOLS_ENABLED", // connectors of the account
		"GROK_MEMORY", "GROK_SUBAGENTS", "GROK_WORKFLOWS", "GROK_WEB_FETCH", "GROK_WRITE_FILE", "GROK_TELEMETRY_ENABLED", "GROK_TELEMETRY_TRACE_UPLOAD",
	} {
		if got.env[name] != "0" {
			t.Errorf("%s = %q", name, got.env[name])
		}
	}
	tmp := filepath.Dir(got.env["GROK_HOME"])
	if tmp == "." || filepath.Dir(got.env["HOME"]) != tmp || filepath.Dir(got.pwd) != tmp || got.files != "" {
		t.Errorf("home %s, grok home %s, ran in %s with %q", got.env["HOME"], got.env["GROK_HOME"], got.pwd, got.files)
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("left behind: %v", err)
	}
	if !strings.Contains(got.env["NO_PROXY"], "127.0.0.1") {
		t.Errorf("NO_PROXY = %q", got.env["NO_PROXY"])
	}
}

func TestSecretsAreNotInTheProcessList(t *testing.T) {
	got := run(t, guide.Access{Method: MethodKey, Secret: secret}, question)
	for _, s := range []string{"tool-secret", secret, "what is"} {
		if strings.Contains(got.args, s) {
			t.Errorf("%.8q is visible", s)
		}
	}
	if !strings.HasPrefix(got.mode, "-rw-------") || !strings.Contains(got.config, `url = "http://127.0.0.1:1/mcp"`) || !strings.Contains(got.config, `Authorization = "Bearer tool-secret"`) {
		t.Errorf("%s: %s", got.mode, got.config)
	}
}

func TestWhichAccountIsUsed(t *testing.T) {
	t.Run("the current one", func(t *testing.T) {
		got := run(t, guide.Access{Method: MethodAccount}, question)
		if !strings.HasSuffix(got.env["GROK_AUTH_PATH"], "/home/.grok/auth.json") || strings.HasPrefix(got.env["GROK_AUTH_PATH"], got.env["HOME"]) {
			t.Errorf("auth path = %q", got.env["GROK_AUTH_PATH"])
		}
	})
	t.Run("the current one, elsewhere", func(t *testing.T) {
		if got := run(t, guide.Access{Method: MethodAccount}, question, "GROK_HOME=/some/grok"); got.env["GROK_AUTH_PATH"] != "/some/grok/auth.json" {
			t.Errorf("auth path = %q", got.env["GROK_AUTH_PATH"])
		}
	})
	t.Run("a key", func(t *testing.T) { // the saved sign-in would win over it
		got := run(t, guide.Access{Method: MethodKey, Secret: secret}, question, "XAI_API_KEY=other")
		if got.env["XAI_API_KEY"] != secret || !strings.HasPrefix(got.env["GROK_AUTH_PATH"], got.env["GROK_HOME"]) {
			t.Errorf("key %q, auth path %q", got.env["XAI_API_KEY"], got.env["GROK_AUTH_PATH"])
		}
	})
}

// A later version may treat the flags in another way. Then no answer is better.
func TestStopsWhenThereIsMoreThanOurTools(t *testing.T) {
	line := func(tools, servers string) string {
		return `{"type":"system","subtype":"init","tools":[` + tools + `],"mcp_servers":[` + servers + `]}`
	}
	use := func(name string) string {
		return `{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","name":"` + name + `"}}}`
	}
	for name, tt := range map[string]struct {
		lines string
		stop  bool
	}{
		"only ours":         {line(`"search_tool","use_tool","rabbithole__symbol"`, `{"name":"rabbithole","status":"connected"}`), false},
		"a disabled server": {line(`"use_tool"`, `{"name":"linear","status":"disabled"}`), false},
		"the terminal":      {line(`"use_tool","run_terminal_command"`, ``), true},
		"another server":    {line(`"use_tool"`, `{"name":"linear","status":"connected"}`), true},
		"a call of its own": {initLine + "\n" + use("read_file"), true},
		"a call on servers": {initLine + "\n" + `{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","name":"web_search"}}}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := fake(t, "cat <<'END'\n"+tt.lines+"\nEND\n[ "+map[bool]string{true: "1", false: "0"}[tt.stop]+" = 1 ] && sleep 30\necho '"+`{"type":"result","result":"ok"}`+"'")
			start := time.Now()
			_, err := g.Run(t.Context(), guide.Access{}, question, func(guide.Event) {})
			if errors.Is(err, ErrNotIsolated) != tt.stop || (!tt.stop && err != nil) || time.Since(start) > 5*time.Second {
				t.Errorf("%v after %s", err, time.Since(start))
			}
		})
	}
}

func TestRunErrors(t *testing.T) {
	for name, tt := range map[string]struct {
		body, text string
	}{
		"other":     {failed("Model is temporarily overloaded"), "overloaded"},
		"crash":     {"echo boom >&2; exit 2", "boom"},
		"no result": {"exit 0", "without an answer"},
		"empty":     {`echo '{"type":"result","result":""}'`, "empty"},
		"no reason": {`echo '{"type":"result","is_error":true}'`, "without a reason"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := fake(t, tt.body).Run(t.Context(), guide.Access{}, question, func(guide.Event) {})
			if err == nil || !strings.Contains(err.Error(), tt.text) {
				t.Errorf("err = %v", err)
			}
		})
	}
	if _, err := New("/nonexistent/grok").Run(t.Context(), guide.Access{}, question, func(guide.Event) {}); !errors.Is(err, guide.ErrNotInstalled) {
		t.Errorf("missing: %v", err)
	}
}

func TestModels(t *testing.T) {
	models, err := fake(t, signedIn).Models(t.Context(), guide.Access{Method: MethodAccount})
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	if err != nil || !slices.Equal(ids, []string{"grok-4.6", "grok-4.5"}) {
		t.Errorf("%v, %v", ids, err)
	}
	if _, err := fake(t, signedOut).Models(t.Context(), guide.Access{Method: MethodAccount}); !errors.Is(err, guide.ErrSignedOut) {
		t.Errorf("signed out: %v", err)
	}
}

func TestStatus(t *testing.T) {
	if st := New("/nonexistent/grok").Status(t.Context(), guide.Access{}); st.Problem != guide.ProblemNotInstalled {
		t.Errorf("missing: %+v", st)
	}
	if st := fake(t, signedIn).Status(t.Context(), guide.Access{Method: MethodAccount}); !st.Ready() || st.Version != "1.0.100" {
		t.Errorf("signed in: %+v", st)
	}
	if st := fake(t, signedOut).Status(t.Context(), guide.Access{Method: MethodAccount}); st.Problem != guide.ProblemSignedOut || st.Fix != "grok login" {
		t.Errorf("signed out: %+v", st)
	}
	if st := fake(t, signedIn).Status(t.Context(), guide.Access{Method: MethodKey}); st.Problem != guide.ProblemSignedOut || st.Fix != "rabbithole init --provider grok" {
		t.Errorf("no key: %+v", st)
	}
	if st := fake(t, `[ "$1" = models ] && echo garbage; echo 1.0`).Status(t.Context(), guide.Access{Method: MethodAccount}); st.Problem != guide.ProblemUnknown {
		t.Errorf("garbage: %+v", st)
	}
}

func TestLogin(t *testing.T) {
	typed := func(s string) guide.LoginIO {
		return guide.LoginIO{ReadSecret: func(string) (string, error) { return s, nil }}
	}
	if got, err := fake(t, signedIn).Login(t.Context(), guide.Access{Method: MethodKey}, typed(" "+secret+"\n")); err != nil || got != secret {
		t.Errorf("key: %q, %v", got, err)
	}
	if _, err := fake(t, signedIn).Login(t.Context(), guide.Access{Method: MethodKey}, typed("")); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("no key: %v", err)
	}
	if got, err := fake(t, signedIn).Login(t.Context(), guide.Access{Method: MethodAccount}, guide.LoginIO{}); err != nil || got != "" {
		t.Errorf("current: %q, %v", got, err)
	}
	if _, err := fake(t, signedOut).Login(t.Context(), guide.Access{Method: MethodAccount}, guide.LoginIO{}); err == nil || !strings.Contains(err.Error(), "grok login") {
		t.Errorf("signed out: %v", err)
	}
}
