//go:build unix

package claude

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/igorrius/rabbithole/internal/guide"
)

var token = "sk-ant-oat01-" + strings.Repeat("Ab3_-", 19)

func TestFindToken(t *testing.T) {
	const width = 130
	for name, tt := range map[string]struct{ out, want string }{
		"plain":       {"Your token:\n\n" + token + "\n\nStore this token securely.\n", token},
		"colours":     {"\x1b[2K\x1b[1G\x1b[33m" + token + "\x1b[39m\r\n\x1b[?25h", token},
		"in a box":    {"│ " + token + strings.Repeat(" ", 18) + "│\r\n", token},
		"word after":  {token + "\r\nDone\r\n", token},
		"drawn twice": {token + "\x1b[1A\x1b[2K" + token + "\n", token},
		// Anything that may be cut off is left to the user to paste.
		"wrapped":             {strings.Repeat(" ", 30) + token[:100] + "\r\n" + token[100:] + "\r\n", ""},
		"continued elsewhere": {token[:78] + "\x1b[2;1H" + token[78:], ""},
		"too short":           {"sk-ant-oat01-abc\n", ""},
		"none":                {"Login failed\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := findToken([]byte(tt.out), width); got != tt.want {
				t.Errorf("got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// fake writes a claude executable with the given shell body.
func fake(t *testing.T, body string) *Claude {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return New(bin)
}

const signedIn = `case "$1 $2" in
"--version ") echo "2.1.0 (Claude Code)";;
"auth status") echo '{"loggedIn": true, "authMethod": "claude.ai", "email": "me@example.com"}';;
esac`

func TestStatus(t *testing.T) {
	missing := New(filepath.Join(t.TempDir(), "nope"))
	if s := missing.Status(t.Context(), guide.Access{}); s.Problem != guide.ProblemNotInstalled || s.Ready() {
		t.Errorf("missing: %+v", s)
	}
	s := fake(t, signedIn).Status(t.Context(), guide.Access{Method: MethodCurrent})
	if !s.Ready() || s.Version != "2.1.0" || strings.Contains(s.Detail, "example.com") {
		t.Errorf("signed in: %+v", s)
	}
	out := fake(t, strings.Replace(signedIn, "true", "false", 1)+"\n[ \"$1\" = auth ] && exit 1 || exit 0")
	if s := out.Status(t.Context(), guide.Access{Method: MethodCurrent}); s.Problem != guide.ProblemSignedOut || s.Fix != "claude auth login" {
		t.Errorf("signed out: %+v", s)
	}
	if s := fake(t, signedIn).Status(t.Context(), guide.Access{Method: MethodToken}); s.Problem != guide.ProblemSignedOut || s.Fix != "rabbithole init --provider claude" {
		t.Errorf("token method without a token: %+v", s)
	}
	if s := fake(t, "echo '2.1.0'; [ \"$1\" = auth ] && echo garbage").Status(t.Context(), guide.Access{Method: MethodCurrent}); s.Problem != guide.ProblemUnknown {
		t.Errorf("garbage: %+v", s)
	}
}

func TestStatusDoesNotHang(t *testing.T) {
	c := fake(t, "sleep 30")
	c.timeout = 200 * time.Millisecond
	start := time.Now()
	if s := c.Status(t.Context(), guide.Access{Method: MethodCurrent}); s.Ready() {
		t.Errorf("%+v", s)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}

// The chosen token must win over keys in the environment, and the command must
// not run in the reviewed repository, where settings could be planted.
func TestCommandEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "other")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "other")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "older")
	log := filepath.Join(t.TempDir(), "log")
	c := fake(t, `echo "[$ANTHROPIC_API_KEY][$ANTHROPIC_AUTH_TOKEN][$CLAUDE_CODE_OAUTH_TOKEN] $(pwd) $(ls -A | wc -l)" >> `+log+"\n"+signedIn)
	if s := c.Status(t.Context(), guide.Access{Method: MethodToken, Secret: token}); !s.Ready() {
		t.Fatalf("%+v", s)
	}
	b, _ := os.ReadFile(log)
	wd, _ := os.Getwd()
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(line, "[][]["+token+"]") || strings.Contains(line, wd) || !strings.HasSuffix(strings.TrimSpace(line), " 0") {
			t.Errorf("environment: %s", line)
		}
	}
}

