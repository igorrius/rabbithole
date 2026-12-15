package copilot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

const tokenEnv = "COPILOT_SDK_AUTH_TOKEN" //nolint:gosec // the name of a variable

var (
	// tokens are the variables with a sign-in of the user, for MethodCurrent.
	tokens = []string{"COPILOT_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"}
	// hosts say which GitHub the account is at.
	hosts = []string{"COPILOT_GH_HOST", "GH_HOST"}
)

// box is a place for one run of the CLI: an empty home with nothing but the
// account, and an empty directory to work in.
type box struct {
	tmp, dir string
	env      []string
}

func (c *Copilot) newBox(a guide.Access) (*box, error) {
	tmp, err := os.MkdirTemp("", "rabbithole-copilot-")
	if err != nil {
		return nil, err
	}
	b := &box{tmp: tmp, dir: filepath.Join(tmp, "empty")}
	if err := b.fill(c, a); err != nil {
		b.remove()
		return nil, err
	}
	return b, nil
}

func (b *box) remove() { os.RemoveAll(b.tmp) }

func (b *box) fill(c *Copilot, a guide.Access) error {
	home, own, cache := filepath.Join(b.tmp, "home"), filepath.Join(b.tmp, "copilot"), filepath.Join(b.tmp, "cache")
	for _, d := range []string{b.dir, home, own, cache} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
	}
	before := map[string]string{}
	for _, v := range c.environ() {
		name, value, _ := strings.Cut(v, "=")
		before[name] = value
	}
	set := map[string]string{
		"HOME": home, "USERPROFILE": home, "COPILOT_HOME": own, "COPILOT_CACHE_HOME": cache, "COPILOT_AUTO_UPDATE": "false",
		"NO_PROXY": cli.NoProxy(before["NO_PROXY"]), "no_proxy": cli.NoProxy(before["no_proxy"]),
	}
	if c.model != nil {
		set["COPILOT_OFFLINE"] = "true" // the model is here, and nobody else has to know
		set["COPILOT_PROVIDER_BASE_URL"], _ = c.model["baseUrl"].(string)
		set["COPILOT_MODEL"] = "probe" // only to start: the session names its own
	}
	if a.Method == MethodToken {
		set[tokenEnv] = a.Secret
	} else {
		if err := shareAccount(userHome(before), own); err != nil {
			return fmt.Errorf("share the sign-in of Copilot: %w", err)
		}
		if dir := ghConfig(before); dir != "" {
			set["GH_CONFIG_DIR"] = dir // the CLI may use the sign-in of gh
		}
	}
	for name, value := range before {
		if _, ours := set[name]; !ours && !foreign(name, a.Method) {
			b.env = append(b.env, name+"="+value)
		}
	}
	for name, value := range set {
		b.env = append(b.env, name+"="+value)
	}
	return nil
}

// foreign reports whether a variable must not reach the CLI: it could bring
// another account, tools or settings of somebody else.
func foreign(name, method string) bool {
	switch {
	case slices.Contains(hosts, name):
		return false
	case slices.Contains(tokens, name):
		return method == MethodToken
	case name == "NODE_OPTIONS":
		return true
	case strings.HasPrefix(name, "XDG_"):
		return strings.HasSuffix(name, "_HOME") // the others lead to the keyring
	}
	return slices.ContainsFunc([]string{"COPILOT_", "GITHUB_COPILOT_", "GH_", "OTEL_"}, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

func home(env map[string]string) string {
	if h := env["HOME"]; h != "" {
		return h
	}
	return env["USERPROFILE"]
}

// userHome is where the CLI keeps the account of the user.
func userHome(env map[string]string) string {
	if h := env["COPILOT_HOME"]; h != "" {
		return h
	}
	return filepath.Join(home(env), ".copilot")
}

// ghConfig is where gh keeps its sign-in; empty: it has none, or finds it by itself.
func ghConfig(env map[string]string) string {
	dir := env["GH_CONFIG_DIR"]
	if dir == "" && env["XDG_CONFIG_HOME"] != "" {
		dir = filepath.Join(env["XDG_CONFIG_HOME"], "gh")
	}
	if dir == "" {
		dir = filepath.Join(home(env), ".config", "gh")
	}
	if _, err := os.Stat(dir); err != nil {
		return ""
	}
	return dir
}

// account are the settings about who is signed in. All others stay behind:
// trusted folders, plugins and whatever a later version adds.
var account = []string{"loggedInUsers", "lastLoggedInUser", "authTokens"}

// shareAccount copies who is signed in. The token itself is in the keyring of the
// system, or in the same file if there is none.
func shareAccount(from, to string) error {
	b, err := os.ReadFile(filepath.Join(from, "config.json"))
	if os.IsNotExist(err) {
		return nil // signed out, or signed in by a variable or by gh
	}
	if err != nil {
		return err
	}
	var lines []string
	for line := range strings.Lines(string(b)) {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") { // the CLI writes comments
			lines = append(lines, line)
		}
	}
	all, kept := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(strings.Join(lines, "")), &all); err != nil {
		return fmt.Errorf("read config.json: %w", err)
	}
	for name, value := range all {
		if slices.Contains(account, name) {
			kept[name] = value
		}
	}
	b, err = json.Marshal(kept)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(to, "config.json"), b, 0o600)
}

func (b *box) command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = b.dir, b.env
	cmd.WaitDelay = time.Second // a child of the CLI may keep the pipes open
	cli.KillGroup(cmd)
	return cmd
}
