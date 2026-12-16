//go:build e2e

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestUpdateFromThePage runs an old version, updates it over the API and expects the
// new one to go on in the same process, at the same address and with the same token.
func TestUpdateFromThePage(t *testing.T) {
	dir := t.TempDir()
	build := func(version, releases, out string) {
		t.Helper()
		sh(t, ".", "go", "build", "-ldflags", "-X main.version="+version+" -X main.releases="+releases, "-o", out, ".")
	}
	archive := fmt.Sprintf("rabbithole_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	mux := http.NewServeMux()
	mux.Handle("/latest", http.RedirectHandler("/tag/v1.1.0", http.StatusFound))
	mux.Handle("/download/v1.1.0/", http.StripPrefix("/download/v1.1.0/", http.FileServer(http.Dir(dir))))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	build("v1.1.0", srv.URL, filepath.Join(dir, "rabbithole"))
	sh(t, dir, "tar", "-czf", archive, "rabbithole")
	data, err := os.ReadFile(filepath.Join(dir, archive))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(data), archive), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "rabbithole")
	build("v1.0.0", srv.URL, bin)
	a := launch(t, bin, t.TempDir(), buildRepo(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "package a\n\nfunc A() {}\n"}))

	type state struct{ Version, Latest, Stage, Error string }
	get := func() (st state) {
		t.Helper()
		code, body := a.do(t, "GET", "/api/update", "")
		if err := json.Unmarshal([]byte(body), &st); code != 200 || err != nil {
			t.Fatalf("update: %d %s", code, body)
		}
		return st
	}
	if st := get(); st.Version != "v1.0.0" || st.Latest != "v1.1.0" {
		t.Fatalf("%+v", st)
	}
	if res, err := http.Post(a.base+"/api/update", "", nil); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a token: %v %v", res, err)
	}
	if code, body := a.do(t, "POST", "/api/comments", `{"path":"a.go","side":"new","line":3,"hunkId":"x","kind":"question","body":"still here?"}`); code != 201 {
		t.Fatalf("comment %d %s", code, body)
	}
	if code, body := a.do(t, "POST", "/api/update", ""); code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, body)
	}
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		st, err := func() (state, error) {
			req, _ := http.NewRequest("GET", a.base+"/api/update", nil)
			req.Header.Set("X-Rabbithole-Token", a.token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return state{}, err // a connection that was open may break
			}
			defer res.Body.Close()
			var st state
			return st, json.NewDecoder(res.Body).Decode(&st)
		}()
		if err == nil && st.Version == "v1.1.0" {
			break
		}
		if st.Error != "" || time.Now().After(end) {
			t.Fatalf("not updated: %+v, %v; stderr %s", st, err, a.stderr)
		}
	}
	if st := get(); st.Latest != "" || st.Stage != "" {
		t.Fatalf("%+v", st)
	}
	if _, body := a.do(t, "GET", "/api/comments", ""); !strings.Contains(body, "still here?") {
		t.Fatalf("comments %s", body)
	}
	if out, err := exec.Command(bin, "--version").Output(); err != nil || !strings.Contains(string(out), "v1.1.0") {
		t.Fatalf("%s %v", out, err)
	}
	a.interrupt(t, 10*time.Second) // the same process
}
