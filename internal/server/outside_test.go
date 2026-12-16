package server

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestMarkersNextToTheCode(t *testing.T) {
	dir := t.TempDir()
	commit := func(files map[string]string) {
		write(t, dir, files)
		git(t, dir, "add", "-A")
		git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-qm", "x")
	}
	git(t, dir, "init", "-q", "-b", "main")
	const mod = "module m\n\ngo 1.24\n\nrequire github.com/jackc/pgx/v5 v5.1.0\n"
	commit(map[string]string{"svc/go.mod": mod, "deploy/app.env": "SHOP_URL=x\n", "svc/a.go": "package a\n\nvar u, k = os.Getenv(\"SHOP_URL\"), os.Getenv(\"SHOP_OLD\")\n"})
	git(t, dir, "checkout", "-q", "-b", "feat")
	commit(map[string]string{
		"svc/go.mod":             strings.Replace(mod, "v5.1.0", "v5.0.0", 1),
		"svc/b.go":               "package a\n\nvar b = os.Getenv(\"SHOP_KEY\")\nvar c = os.Getenv(\"SHOP_OLD\")\nvar d = os.Getenv(\"SHOP_MODE\")\nvar e = os.Getenv(\"SHOP_PORT\")\n",
		"deploy/run.py":          "env = {'SHOP_PORT': 80}\n",
		"deploy/app.env":         "SHOP_URL=x\nSHOP_MODE=fast\n",
		"db/migrations/0002.sql": "CREATE INDEX a ON orders (id);\n",
	})
	r, err := gitx.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gitx.Resolve(t.Context(), r, gitx.Range{BaseRef: "main", HeadRef: "feat"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, _, err := store.Open(filepath.Join(t.TempDir(), "review.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{Git: r, Res: res, Store: st, Assets: fstest.MapFS{"index.html": {Data: []byte("<html>")}}}) // without any code analysis
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{srv: s, h: s.Handler(), token: s.Token()}
	var got markersResp
	if code := f.get(t, "/api/markers", &got); code != 200 {
		t.Fatal(code)
	}
	var lines []string
	for _, m := range got.Markers {
		lines = append(lines, fmt.Sprintf("%s %s:%d %s", m.Kind, m.Path, m.Line, m.Text))
		if m.HunkID == "" {
			t.Errorf("no change for %s", m.Text)
		}
	}
	want := `migrations db/migrations/0002.sql:1 Locks orders while all rows are read: if there are many, build indexes CONCURRENTLY and add constraints as NOT VALID first
settings svc/b.go:3 Reads SHOP_KEY, which no other file of the repository mentions: is it set where this will run?
dependencies svc/go.mod:5 github.com/jackc/pgx/v5 goes back from v5.1.0 to v5.0.0`
	if strings.Join(lines, "\n") != want {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), want)
	}
}
