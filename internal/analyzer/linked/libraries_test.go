package linked

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
)

func TestLibrariesOfTheWorkingCopy(t *testing.T) {
	repo, export := t.TempDir(), t.TempDir()
	write := func(dir, p, text string) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{repo, export} {
		write(dir, "package-lock.json", "same")
		write(dir, "web/package.json", "{}")
		write(dir, "packages/ui/index.ts", "export const v = 1")
		write(dir, "old/package-lock.json", map[string]string{repo: "old", export: "new"}[dir])
	}
	write(export, "packages/ui/index.ts", "export const v = 2") // the commit differs from the working copy
	write(repo, "node_modules/react/index.d.ts", "x")
	write(repo, "node_modules/@types/node/index.d.ts", "x")
	write(repo, "web/node_modules/vite/index.d.ts", "x")
	write(repo, "old/node_modules/left/index.d.ts", "x")
	_ = os.MkdirAll(filepath.Join(repo, "node_modules", "@shop"), 0o755)
	if err := os.Symlink(filepath.Join(repo, "packages", "ui"), filepath.Join(repo, "node_modules", "@shop", "ui")); err != nil {
		t.Skip("no links here")
	}

	libraries(&lang.Libraries{Dir: "node_modules", Locks: []string{"package-lock.json"}}, repo, export)

	for p, want := range map[string]bool{"node_modules/react/index.d.ts": true, "node_modules/@types/node/index.d.ts": true, "web/node_modules/vite/index.d.ts": true, "old/node_modules/left": false} {
		if _, err := os.Stat(filepath.Join(export, filepath.FromSlash(p))); (err == nil) != want {
			t.Errorf("%s: %v", p, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(export, "node_modules", "@shop", "ui", "index.ts"))
	if err != nil || string(b) != "export const v = 2" {
		t.Errorf("a package of the repository leads to the working copy: %q %v", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "packages", "ui", "index.ts")); string(b) != "export const v = 1" {
		t.Error("the working copy has changed")
	}
}

func TestNotesOnLibraries(t *testing.T) {
	check := func(dir string) string {
		if _, err := os.Stat(filepath.Join(dir, "vendor", "a")); err == nil {
			return ""
		}
		return "not installed"
	}
	for name, c := range map[string]struct{ mine, dir, installed, want string }{
		"as asked":          {"new", "", "vendor/a/x", ""},
		"not installed":     {"new", "", "", "not installed"},
		"another lock file": {"old", "", "vendor/a/x", "a.lock of your working copy is not that of the commit"},
		"further down":      {"new", "api", "", "api: not installed"},
	} {
		repo, export := t.TempDir(), t.TempDir()
		for p, text := range map[string]string{filepath.Join(repo, c.dir, "a.lock"): c.mine, filepath.Join(export, c.dir, "a.lock"): "new", filepath.Join(repo, c.dir, c.installed, "f"): ""} {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got := strings.Join(libraries(&lang.Libraries{Dir: "vendor", Locks: []string{"a.lock"}, Check: check}, repo, export), "; ")
		if (got == "") != (c.want == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestNoteOnLibrariesThatAreNotInstalled(t *testing.T) {
	l := &lang.Libraries{Dir: "node_modules", Locks: []string{"a.lock"}, Install: "npm ci"}
	for name, c := range map[string]struct {
		mine  map[string]string // of the working copy; the lock file of the commit is "new"
		locks []string
		want  string
	}{
		"installed":       {map[string]string{"a.lock": "new", "node_modules/x/f": ""}, []string{"a.lock"}, ""},
		"not installed":   {map[string]string{"a.lock": "new"}, []string{"a.lock", "docs/a.lock"}, "libraries are not installed (there is no node_modules)"},
		"further down":    {map[string]string{"web/a.lock": "new"}, []string{"web/a.lock"}, "libraries are not installed in web"},
		"of other commit": {map[string]string{"a.lock": "old", "node_modules/x/f": ""}, []string{"a.lock"}, "the lock file of your working copy is not that"},
	} {
		repo, export := t.TempDir(), t.TempDir()
		write := func(p, text string) {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for p, text := range c.mine {
			write(filepath.Join(repo, p), text)
		}
		for _, p := range c.locks {
			write(filepath.Join(export, p), "new")
		}
		got := libraries(l, repo, export)
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], c.want)) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
