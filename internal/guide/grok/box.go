package grok

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

const (
	serverName = "rabbithole"
	toolPrefix = serverName + "__"
)

// off are the switches of everything that brings tools, instructions or
// commands from elsewhere, or sends more than the question.
var off = []string{
	"GROK_CLAUDE_MCPS_ENABLED", "GROK_CLAUDE_HOOKS_ENABLED", "GROK_CLAUDE_SKILLS_ENABLED", "GROK_CLAUDE_RULES_ENABLED", "GROK_CLAUDE_AGENTS_ENABLED", "GROK_CLAUDE_SESSIONS_ENABLED",
	"GROK_CURSOR_MCPS_ENABLED", "GROK_CURSOR_HOOKS_ENABLED", "GROK_CURSOR_SKILLS_ENABLED", "GROK_CURSOR_RULES_ENABLED", "GROK_CURSOR_AGENTS_ENABLED", "GROK_CURSOR_SESSIONS_ENABLED",
	"GROK_CODEX_MCPS_ENABLED", "GROK_CODEX_HOOKS_ENABLED", "GROK_CODEX_SKILLS_ENABLED", "GROK_CODEX_RULES_ENABLED", "GROK_CODEX_AGENTS_ENABLED", "GROK_CODEX_SESSIONS_ENABLED",
	// Servers connected to the account, not to this computer: an empty home does not help against them.
	"GROK_MANAGED_MCPS_ENABLED", "GROK_MANAGED_MCP_GATEWAY_TOOLS_ENABLED",
	"GROK_MEMORY", "GROK_SUBAGENTS", "GROK_WORKFLOWS", "GROK_WEB_FETCH", "GROK_WRITE_FILE", "GROK_LSP_TOOLS",
	"GROK_TELEMETRY_ENABLED", "GROK_TELEMETRY_TRACE_UPLOAD", "GROK_TELEMETRY_MIXPANEL_ENABLED", "GROK_FEEDBACK_ENABLED", "GROK_EXTERNAL_OTEL",
	"GROK_PROMPT_SUGGESTIONS", "GROK_TURN_SUMMARY", // questions nobody asked
}

// kept are the variables of the CLI that reach it. Others could give it an
// agent, a sandbox or settings of somebody else.
var kept = map[string]bool{
	"GROK_EXTRA_CA_BUNDLE": true, "GROK_OIDC_ISSUER": true, "GROK_OIDC_CLIENT_ID": true,
	"XAI_API_KEY": true, "GROK_CODE_XAI_API_KEY": true, "GROK_DEPLOYMENT_KEY": true, // MethodKey drops these
}

// box is a place for one run of the CLI: an empty home with only our settings,
// and an empty directory to work in. Of the user it has nothing but the sign-in.
type box struct {
	tmp, dir string
	env      []string
}

func (g *Grok) newBox(a guide.Access, tools *guide.ToolServer) (*box, error) {
	tmp, err := os.MkdirTemp("", "rabbithole-grok-")
	if err != nil {
		return nil, err
	}
	b := &box{tmp: tmp, dir: filepath.Join(tmp, "empty")}
	if err := b.fill(g, a, tools); err != nil {
		b.remove()
		return nil, err
	}
	return b, nil
}

func (b *box) remove() { os.RemoveAll(b.tmp) }

func (b *box) fill(g *Grok, a guide.Access, tools *guide.ToolServer) error {
	home, grokHome := filepath.Join(b.tmp, "home"), filepath.Join(b.tmp, "grok")
	for _, d := range []string{b.dir, home, grokHome} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(grokHome, "config.toml"), []byte(settings(tools)+g.config), 0o600); err != nil {
		return err
	}

	before := map[string]string{}
	for _, v := range g.environ() {
		name, value, _ := strings.Cut(v, "=")
		before[name] = value
	}
	set := map[string]string{
		"HOME": home, "USERPROFILE": home, "GROK_HOME": grokHome, "GROK_AUTH_PATH": authFile(before), "GROK_DISABLE_AUTOUPDATER": "1",
		"NO_PROXY": cli.NoProxy(before["NO_PROXY"]), "no_proxy": cli.NoProxy(before["no_proxy"]),
	}
	for _, name := range off {
		set[name] = "0"
	}
	if a.Method == MethodKey {
		set["GROK_AUTH_PATH"] = filepath.Join(grokHome, "auth.json") // a saved sign-in would win over the key
		set["XAI_API_KEY"] = a.Secret
	}
	for name, value := range before {
		if _, ours := set[name]; ours || foreign(name, a.Method) {
			continue
		}
		b.env = append(b.env, name+"="+value)
	}
	for name, value := range set {
		b.env = append(b.env, name+"="+value)
	}
	return nil
}

// foreign reports whether a variable must not reach the CLI.
func foreign(name, method string) bool {
	if kept[name] {
		return method == MethodKey && strings.HasSuffix(name, "_KEY")
	}
	for _, prefix := range []string{"GROK_", "XAI_", "OTEL_", "RUST_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (b *box) command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = b.dir, b.env
	cmd.WaitDelay = time.Second // a child of the CLI may keep the pipes open
	cli.KillGroup(cmd)
	return cmd
}

// settings is the config.toml of a run.
func settings(tools *guide.ToolServer) string {
	s := "[cli]\nauto_update = false\n"
	if tools != nil {
		s += fmt.Sprintf("\n[mcp_servers.%s]\nurl = %s\n\n[mcp_servers.%[1]s.headers]\nAuthorization = %[3]s\n", serverName, quote(tools.URL), quote("Bearer "+tools.Token))
	}
	return s
}

// quote writes a string for TOML: its basic strings know all escapes of JSON.
func quote(s string) string {
	b, _ := json.Marshal(s) // cannot fail for a string
	return string(b)
}
