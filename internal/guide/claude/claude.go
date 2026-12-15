// Package claude gives access to Claude through the Claude Code CLI.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

// Ways to sign in.
const (
	MethodToken   = "token"
	MethodCurrent = "current"
)

const (
	program = "Claude Code"
	getIt   = "Get Claude Code from https://code.claude.com"
)

// Claude implements guide.Provider.
type Claude struct {
	binary  string
	timeout time.Duration // for status commands
	workDir string        // only for tests
}

var (
	_ guide.Provider = (*Claude)(nil)
	_ guide.Proven   = (*Claude)(nil)
)

// New returns the provider; an empty binary means claude from PATH.
func New(binary string) *Claude {
	if binary == "" {
		binary = "claude"
	}
	return &Claude{binary: binary, timeout: 10 * time.Second}
}

// Proven implements guide.Proven.
func (*Claude) Proven() {}

func (*Claude) ID() string   { return "claude" }
func (*Claude) Name() string { return "Claude" }

// Models are aliases of the CLI, so they always mean the latest version.
func (*Claude) Models(_ context.Context, a guide.Access) ([]guide.Model, error) {
	models := []guide.Model{{ID: "opus", Name: "Opus"}, {ID: "sonnet", Name: "Sonnet"}, {ID: "haiku", Name: "Haiku"}}
	for i := range models {
		models[i].Subscription = a.Method == MethodToken // the current account may as well pay by use
	}
	return models, nil
}

// URLExample is empty: the CLI knows where to go.
func (*Claude) URLExample() string { return "" }

func (*Claude) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{
		{ID: MethodToken, Description: "Claude subscription: a separate one-year token, created in the browser", Terminal: true},
		{ID: MethodCurrent, Description: "The account Claude Code is signed in to now"},
	}
}

// Status checks the CLI and the sign-in, without spending anything on the model.
func (c *Claude) Status(ctx context.Context, a guide.Access) guide.Status {
	out, err := c.run(ctx, a, "--version")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return guide.Status{Program: program, Problem: guide.ProblemNotInstalled, Detail: "Claude Code is not installed. " + getIt, Fix: "rabbithole init --provider claude"}
		}
		return guide.Status{Program: program, Problem: guide.ProblemUnknown, Detail: fmt.Sprintf("claude --version failed: %v", err)}
	}
	st := guide.Status{Program: program}
	if f := strings.Fields(string(out)); len(f) > 0 {
		st.Version = f[0]
	}
	if a.Method == MethodToken {
		if a.Secret == "" {
			st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "There is no saved token", "rabbithole init --provider claude"
		}
		return st // whether the token still works shows only when it is used
	}
	out, err = c.run(ctx, a, "auth", "status", "--json")
	var auth struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	switch {
	case json.Unmarshal(out, &auth) != nil || auth.LoggedIn == nil:
		st.Problem, st.Detail = guide.ProblemUnknown, "Could not read the sign-in status of Claude Code"
		if err != nil {
			st.Detail += ": " + err.Error()
		}
	case !*auth.LoggedIn:
		st.Problem, st.Detail, st.Fix = guide.ProblemSignedOut, "Claude Code is signed out", "claude auth login"
	}
	return st
}

// run executes a short command of the CLI and returns its standard output.
func (c *Claude) run(ctx context.Context, a guide.Access, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "rabbithole-claude-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cmd := c.command(ctx, a, dir, args...)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	return out, err
}

// command prepares the CLI to run in dir, which must not belong to a repository:
// Claude Code runs hooks and servers it finds in the settings of its directory.
func (c *Claude) command(ctx context.Context, a guide.Access, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second // a child of the CLI may keep the pipes open
	// Our tools are on this computer: a proxy must not see them or their token.
	cmd.Env = append(os.Environ(), "NO_PROXY="+cli.NoProxy(os.Getenv("NO_PROXY")), "no_proxy="+cli.NoProxy(os.Getenv("no_proxy")))
	if a.Method == MethodToken {
		kept := cmd.Env[:0]
		for _, v := range cmd.Env {
			switch name, _, _ := strings.Cut(v, "="); name {
			case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN": // would win over the token
			default:
				kept = append(kept, v)
			}
		}
		cmd.Env = kept
		if a.Secret != "" {
			cmd.Env = append(cmd.Env, "CLAUDE_CODE_OAUTH_TOKEN="+a.Secret)
		}
	}
	return cmd
}

// Login implements guide.Provider.
func (c *Claude) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	switch a.Method {
	case MethodCurrent:
		if st := c.Status(ctx, guide.Access{Method: a.Method}); !st.Ready() {
			if st.Problem == guide.ProblemSignedOut {
				return "", errors.New("Claude Code is signed out; run `claude auth login` first")
			}
			return "", errors.New(st.Detail)
		}
		return "", nil
	case MethodToken:
		return c.setupToken(ctx, lio)
	}
	return "", fmt.Errorf("unknown way to sign in: %q", a.Method)
}

func (c *Claude) setupToken(ctx context.Context, lio guide.LoginIO) (string, error) {
	dir, err := os.MkdirTemp("", "rabbithole-claude-")
	if err != nil {
		return "", fmt.Errorf("sign in: %w", err)
	}
	defer os.RemoveAll(dir)
	run, err := runInTerminal(c.command(ctx, guide.Access{Method: MethodToken}, dir, "setup-token"), lio)
	if ctx.Err() != nil {
		return "", guide.ErrCancelled
	}
	if err != nil {
		if run.interrupted {
			return "", guide.ErrCancelled
		}
		return "", fmt.Errorf("claude setup-token: %w", err)
	}
	if token := findToken(run.out, run.width); token != "" {
		return token, nil
	}
	if run.interrupted {
		return "", guide.ErrCancelled
	}
	token, err := lio.ReadSecret("Paste the token printed above (it stays hidden), or press Enter to cancel: ")
	if err != nil {
		return "", err
	}
	token = strings.TrimSpace(token)
	switch {
	case token == "":
		return "", guide.ErrCancelled
	case !tokenOnly.MatchString(token):
		return "", errors.New("this does not look like a token of claude setup-token (sk-ant-oat…)")
	}
	return token, nil
}
