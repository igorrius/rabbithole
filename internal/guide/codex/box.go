package codex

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
	tokenEnv   = "RABBITHOLE_MCP_TOKEN" //nolint:gosec // the name of a variable
)

// off are the features that bring tools, commands or instructions from
// elsewhere, or send more than the question. A later version may not know one;
// then it only warns.
var off = []string{
	"shell_tool", "unified_exec", "shell_snapshot", "view_image", "sleep_tool", "image_generation",
	"hooks", "plugins", "remote_plugin", "apps", "tool_suggest", "skill_mcp_dependency_install", "workspace_dependencies",
	"multi_agent", "multi_agent_v2", "goals", "memories", "standalone_web_search",
	"browser_use", "browser_use_external", "in_app_browser", "computer_use",
}

// kept are the variables of the CLI that reach it. Others could give it an
// account, a server or settings of somebody else.
var kept = map[string]bool{"CODEX_CA_CERTIFICATE": true}

// box is a place for one run of the CLI: an empty home with only our settings,
// and an empty directory to work in. Of the user it has nothing but the sign-in.
type box struct {
	tmp, dir string
	env      []string
}

func (c *Codex) newBox(a guide.Access, tools *guide.ToolServer) (*box, error) {
	tmp, err := os.MkdirTemp("", "rabbithole-codex-")
	if err != nil {
		return nil, err
	}
	b := &box{tmp: tmp, dir: filepath.Join(tmp, "empty")}
	if err := b.fill(c, a, tools); err != nil {
		b.remove()
		return nil, err
	}
	return b, nil
}

// remove deletes the box. The links to the sign-in go, not what they point to.
func (b *box) remove() { os.RemoveAll(b.tmp) }

func (b *box) fill(c *Codex, a guide.Access, tools *guide.ToolServer) error {
	home, codexHome := filepath.Join(b.tmp, "home"), filepath.Join(b.tmp, "codex")
	for _, d := range []string{b.dir, home, codexHome} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(c.config+settings(tools)), 0o600); err != nil {
		return err
	}
	before := map[string]string{}
	for _, v := range c.environ() {
		name, value, _ := strings.Cut(v, "=")
		before[name] = value
	}
	if err := signIn(codexHome, userHome(before), a); err != nil {
		return err
	}
	set := map[string]string{
		"HOME": home, "USERPROFILE": home, "CODEX_HOME": codexHome,
		"NO_PROXY": cli.NoProxy(before["NO_PROXY"]), "no_proxy": cli.NoProxy(before["no_proxy"]),
	}
	if tools != nil {
		set[tokenEnv] = tools.Token
	}
	for name, value := range before {
		if _, ours := set[name]; !ours && !foreign(name) {
			b.env = append(b.env, name+"="+value)
		}
	}
	for name, value := range set {
		b.env = append(b.env, name+"="+value)
	}
	return nil
}

// signIn gives the CLI a key, or the sign-in of the user. The latter is a link,
// not a copy: the CLI replaces the tokens when they get old, and each works only
// once, so a copy would sign the user out. It follows links when it writes. The
// lock is shared for the same reason.
func signIn(codexHome, userHome string, a guide.Access) error {
	if a.Method == MethodKey {
		b, err := json.Marshal(map[string]string{"auth_mode": "apikey", "OPENAI_API_KEY": a.Secret})
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(codexHome, "auth.json"), b, 0o600)
	}
	if _, err := os.Stat(filepath.Join(userHome, "auth.json")); err != nil {
		return nil // signed out, as far as we can see
	}
	for _, name := range []string{"auth.json", "auth.lock"} {
		if err := os.Symlink(filepath.Join(userHome, name), filepath.Join(codexHome, name)); err != nil {
			return fmt.Errorf("share the sign-in of Codex: %w", err)
		}
	}
	return nil
}

// userHome is where the CLI keeps the sign-in of the user.
func userHome(env map[string]string) string {
	if h := env["CODEX_HOME"]; h != "" {
		return h
	}
	user := env["HOME"]
	if user == "" {
		user = env["USERPROFILE"]
	}
	return filepath.Join(user, ".codex")
}

// foreign reports whether a variable must not reach the CLI.
func foreign(name string) bool {
	if kept[name] {
		return false
	}
	for _, prefix := range []string{"CODEX_", "OPENAI_", "OTEL_", "RUST_"} {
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

// settings is the config.toml of a run. Several of them alone would be enough to
// keep the model away from files and the terminal; a later version may change one.
func settings(tools *guide.ToolServer) string {
	var s strings.Builder
	s.WriteString(`approval_policy = "never"
sandbox_mode = "read-only"
web_search = "disabled"
project_doc_max_bytes = 0
project_root_markers = []
cli_auth_credentials_store = "file"
check_for_update_on_startup = false
include_permissions_instructions = false
include_apps_instructions = false
include_collaboration_mode_instructions = false
include_environment_context = false

[history]
persistence = "none"

[analytics]
enabled = false

[feedback]
enabled = false

[otel]
exporter = "none"
trace_exporter = "none"
metrics_exporter = "none"

[agents]
enabled = false

[orchestrator.mcp]
enabled = false

[cloud.skills]
enabled = false

[skills.bundled]
enabled = false

[tools.update_plan]
enabled = false

[tools.experimental_request_user_input]
enabled = false

[features]
`)
	for _, f := range off {
		fmt.Fprintf(&s, "%s = false\n", f)
	}
	if tools != nil {
		names, _ := json.Marshal(tools.Names) // cannot fail for strings
		fmt.Fprintf(&s, "\n[mcp_servers.%s]\nurl = %s\nbearer_token_env_var = %q\nenabled_tools = %s\ndefault_tools_approval_mode = \"approve\"\nrequired = true\n",
			serverName, quote(tools.URL), tokenEnv, names)
	}
	return s.String()
}

// quote writes a string for TOML: its basic strings know all escapes of JSON.
func quote(s string) string {
	b, _ := json.Marshal(s) // cannot fail for a string
	return string(b)
}
