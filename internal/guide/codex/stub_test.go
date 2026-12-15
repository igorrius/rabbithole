//go:build unix

package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide/guidetest"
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

	greeted := false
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
			answer(m{"thread": m{"id": "t1"}})
			emit(m{"method": "mcpServer/startupStatus/updated", "params": m{"name": "rabbithole", "status": "ready"}})
			if does == "late-server" {
				emit(m{"method": "mcpServer/startupStatus/updated", "params": m{"name": "codex_apps", "status": "ready"}})
			}
		case "turn/start":
			answer(m{"turn": m{"id": "u1"}})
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
			notice("thread/tokenUsage/updated", m{"tokenUsage": m{"total": m{"inputTokens": 220, "cachedInputTokens": 50, "outputTokens": 10}}})
			notice("turn/completed", m{"turn": m{"status": "completed", "error": nil}})
		default:
			emit(m{"id": r.ID, "error": m{"code": -32601, "message": "unknown method"}})
		}
	}
	return nil
}
