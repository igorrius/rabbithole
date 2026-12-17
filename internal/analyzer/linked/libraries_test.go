package linked

import (
	"os"
	"path/filepath"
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
