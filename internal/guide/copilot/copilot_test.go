//go:build unix

package copilot

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const secret = "github_pat_very_secret"

var (
	current  = guide.Access{Method: MethodCurrent}
	question = guide.Request{
		System: "be brief", Prompt: "what is m.Add?", Model: "gpt-5.4",
		Tools: &guide.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-secret", Names: []string{"symbol", "diff"}},
	}
)

func TestProvider(t *testing.T) {
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		c, _ := stubbed(t, string(s))
		return guidetest.Subject{Provider: c, Access: guide.Access{Method: MethodCurrent, Secret: secret}}
	})
}

func run(t *testing.T, a guide.Access, r guide.Request, env ...string) (guide.Answer, func(string) string) {
	t.Helper()
	c, log := stubbed(t, string(guidetest.Answers), env...)
	answer, err := c.Run(t.Context(), a, r, func(guide.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	return answer, func(name string) string {
		b, err := os.ReadFile(filepath.Join(log, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestOnlyOurToolsAreLeft(t *testing.T) {
	answer, log := run(t, current, question, "COPILOT_ALLOW_ALL=true", "COPILOT_SKILLS_DIRS=/x", "GITHUB_COPILOT_PROMPT_MODE_EXTENSIONS=true",
		"NODE_OPTIONS=--require=/x", "XDG_CONFIG_HOME=/x", "XDG_RUNTIME_DIR=/run/user/1", "GH_TOKEN=mine", "GH_HOST=corp.ghe.com", "NO_PROXY=corp")
	if answer.Usage != (guide.Usage{InputTokens: 220, OutputTokens: 10, Turns: 2}) {
		t.Errorf("usage = %+v", answer.Usage)
	}
	var got struct {
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(log("session.create")), &got); err != nil {
		t.Fatal(err)
	}
	p := got.Params
	for _, off := range []string{"enableConfigDiscovery", "enableFileHooks", "enableHostHooks", "enableSkills", "enableSessionStore", "requestExtensions", "isExperimentalMode", "enableSessionTelemetry"} {
		if p[off] != false {
			t.Errorf("%s = %v", off, p[off])
		}
	}
	if p["skipCustomInstructions"] != true || p["permissionMode"] != "manual" || p["requestPermission"] != true || p["model"] != "gpt-5.4" || p["reasoningEffort"] != nil {
		t.Errorf("session: %v", p)
	}
	if b, _ := json.Marshal([]any{p["availableTools"], p["systemMessage"]}); string(b) != `[["mcp:rabbithole-symbol","mcp:rabbithole-diff"],{"content":"be brief","mode":"replace"}]` {
		t.Errorf("tools and system: %s", b)
	}
	env := "\n" + log("env") + "\n"
	for _, bad := range []string{"COPILOT_ALLOW_ALL", "COPILOT_SKILLS_DIRS", "GITHUB_COPILOT_PROMPT_MODE_EXTENSIONS", "NODE_OPTIONS", "XDG_CONFIG_HOME", "COPILOT_OFFLINE"} {
		if strings.Contains(env, "\n"+bad+"=") {
			t.Errorf("%s reaches the CLI", bad)
		}
	}
	for _, must := range []string{"NO_PROXY=corp,127.0.0.1,localhost", "GH_TOKEN=mine", "GH_HOST=corp.ghe.com", "XDG_RUNTIME_DIR=/run/user/1"} {
		if !strings.Contains(env, "\n"+must+"\n") {
			t.Errorf("missing %s", must)
		}
	}
	if strings.Contains(env+log("args"), "tool-secret") {
		t.Error("the token of our tools is where other programs see it")
	}
	if log("dir") != "0" {
		t.Error("the directory is not empty")
	}
	if !strings.Contains(log("session.permissions.handlePendingPermissionRequest"), `"approve-once"`) {
		t.Error("our tool was not allowed")
	}
}

func TestQuickQuestionsUseLittleEffortWhereThereIsAChoice(t *testing.T) {
	r := question
	r.Quick = true
	if _, log := run(t, current, r); !strings.Contains(log("session.create"), `"reasoningEffort":"low"`) {
		t.Error(log("session.create"))
	}
	r.Model = "plain"
	if _, log := run(t, current, r); strings.Contains(log("session.create"), "reasoningEffort") {
		t.Error("a model without levels of effort gets one")
	}
}

func TestOfTheUserOnlyTheAccountIsShared(t *testing.T) {
	_, log := run(t, current, question)
	if got := log("account"); !strings.Contains(got, "lastLoggedInUser") || !strings.Contains(got, "loggedInUsers") || !strings.Contains(got, "gho_x") || strings.Contains(got, "trusted") || strings.Contains(got, "Plugins") {
		t.Errorf("config.json: %s", got)
	}
}

func TestATokenReplacesTheAccount(t *testing.T) {
	_, log := run(t, guide.Access{Method: MethodToken, Secret: secret}, question, "GH_TOKEN=mine", "GITHUB_TOKEN=mine")
	if strings.Contains(log("env"), "=mine") || log("account") != "" || !strings.Contains(log("args"), "--no-auto-login") {
		t.Error("the account of the user reaches the CLI")
	}
	if strings.Contains(log("args"), secret) {
		t.Error("the token is in the arguments")
	}
	c, _ := stubbed(t, "")
	for _, bad := range []string{"", "github_pat_wrong"} {
		if st := c.Status(t.Context(), guide.Access{Method: MethodToken, Secret: bad}); st.Problem != guide.ProblemSignedOut {
			t.Errorf("token %q: %+v", bad, st)
		}
	}
}

func TestStopsWhenTheModelHasMore(t *testing.T) {
	for _, what := range []string{"company-server", "offers", "late-server", "bash", "view", "something-new", "wants-shell", "other-server", "not-offered", "hook", "subagent"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, log := stubbed(t, what)
			if _, err := c.Run(t.Context(), current, question, func(guide.Event) {}); !errors.Is(err, ErrNotIsolated) {
				t.Errorf("err = %v", err)
			}
			if _, err := os.Stat(filepath.Join(log, "session.send")); slices.Contains([]string{"company-server", "offers"}, what) && err == nil {
				t.Error("the question was sent")
			}
		})
	}
}

func TestRefusesRequests(t *testing.T) {
	c, log := stubbed(t, "asks")
	if _, err := c.Run(t.Context(), current, question, func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(log, "refused")); err != nil || !strings.Contains(string(b), `"id":"q1"`) || !strings.Contains(string(b), `"error"`) {
		t.Errorf("%s, %v", b, err)
	}
}

func TestErrors(t *testing.T) {
	for does, want := range map[string]string{
		"dies": "out of luck", "turned-off": "an organization can turn the CLI off", "no-servers": "a company can forbid MCP servers", "old": "copilot update",
	} {
		c, _ := stubbed(t, does)
		if _, err := c.Run(t.Context(), current, question, func(guide.Event) {}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", does, err)
		}
	}
	c, _ := stubbed(t, "expired")
	if _, err := c.Run(t.Context(), current, question, func(guide.Event) {}); !errors.Is(err, guide.ErrSignedOut) {
		t.Errorf("an old sign-in: %v", err)
	}
	c, _ = stubbed(t, "turned-off")
	if st := c.Status(t.Context(), current); st.Ready() || !strings.Contains(st.Detail, "turn the CLI off") {
		t.Errorf("turned off: %+v", st)
	}
	c = New("/nonexistent/copilot")
	if _, err := c.Run(t.Context(), current, question, func(guide.Event) {}); !errors.Is(err, guide.ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	if st := c.Status(t.Context(), current); st.Problem != guide.ProblemNotInstalled {
		t.Errorf("not installed: %+v", st)
	}
}

func TestModels(t *testing.T) {
	c, _ := stubbed(t, "")
	models, err := c.Models(t.Context(), current)
	if err != nil || len(models) != 3 || models[0] != (guide.Model{ID: "gpt-5.4", Name: "GPT-5.4", Context: 400000, Subscription: true}) || models[1].Name != "plain" {
		t.Errorf("%+v, %v", models, err)
	}
}

func TestLogin(t *testing.T) {
	c, _ := stubbed(t, string(guidetest.SignedOut))
	if _, err := c.Login(t.Context(), current, guide.LoginIO{}); err == nil || !strings.Contains(err.Error(), "copilot login") {
		t.Errorf("signed out: %v", err)
	}
	c, _ = stubbed(t, "")
	typed := ""
	lio := guide.LoginIO{ReadSecret: func(string) (string, error) { return typed, nil }}
	token := guide.Access{Method: MethodToken}
	if _, err := c.Login(t.Context(), token, lio); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("no token: %v", err)
	}
	for _, typed = range []string{"ghp_classic", "github_pat_wrong"} {
		if _, err := c.Login(t.Context(), token, lio); err == nil || strings.Contains(err.Error(), typed) {
			t.Errorf("%s: %v", typed, err)
		}
	}
	typed = " " + secret + "\n"
	if got, err := c.Login(t.Context(), token, lio); got != secret || err != nil {
		t.Errorf("%q, %v", got, err)
	}
}
