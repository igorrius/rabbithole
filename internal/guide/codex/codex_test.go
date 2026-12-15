//go:build unix

package codex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const secret = "sk-very-secret"

var question = guide.Request{
	System: "be brief", Prompt: "what is m.Add?", Model: "gpt-5.9",
	Tools: &guide.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-secret", Names: []string{"symbol", "diff"}},
}

func TestProvider(t *testing.T) {
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		c, _ := stubbed(t, string(s))
		return guidetest.Subject{Provider: c, Access: guide.Access{Method: MethodSignedIn, Secret: secret}}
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
	answer, log := run(t, guide.Access{Method: MethodSignedIn}, question, "CODEX_API_KEY=other", "OPENAI_BASE_URL=http://elsewhere", "NO_PROXY=corp")
	if answer.Usage != (guide.Usage{InputTokens: 220, OutputTokens: 10, Turns: 2}) {
		t.Errorf("usage = %+v", answer.Usage)
	}
	conf := log("config.toml")
	for _, must := range []string{
		"shell_tool = false\n", "hooks = false\n", "apps = false\n", "plugins = false\n", "[agents]\nenabled = false\n", "view_image = false\n",
		"approval_policy = \"never\"\n", "sandbox_mode = \"read-only\"\n", "web_search = \"disabled\"\n", "project_doc_max_bytes = 0\n",
		"enabled_tools = [\"symbol\",\"diff\"]\n", "url = \"http://127.0.0.1:1/mcp\"\n",
	} {
		if !strings.Contains(conf, must) {
			t.Errorf("missing %q in\n%s", must, conf)
		}
	}
	if strings.Contains(conf, "tool-secret") {
		t.Error("the token is in the settings")
	}
	for _, request := range []string{"thread-start", "turn-start"} {
		var got struct {
			Params struct {
				Environments *[]any `json:"environments"`
				Base         string `json:"baseInstructions"`
				Model        string `json:"model"`
				Effort       string `json:"effort"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(log(request)), &got); err != nil {
			t.Fatal(err)
		}
		// Without this key the CLI gives the model this computer.
		if got.Params.Environments == nil || len(*got.Params.Environments) != 0 {
			t.Errorf("%s: %s", request, log(request))
		}
		if request == "thread-start" && (got.Params.Base != "be brief" || got.Params.Model != "gpt-5.9") || got.Params.Effort != "" {
			t.Errorf("%s: %+v", request, got.Params)
		}
	}
	env := "\n" + log("env") + "\n"
	for _, bad := range []string{"CODEX_API_KEY", "OPENAI_BASE_URL"} {
		if strings.Contains(env, "\n"+bad+"=") {
			t.Errorf("%s reaches the CLI", bad)
		}
	}
	if !strings.Contains(env, "\nNO_PROXY=corp,127.0.0.1,localhost\n") || !strings.Contains(env, "\n"+tokenEnv+"=tool-secret\n") {
		t.Error("the CLI cannot reach our tools")
	}
	if log("dir") != "0" {
		t.Error("the directory is not empty")
	}
}

func TestQuickQuestionsUseLittleEffort(t *testing.T) {
	r := question
	r.Quick = true
	if _, log := run(t, guide.Access{Method: MethodSignedIn}, r); !strings.Contains(log("turn-start"), `"effort":"low"`) {
		t.Error(log("turn-start"))
	}
}

// A copy of the sign-in would sign the user out as soon as the CLI renews it.
func TestTheSignInIsSharedNotCopied(t *testing.T) {
	c, _ := stubbed(t, "")
	b, err := c.newBox(guide.Access{Method: MethodSignedIn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, v := range c.environ() {
		k, v, _ := strings.Cut(v, "=")
		env[k] = v
	}
	for _, name := range []string{"auth.json", "auth.lock"} {
		if to, err := os.Readlink(filepath.Join(b.tmp, "codex", name)); err != nil || to != filepath.Join(env["HOME"], ".codex", name) {
			t.Errorf("%s: %q, %v", name, to, err)
		}
	}
	b.remove()
	if _, err := os.Stat(filepath.Join(env["HOME"], ".codex", "auth.json")); err != nil {
		t.Errorf("the sign-in of the user is gone: %v", err)
	}
}

func TestAKeyReplacesTheAccount(t *testing.T) {
	_, log := run(t, guide.Access{Method: MethodKey, Secret: secret}, question)
	if got := log("auth"); !strings.Contains(got, secret) || !strings.Contains(got, "apikey") || strings.Contains(got, "tokens") {
		t.Errorf("auth.json: %s", got)
	}
	if strings.Contains(log("env"), secret) {
		t.Error("the key is in the environment")
	}
	c, _ := stubbed(t, "")
	if st := c.Status(t.Context(), guide.Access{Method: MethodKey}); st.Problem != guide.ProblemSignedOut {
		t.Errorf("without a key: %+v", st)
	}
}

func TestStopsWhenTheModelHasMore(t *testing.T) {
	for _, what := range []string{"company-server", "company-hook", "late-server", "commandExecution", "fileChange", "webSearch", "collabAgentToolCall", "imageView", "something-new", "other-server", "hook"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, log := stubbed(t, what)
			if _, err := c.Run(t.Context(), guide.Access{Method: MethodSignedIn}, question, func(guide.Event) {}); !errors.Is(err, ErrNotIsolated) {
				t.Errorf("err = %v", err)
			}
			if _, err := os.Stat(filepath.Join(log, "turn-start")); strings.HasPrefix(what, "company-") && err == nil {
				t.Error("the question was sent")
			}
		})
	}
}

func TestRefusesRequests(t *testing.T) {
	c, log := stubbed(t, "asks")
	if _, err := c.Run(t.Context(), guide.Access{Method: MethodSignedIn}, question, func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(log, "refused")); err != nil || !strings.Contains(string(b), `"id":"q1"`) || !strings.Contains(string(b), `"error"`) {
		t.Errorf("%s, %v", b, err)
	}
}

func TestErrors(t *testing.T) {
	c, _ := stubbed(t, "expired")
	if _, err := c.Run(t.Context(), guide.Access{Method: MethodSignedIn}, question, func(guide.Event) {}); !errors.Is(err, guide.ErrSignedOut) {
		t.Errorf("an old sign-in: %v", err)
	}
	if err := explain(turnError{Message: `{"detail":"The 'x' model is not supported when using Codex with a ChatGPT account."}`, Info: []byte(`"badRequest"`)}); !errors.Is(err, guide.ErrUnknownModel) {
		t.Errorf("a model that is not in the subscription: %v", err)
	}
	c, _ = stubbed(t, "dies")
	if _, err := c.Run(t.Context(), guide.Access{Method: MethodSignedIn}, question, func(guide.Event) {}); err == nil || !strings.Contains(err.Error(), "out of luck") {
		t.Errorf("a crash: %v", err)
	}
	c = New("/nonexistent/codex")
	if _, err := c.Run(t.Context(), guide.Access{Method: MethodSignedIn}, question, func(guide.Event) {}); !errors.Is(err, guide.ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	if st := c.Status(t.Context(), guide.Access{Method: MethodSignedIn}); st.Problem != guide.ProblemNotInstalled {
		t.Errorf("not installed: %+v", st)
	}
}

func TestModels(t *testing.T) {
	c, _ := stubbed(t, "")
	models, err := c.Models(t.Context(), guide.Access{Method: MethodSignedIn})
	if err != nil || len(models) != 2 || models[0] != (guide.Model{ID: "gpt-5.9", Name: "GPT-5.9", Subscription: true}) || models[1].Name != "gpt-5.9-mini" {
		t.Errorf("%+v, %v", models, err)
	}
	if models, _ := c.Models(t.Context(), guide.Access{Method: MethodKey, Secret: secret}); len(models) == 0 || models[0].Subscription {
		t.Errorf("with a key: %+v", models)
	}
}

func TestLogin(t *testing.T) {
	c, _ := stubbed(t, string(guidetest.SignedOut))
	if _, err := c.Login(t.Context(), guide.Access{Method: MethodSignedIn}, guide.LoginIO{}); err == nil || !strings.Contains(err.Error(), "codex login") {
		t.Errorf("signed out: %v", err)
	}
	typed := ""
	lio := guide.LoginIO{ReadSecret: func(string) (string, error) { return typed, nil }}
	if _, err := c.Login(t.Context(), guide.Access{Method: MethodKey}, lio); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("no key: %v", err)
	}
	typed = " " + secret + "\n"
	if got, err := c.Login(t.Context(), guide.Access{Method: MethodKey}, lio); got != secret || err != nil {
		t.Errorf("%q, %v", got, err)
	}
}
