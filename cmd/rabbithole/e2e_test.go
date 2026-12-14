//go:build e2e

package main

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

func sh(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func TestE2E(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rabbithole")
	sh(t, ".", "go", "build", "-o", bin, ".")

	repo := t.TempDir()
	sh(t, repo, "git", "init", "-q", "-b", "main")
	sh(t, repo, "git", "config", "user.email", "t@e")
	sh(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644)
	sh(t, repo, "git", "add", "-A")
	sh(t, repo, "git", "commit", "-qm", "base")
	sh(t, repo, "git", "checkout", "-q", "-b", "feat")
	os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n\nfunc A() {}\n"), 0o644)
	sh(t, repo, "git", "commit", "-qam", "feat")

	cmd := exec.Command(bin, "--no-open", "--repo", repo, "main..feat")
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+t.TempDir())
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	urlRe := regexp.MustCompile(`(http://127\.0\.0\.1:\d+)/\?t=([0-9a-f]{32})`)
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var base, token string
	select {
	case l := <-lines:
		m := urlRe.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("unexpected first line %q (stderr %s)", l, stderr.String())
		}
		base, token = m[1], m[2]
	case <-time.After(20 * time.Second):
		t.Fatalf("no URL printed; stderr: %s", stderr.String())
	}

	do := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("X-Rabbithole-Token", token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := do("GET", "/api/review", ""); code != 200 || !strings.Contains(body, `"a.go"`) {
		t.Fatalf("review %d %s", code, body)
	}
	if code, body := do("POST", "/api/comments", `{"path":"a.go","side":"new","line":3,"hunkId":"x","kind":"question","body":"why empty?"}`); code != 201 {
		t.Fatalf("comment %d %s", code, body)
	}
	if _, body := do("GET", "/api/report.md", ""); !strings.Contains(body, "why empty?") {
		t.Fatalf("report %s", body)
	}
	if res, err := http.Get(base + "/"); err != nil || res.StatusCode != 200 {
		t.Fatalf("index: %v %v", res, err)
	}

	cmd.Process.Signal(syscall.SIGINT)
	done := make(chan error)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v; stderr %s", err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not exit after SIGINT")
	}
}
