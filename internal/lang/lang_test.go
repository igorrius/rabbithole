package lang

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestOf(t *testing.T) {
	for path, want := range map[string]string{"a/b.go": "go", "b_test.go": "go", "go.mod": "", "a.go.txt": "", "web/a.ts": "ts", "web/a.css": "", "go": "", "": ""} {
		if l, ok := Of(path); l.ID != want || ok != (want != "") || Known(path) != ok {
			t.Errorf("%s: %q, %v", path, l.ID, ok)
		}
	}
	if !Go.IsTest("a/b_test.go") || Go.IsTest("a/b.go") {
		t.Error("tests are not told from other code")
	}
	for path, want := range map[string]bool{"a/b.test.tsx": true, "a/b.tsx": false, "a/__tests__/b.ts": true, "a/test_b.py": true, "a/contest_b.py": false, "tests/b.py": true,
		"tests/b.txt": false, "src/test/java/B.java": true, "B.java": false, "BTest.java": true, "a/tests/b.rs": true, "a/BTests.cs": true, "a/BTest.php": true} {
		if IsTest(path) != want {
			t.Errorf("%s: %v", path, !want)
		}
	}
}

func TestLanguagesAreComplete(t *testing.T) {
	ids := []string{}
	for _, l := range All() {
		if l.ID == "" || l.Name == "" || len(l.Extensions) == 0 || slices.Contains(ids, l.ID) {
			t.Errorf("%+v", l)
		}
		ids = append(ids, l.ID)
		if _, err := regexp.Compile(l.Settings); err != nil {
			t.Error(err)
		}
	}
}

// A new language must not need changes all over the program.
func TestOnlyLanguagesKnowTheirFiles(t *testing.T) {
	names := regexp.MustCompile(`["'` + "`" + `](\*|:!\*)?(_test)?\.go["'` + "`" + `]`)
	for _, dir := range []string{"../server", "../routes", "../behavior", "../risk", "../live", "../guidance", "../codetools", "../codeindex", "../outside", "../rules", "../../cmd", "../../web/src"} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Name() == "xdump" {
				return filepath.SkipDir
			}
			code := strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")
			if d.IsDir() || !code || strings.HasSuffix(p, "_test.go") || strings.Contains(p, ".test.") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				if names.MatchString(line) {
					t.Errorf("%s:%d knows how files of a language are called; ask lang, or languages.ts in the page:\n%s", p, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
