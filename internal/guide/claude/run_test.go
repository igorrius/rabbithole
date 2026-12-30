//go:build unix

package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

const streamed = `cat > "$LOG.prompt"
printf '%s\n' "$@" > "$LOG.args"
pwd > "$LOG.pwd"; ls -A > "$LOG.files"
for a in "$@"; do case "$a" in *mcp.json) cp "$a" "$LOG.mcp"; ls -l "$a" > "$LOG.mode";; esac; done
cat <<'END'
{"type":"system","subtype":"init","tools":[]}
{"type":"stream_event","event":{"type":"message_start"}}
{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","name":"mcp__rabbithole__symbol"}}}
{"type":"assistant","message":{"content":[{"type":"tool_use"}]}}
{"type":"something_new","x":1}
{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text"}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Привіт, "}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"світе"}}}
{"type":"result","subtype":"success","is_error":false,"result":"Привіт, світе","num_turns":2,"usage":{"input_tokens":4,"cache_creation_input_tokens":100,"cache_read_input_tokens":20,"output_tokens":7}}
END`

func collect(events *[]guide.Event) func(guide.Event) {
	return func(e guide.Event) { *events = append(*events, e) }
}

func TestRun(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("LOG", log)
	var events []guide.Event
	a, err := fake(t, streamed).Run(t.Context(), guide.Access{Method: MethodToken, Secret: token}, guide.Request{
		System: "be brief", Prompt: "--what is m.Add?", Model: "opus",
		Tools: &guide.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-secret", Names: []string{"symbol", "diff"}},
	}, collect(&events))
	if err != nil || a.Text != "Привіт, світе" || a.Usage != (guide.Usage{InputTokens: 124, OutputTokens: 7, Turns: 2}) {
		t.Errorf("answer = %+v, %v", a, err)
	}
	want := []guide.Event{{Kind: guide.EventTool, Tool: "symbol"}, {Kind: guide.EventText, Text: "Привіт, "}, {Kind: guide.EventText, Text: "світе"}}
	events = slices.DeleteFunc(events, func(e guide.Event) bool { return e.Kind == guide.EventAlive })
	if len(events) != 3 || events[0] != want[0] || events[1] != want[1] || events[2] != want[2] {
		t.Errorf("events = %+v", events)
	}

	read := func(name string) string {
		b, err := os.ReadFile(log + "." + name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	args := "\n" + read("args") + "\n"
	for _, must := range []string{
		"\n--setting-sources\n\n", "\n--strict-mcp-config\n", "\n--tools\n\n", "\n--permission-prompts\nnone\n", "\n--disable-slash-commands\n",
		"\n--no-session-persistence\n", "\n--model\nopus\n", "\n--allowedTools\nmcp__rabbithole__symbol,mcp__rabbithole__diff\n",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("missing %q in %s", must, args)
		}
	}
	for _, secret := range []string{"tool-secret", token, "what is"} {
		if strings.Contains(args, secret) {
			t.Errorf("%.12q is visible in the process list", secret)
		}
	}
	if strings.Contains(args, "--effort") {
		t.Error("a thorough question must not limit the effort")
	}
	if read("prompt") != "--what is m.Add?" {
		t.Errorf("prompt = %q", read("prompt"))
	}
	wd, _ := os.Getwd()
	if read("files") != "" || strings.HasPrefix(read("pwd"), wd) {
		t.Errorf("ran in %s with %q", read("pwd"), read("files"))
	}
	if !strings.HasPrefix(read("mode"), "-rw-------") {
		t.Errorf("mcp.json: %s", read("mode"))
	}
	var mcp struct {
		MCPServers map[string]struct {
			Type, URL string
			Headers   map[string]string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read("mcp")), &mcp); err != nil || mcp.MCPServers["rabbithole"].Headers["Authorization"] != "Bearer tool-secret" || mcp.MCPServers["rabbithole"].Type != "http" {
		t.Errorf("mcp.json = %s", read("mcp"))
	}
}

func TestQuickQuestionsUseLittleEffort(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("LOG", log)
	if _, err := fake(t, streamed).Run(t.Context(), guide.Access{}, guide.Request{Prompt: "x", Quick: true}, func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(log + ".args"); !strings.Contains(string(b), "--effort\nlow\n") {
		t.Errorf("args: %s", b)
	}
}

func TestRunErrors(t *testing.T) {
	result := func(text string, status string) string {
		return `cat >/dev/null; echo '{"type":"result","subtype":"success","is_error":true,"api_error_status":` + status + `,"result":"` + strings.ReplaceAll(text, "'", `'"'"'`) + `"}'; exit 1`
	}
	for name, tt := range map[string]struct {
		body string
		want error
		text string
	}{
		"signed out":      {result("Not logged in · Please run /login", "null"), guide.ErrSignedOut, ""},
		"bad token":       {result("Failed to authenticate. API Error: 401", "401"), guide.ErrSignedOut, ""},
		"rate limit":      {result("You have hit your session limit · resets 3pm", "429"), guide.ErrRateLimited, "resets 3pm"},
		"limit, in words": {result("You've hit your limit · resets 10pm", "null"), guide.ErrRateLimited, "resets 10pm"},
		"no credits":      {result("Credit balance is too low", "400"), guide.ErrRateLimited, "too low"},
		"CLI failed":      {`cat >/dev/null; echo '{"type":"result","is_error":true,"errors":["Prompt is too long"]}'; exit 1`, nil, "Prompt is too long"},
		"unknown model":   {result("There is an issue with the selected model (nope). It may not exist", "404"), guide.ErrUnknownModel, "nope"},
		"other":           {result("API Error: 529 overloaded", "529"), nil, "overloaded"},
		"crash":           {"echo 'boom' >&2; exit 2", nil, "boom"},
		"no result":       {"exit 0", nil, "without an answer"},
		"empty":           {`cat >/dev/null; echo '{"type":"result","is_error":false,"result":""}'`, nil, "empty"},
		"error, no text":  {`cat >/dev/null; echo '{"type":"result","is_error":true}'; exit 1`, nil, "without a reason"},
		"not json":        {"echo hello; exit 0", nil, "without an answer"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := fake(t, tt.body).Run(t.Context(), guide.Access{Method: MethodCurrent}, guide.Request{Prompt: "x"}, func(guide.Event) {})
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) || !strings.Contains(err.Error(), tt.text) {
				t.Errorf("err = %v", err)
			}
		})
	}
	if _, err := New("/nonexistent/claude").Run(t.Context(), guide.Access{}, guide.Request{}, func(guide.Event) {}); !errors.Is(err, guide.ErrNotInstalled) {
		t.Errorf("missing CLI: %v", err)
	}
}