// login runs Login with a terminal and types what the fake asks for.
func login(t *testing.T, ctx context.Context, c *Claude, paste func() (string, error)) (string, string, error) {
	t.Helper()
	user, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pseudo-terminals here: ", err)
	}
	defer func() { _ = user.Close(); _ = tty.Close() }()
	if _, err := user.Write([]byte("typed\r")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	secret, err := c.Login(ctx, guide.Access{Method: MethodToken}, guide.LoginIO{In: tty, Out: &out, ReadSecret: func(string) (string, error) { return paste() }})
	return secret, out.String(), err
}

func noPaste() (string, error) { return "", errors.New("must not ask") }

func TestLoginReadsToken(t *testing.T) {
	c := fake(t, `[ "$1" = setup-token ] || exit 3
[ -t 0 ] && [ -t 1 ] || { echo "not a terminal"; exit 4; }
read answer; echo "got $answer"; echo "`+token+`"`)
	secret, out, err := login(t, t.Context(), c, noPaste)
	if err != nil || secret != token || !strings.Contains(out, "got typed") {
		t.Errorf("secret found: %v, err %v, output %q", secret == token, err, out)
	}
}

func TestLoginFallsBackToPaste(t *testing.T) {
	c := fake(t, `echo "Done, see your clipboard"`)
	secret, _, err := login(t, t.Context(), c, func() (string, error) { return " " + token + "\n", nil })
	if err != nil || secret != token {
		t.Errorf("secret found: %v, %v", secret == token, err)
	}
	if _, _, err := login(t, t.Context(), c, func() (string, error) { return "what?", nil }); err == nil || strings.Contains(err.Error(), "what?") {
		t.Errorf("err = %v", err)
	}
	if _, _, err := login(t, t.Context(), c, func() (string, error) { return "", nil }); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("empty input: %v", err)
	}
}

// A browser started by the CLI may keep its terminal open.
func TestLoginDoesNotWaitForLeftoverChildren(t *testing.T) {
	c := fake(t, "sleep 20 &\necho '"+token+"'")
	start := time.Now()
	secret, _, err := login(t, t.Context(), c, noPaste)
	if err != nil || secret != token {
		t.Errorf("secret found: %v, %v", secret == token, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestCtrlCInsideLoginCancels(t *testing.T) {
	user, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pseudo-terminals here: ", err)
	}
	defer func() { _ = user.Close(); _ = tty.Close() }()
	// The terminal passes Ctrl+C on as a key only after Login has set it up.
	time.AfterFunc(400*time.Millisecond, func() { _, _ = user.Write([]byte{3}) })
	c := fake(t, "trap 'exit 0' INT\nsleep 2 & wait")
	_, err = c.Login(t.Context(), guide.Access{Method: MethodToken}, guide.LoginIO{In: tty, Out: &bytes.Buffer{}, ReadSecret: func(string) (string, error) { return noPaste() }})
	if !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("err = %v", err)
	}
}

func TestLoginFailures(t *testing.T) {
	if _, _, err := login(t, t.Context(), fake(t, "exit 1"), noPaste); err == nil {
		t.Error("a failed setup-token was accepted")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, _, err := login(t, ctx, fake(t, "sleep 30"), noPaste); err == nil {
		t.Error("a cancelled login was accepted")
	}
}

func TestLoginWithCurrentAccount(t *testing.T) {
	if s, err := fake(t, signedIn).Login(t.Context(), guide.Access{Method: MethodCurrent}, guide.LoginIO{}); s != "" || err != nil {
		t.Errorf("%q, %v", s, err)
	}
	c := fake(t, strings.Replace(signedIn, "true", "false", 1))
	if _, err := c.Login(t.Context(), guide.Access{Method: MethodCurrent}, guide.LoginIO{}); err == nil || !strings.Contains(err.Error(), "claude auth login") {
		t.Errorf("err = %v", err)
	}
	if _, err := c.Login(t.Context(), guide.Access{Method: "magic"}, guide.LoginIO{}); err == nil {
		t.Error("unknown method accepted")
	}
}

func TestSubscriptionIsToldOnlyWhenItIsKnown(t *testing.T) {
	for method, want := range map[string]bool{MethodToken: true, MethodCurrent: false} {
		models, err := New("").Models(t.Context(), guide.Access{Method: method})
		if err != nil || models[0].Subscription != want {
			t.Errorf("%s: %+v, %v", method, models, err)
		}
	}
}
