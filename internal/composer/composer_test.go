package composer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	const lock = `{"packages": [{"name": "acme/a", "version": "v2.0.0"}, {"name": "acme/b", "version": "1.0.0"}], "packages-dev": [{"name": "acme/dev", "version": "3.0.0"}]}`
	for name, c := range map[string]struct{ lock, installed, want string }{
		"no lock file":       {"", "", ""},
		"broken lock file":   {"{", "", ""},
		"nothing asked for":  {`{"packages": []}`, "", ""},
		"nothing installed":  {lock, "", "are not installed"},
		"all as asked":       {lock, `{"packages": [{"name": "acme/a", "version": "v2.0.0"}, {"name": "Acme/B", "version": "1.0.0"}, {"name": "acme/dev", "version": "3.0.0"}], "dev": true}`, ""},
		"without dev":        {lock, `{"packages": [{"name": "acme/a", "version": "v2.0.0"}, {"name": "acme/b", "version": "1.0.0"}], "dev": false}`, ""},
		"older installation": {lock, `{"packages": [{"name": "acme/a", "version": "v1.0.0"}, {"name": "acme/b", "version": "1.0.0"}], "dev": true}`, "of 3, 1 missing and 1 of another version"},
		"of Composer 1":      {lock, `[{"name": "acme/a", "version": "v2.0.0"}, {"name": "acme/b", "version": "1.0.0"}]`, "of 3, 1 missing."},
	} {
		dir := t.TempDir()
		for p, text := range map[string]string{Lock: c.lock, Installed: c.installed} {
			if text == "" {
				continue
			}
			full := filepath.Join(dir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := Check(dir); got == "" != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
