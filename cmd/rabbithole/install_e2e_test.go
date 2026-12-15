//go:build e2e

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstallScript builds a release with scripts/dist.sh and installs it with install.sh.
func TestInstallScript(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "web/dist/index.html")); err != nil {
		t.Skip("web/dist is not built")
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	build := exec.Command(filepath.Join(root, "scripts/dist.sh"), "v9.8.7")
	build.Env = append(os.Environ(), "PLATFORMS="+platform)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("dist: %v\n%s", err, out)
	}
	dist := filepath.Join(root, "bin/dist")

	corrupt := false
	mux := http.NewServeMux()
	mux.Handle("/latest", http.RedirectHandler("/tag/v9.8.7", http.StatusFound))
	mux.HandleFunc("/tag/v9.8.7", func(http.ResponseWriter, *http.Request) {})
	files := http.StripPrefix("/download/v9.8.7/", http.FileServer(http.Dir(dist)))
	mux.HandleFunc("/download/v9.8.7/", func(w http.ResponseWriter, r *http.Request) {
		if corrupt && strings.HasSuffix(r.URL.Path, ".tar.gz") {
			w.Write([]byte("not the release"))
			return
		}
		files.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin/rabbithole")
	install := func() (string, error) {
		// Piped, as in the README.
		script, err := os.Open(filepath.Join(root, "install.sh"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = script.Close() }()
		cmd := exec.Command("sh")
		cmd.Stdin = script
		cmd.Env = append(os.Environ(), "HOME="+home, "RABBITHOLE_RELEASES_URL="+srv.URL,
			"RABBITHOLE_INSTALL_DIR=", "RABBITHOLE_VERSION=")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	for range 2 { // the second run is an update over an existing binary
		if out, err := install(); err != nil || !strings.Contains(out, "Installed rabbithole v9.8.7") {
			t.Fatalf("install: %v\n%s", err, out)
		}
	}
	before, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}

	corrupt = true
	if out, err := install(); err == nil || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("corrupt archive accepted: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(bin); string(after) != string(before) {
		t.Fatal("failed install changed the binary")
	}
	if left, _ := os.ReadDir(filepath.Dir(bin)); len(left) != 1 {
		t.Fatalf("temp files left: %v", left)
	}
}