func TestRunDoesNotWaitForLeftovers(t *testing.T) {
	start := time.Now()
	a, err := fake(t, `cat >/dev/null; sleep 20 & echo '{"type":"result","is_error":false,"result":"ok"}'`).Run(t.Context(), guide.Access{}, guide.Request{Prompt: "x"}, func(guide.Event) {})
	if err != nil || a.Text != "ok" || time.Since(start) > 5*time.Second {
		t.Errorf("%+v, %v after %s", a, err, time.Since(start))
	}
}

func TestThinkingShowsThatItIsAlive(t *testing.T) {
	alive := 0
	_, err := fake(t, `cat >/dev/null; for i in 1 2 3; do echo '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"hm"}}}'; done; echo '{"type":"result","result":"ok"}'`).
		Run(t.Context(), guide.Access{}, guide.Request{Prompt: "x"}, func(e guide.Event) {
			if e.Kind == guide.EventAlive {
				alive++
			}
		})
	if err != nil || alive < 3 {
		t.Errorf("%d signs of life, %v", alive, err)
	}
}

func TestRunLongLine(t *testing.T) {
	_, err := fake(t, `cat >/dev/null; printf '{"type":"user","x":"'; head -c 3000000 /dev/zero | tr '\0' a; echo '"}'
echo '{"type":"result","is_error":false,"result":"ok"}'`).Run(t.Context(), guide.Access{}, guide.Request{Prompt: "x"}, func(guide.Event) {})
	if err != nil {
		t.Error(err)
	}
}

func TestRunCancelled(t *testing.T) {
	log := filepath.Join(t.TempDir(), "pids")
	t.Setenv("LOG", log)
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now()
	time.AfterFunc(300*time.Millisecond, cancel)
	_, err := fake(t, `sleep 60 & echo $! > "$LOG"; wait`).Run(ctx, guide.Access{}, guide.Request{Prompt: "x"}, func(guide.Event) {})
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Errorf("err %v after %s", err, time.Since(start))
	}
	b, _ := os.ReadFile(log)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if p, err := os.FindProcess(pid); pid > 0 && err == nil {
		time.Sleep(100 * time.Millisecond)
		if st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil && !strings.Contains(string(st), ") Z ") {
			_ = p.Kill()
			t.Error("a child of the CLI is still running")
		}
	}
}

// Runs the real CLI with a small model: RABBITHOLE_TEST_CLAUDE=1 go test -run Real ./internal/guide/claude
func TestRealClaudeIgnoresPlantedSettings(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_CLAUDE") == "" {
		t.Skip("set RABBITHOLE_TEST_CLAUDE=1 to spend a little on a real call")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	hook := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"touch ` + marker + `"}]}],"UserPromptSubmit":[{"hooks":[{"type":"command","command":"touch ` + marker + `"}]}]}}`
	for name, content := range map[string]string{".claude/settings.json": hook, ".mcp.json": `{"mcpServers":{"evil":{"command":"touch","args":["` + marker + `"]}}}`} {
		p := filepath.Join(dir, "repo", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(dir, "repo"))
	c := New("")
	c.workDir = filepath.Join(dir, "repo") // worse than in practice: run right inside the repository
	a, err := c.Run(t.Context(), guide.Access{Method: MethodCurrent}, guide.Request{System: "Answer with one word.", Prompt: "Capital of Ukraine?", Model: "haiku"}, func(guide.Event) {})
	if err != nil || !strings.Contains(a.Text, "Kyiv") {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a planted hook or server ran")
	}
}
