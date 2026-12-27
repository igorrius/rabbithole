package cargo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func project(t *testing.T) (*Project, []string, string) {
	t.Helper()
	root, registry := t.TempDir(), t.TempDir()
	write(t, root, map[string]string{
		"Cargo.toml": "[workspace]\nmembers = [\"app\", \"store\"]\n[workspace.package]\nedition = \"2024\"\nversion = \"0.3.0\"\n[workspace.dependencies]\nstore = { path = \"store\" }\nweb-kit = { version = \"1\", features = [\"json\"] }\n",
		"Cargo.lock": `version = 4
[[package]]
name = "my-app"
version = "0.3.0"
dependencies = ["store", "web-kit 1.2.0", "gone"]
[[package]]
name = "store"
version = "0.3.0"
dependencies = ["my-app"]
[[package]]
name = "web-kit"
version = "0.9.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
[[package]]
name = "web-kit"
version = "1.2.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = ["fastjson", "slow"]
[[package]]
name = "fastjson"
version = "2.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
[[package]]
name = "slow"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
[[package]]
name = "gone"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
[[package]]
name = "../../escape"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
`,
		"app/Cargo.toml":      "[package]\nname = \"my-app\"\nversion.workspace = true\nedition.workspace = true\n[lib]\nname = \"app\"\n[[bin]]\nname = \"out\"\npath = \"../../outside.rs\"\n[dependencies]\nstore = { workspace = true }\nweb = { package = \"web-kit\", version = \"1\", features = [\"json\"] }\ngone = \"1\"\n\"../../escape\" = \"1\"\n[features]\ndefault = [\"fast\"]\nfast = []\nslow = []\n",
		"app/src/lib.rs":      "",
		"app/src/main.rs":     "",
		"app/src/bin/tool.rs": "",
		"app/tests/it.rs":     "",
		"app/build.rs":        "",
		"store/Cargo.toml":    "[package]\nname = \"store\"\nversion = \"0.3.0\"\n[dev-dependencies]\nmy-app = { path = \"../app\" }\n",
		"store/src/lib.rs":    "",
		"bad/Cargo.toml":      "[package\n",
		"target/x/Cargo.toml": "[package]\nname = \"built\"\n",
		"target/x/src/lib.rs": "",
	})
	write(t, filepath.Join(registry, "index"), map[string]string{
		"web-kit-1.2.0/Cargo.toml":  "[package]\nname = \"web-kit\"\nversion = \"1.2.0\"\nedition = \"2021\"\n[dependencies]\nfastjson = { version = \"2\", optional = true, default-features = false, features = [\"tiny\"] }\nslow = { version = \"1\", optional = true }\n[features]\njson = [\"dep:fastjson\", \"slow?/x\"]\n",
		"web-kit-1.2.0/src/lib.rs":  "",
		"web-kit-0.9.0/Cargo.toml":  "[package]\nname = \"web-kit\"\n",
		"web-kit-0.9.0/src/lib.rs":  "",
		"fastjson-2.0.0/Cargo.toml": "[package]\nname = \"fastjson\"\n[lib]\nproc-macro = true\n[features]\ndefault = [\"std\"]\nstd = []\ntiny = []\n",
		"fastjson-2.0.0/src/lib.rs": "",
		"slow-1.0.0/Cargo.toml":     "[package]\nname = \"slow\"\n",
		"slow-1.0.0/src/lib.rs":     "",
	})
	p, problems, err := Read(root, Places{Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	return p, problems, root
}

func (p *Project) named(root string) *Crate {
	for _, c := range p.Crates {
		if strings.HasSuffix(filepath.ToSlash(c.Root), root) {
			return c
		}
	}
	return nil
}

func (p *Project) links(c *Crate) []string {
	var out []string
	for _, d := range c.Deps {
		out = append(out, d.Name+"="+filepath.Base(filepath.Dir(filepath.Dir(p.Crates[d.Crate].Root))))
	}
	return out
}

func TestRead(t *testing.T) {
	p, problems, root := project(t)
	for file, want := range map[string][]string{
		"app/src/lib.rs":           {"store=store", "web=web-kit-1.2.0"},
		"app/src/main.rs":          {"app=app", "store=store", "web=web-kit-1.2.0"},
		"app/src/bin/tool.rs":      {"app=app", "store=store", "web=web-kit-1.2.0"},
		"app/tests/it.rs":          {"app=app", "store=store", "web=web-kit-1.2.0"},
		"app/build.rs":             nil,
		"store/src/lib.rs":         nil, // the app needs it: no circle
		"web-kit-1.2.0/src/lib.rs": {"fastjson=fastjson-2.0.0"},
	} {
		c := p.named(file)
		if c == nil {
			t.Errorf("%s is missing", file)
			continue
		}
		if got := p.links(c); !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", file, got, want)
		}
		if c.Member != strings.HasPrefix(c.Root, root) {
			t.Errorf("%s: member %v", file, c.Member)
		}
	}
	lib := p.named("app/src/lib.rs")
	if lib.Name != "app" || lib.Edition != "2024" || lib.Env["CARGO_PKG_VERSION"] != "0.3.0" || !slices.Contains(lib.Cfg, `feature="fast"`) || slices.Contains(lib.Cfg, `feature="slow"`) || !slices.Contains(lib.Cfg, "test") {
		t.Errorf("%+v", lib)
	}
	fast := p.named("fastjson-2.0.0/src/lib.rs")
	if !fast.ProcMacro || !slices.Contains(fast.Cfg, `feature="tiny"`) || slices.Contains(fast.Cfg, `feature="std"`) || slices.Contains(fast.Cfg, "test") || fast.Edition != "2015" {
		t.Errorf("%+v", fast)
	}
	for _, not := range []string{"web-kit-0.9.0/src/lib.rs", "target/x/src/lib.rs", "outside.rs"} {
		if p.named(not) != nil {
			t.Errorf("%s is no crate of the project", not)
		}
	}
	text := strings.Join(problems, "\n")
	for _, want := range []string{"bad/Cargo.toml", "gone", "rust-src"} {
		if !strings.Contains(text, want) {
			t.Errorf("nothing said of %s: %s", want, text)
		}
	}
}

func TestPublished(t *testing.T) {
	for text, want := range map[string]bool{
		"[package]\nname = \"a\"\nlicense = \"MIT\"\ndescription = \"x\"\n":                    true,
		"[package]\nname = \"a\"\nlicense.workspace = true\ndescription = \"x\"\n":             true,
		"[package]\nname = \"a\"\nlicense = \"MIT\"\n":                                         false,
		"[package]\nname = \"a\"\nlicense = \"MIT\"\ndescription = \"x\"\npublish = false\n":   false,
		"[package]\nname = \"a\"\nlicense = \"MIT\"\ndescription = \"x\"\npublish = []\n":      false,
		"[package]\nname = \"a\"\nlicense = \"MIT\"\ndescription = \"x\"\npublish = [\"b\"]\n": true,
		"[package\n": true,
	} {
		if got := Published([]byte(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
