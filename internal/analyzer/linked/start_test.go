package linked

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/tools"
)

// A server that looks for a program by its name must not find one in the reviewed
// code, nor settings the code has brought along.
func TestServerFindsNothingOfTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
	out := t.TempDir()
	write := func(p, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	server := filepath.Join(out, "server")
	write(server, "#!/bin/sh\ncargo\n[ -e \"$XDG_CONFIG_HOME/planted\" ] && echo > "+out+"/settings\necho > "+out+"/started\n")

	a := New(lang.Language{ID: "x", Name: "X", Server: &lang.Server{Home: map[string]string{"own/a.toml": "x"}}}, Config{CacheDir: t.TempDir()})
	a.tool = tools.Found{Path: server}
	a.src = files{"a.x": "", ".rabbithole-home/planted": ""}
	if err := a.export(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	write(filepath.Join(a.root, "cargo"), "#!/bin/sh\necho > "+out+"/ran\n")
	if c, err := a.start(t.Context()); err == nil {
		c.Close()
		t.Fatal("the fake server cannot answer")
	}
	for name, want := range map[string]bool{"started": true, "ran": false, "settings": false} {
		if _, err := os.Stat(filepath.Join(out, name)); (err == nil) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	home := a.home()
	if _, err := os.Stat(filepath.Join(home, "own", "a.toml")); err != nil {
		t.Error(err)
	}
	a.Close()
	if _, err := os.Stat(home); err == nil {
		t.Error("the home of the server was left behind")
	}
}
