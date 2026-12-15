//go:build e2e && unix

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// A person runs init in a terminal, presses Enter and signs in in the browser.
func TestE2EInit(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "rabbithole")
	sh(t, ".", "go", "build", "-o", bin, ".")
	token := "sk-ant-oat01-" + strings.Repeat("Zz9", 32)
	script := "#!/bin/sh\ncase \"$1\" in\n--version) echo '2.1.0 (Claude Code)';;\nsetup-token) printf 'code? '; read code; echo \"ok $code\"; echo '" + token + "';;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	cmd := exec.Command(bin, "init")
	cmd.Dir = dir // not a repository
	cmd.Env = append(os.Environ(), "RABBITHOLE_HOME="+home, "PATH="+dir+":"+os.Getenv("PATH"))
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 80})
	if err != nil {
		t.Skip("no pseudo-terminals here: ", err)
	}
	defer func() { _ = tty.Close() }()
	var out bytes.Buffer
	seen := make(chan struct{})
	go func() { // answer each question when it appears
		defer close(seen)
		answers := map[string]string{"guide use?": "\n", "sign in to Claude?": "\n", "code? ": "abc\r"}
		buf := make([]byte, 1024)
		for {
			n, err := tty.Read(buf)
			out.Write(buf[:n])
			for q, a := range answers {
				if strings.Contains(out.String(), q) {
					delete(answers, q)
					_, _ = io.WriteString(tty, a)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	err = cmd.Wait()
	<-seen
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out.String())
	}
	b, err := os.ReadFile(filepath.Join(home, "credentials.json"))
	if err != nil || !strings.Contains(string(b), token) {
		t.Errorf("credentials: %v; output:\n%s", err, out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(home, "config.json")); !strings.Contains(string(b), `"auth": "token"`) || strings.Contains(string(b), token) {
		t.Errorf("config: %s", b)
	}
}

// Ctrl+C must work at our own questions, with and without echo.
func TestE2EInitInterrupted(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "rabbithole")
	sh(t, ".", "go", "build", "-o", bin, ".")
	script := "#!/bin/sh\necho '2.1.0 (Claude Code)'\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		args   []string
		prompt string
	}{
		"choice": {nil, "Choose 1-2"},
		"paste":  {[]string{"--auth", "token"}, "Paste the token"},
	} {
		t.Run(name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			cmd := exec.Command(bin, append([]string{"init"}, tt.args...)...)
			cmd.Env = append(os.Environ(), "RABBITHOLE_HOME="+home, "PATH="+dir+":"+os.Getenv("PATH"))
			tty, err := pty.Start(cmd)
			if err != nil {
				t.Skip("no pseudo-terminals here: ", err)
			}
			defer func() { _ = tty.Close() }()
			go func() {
				var out bytes.Buffer
				buf := make([]byte, 1024)
				sent := false
				for {
					n, err := tty.Read(buf)
					out.Write(buf[:n])
					if !sent && strings.Contains(out.String(), tt.prompt) {
						sent = true
						_, _ = tty.Write([]byte{3})
					}
					if err != nil {
						return
					}
				}
			}()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("exit code 0 after Ctrl+C")
				}
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatal("Ctrl+C did nothing")
			}
			if ents, _ := os.ReadDir(home); len(ents) != 0 {
				t.Errorf("saved: %v", ents)
			}
		})
	}
}

// Reviews made with version 0.6 and earlier are still there after the update.
func TestE2EKeepsOldReviews(t *testing.T) {
	repo := buildRepo(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "package a\n\nfunc A() {}\n"})
	top, err := exec.Command("git", "-C", repo, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(bytes.TrimSpace(top))
	a := start(t, repo, func(cache string) {
		dir := filepath.Join(cache, "rabbithole", hex.EncodeToString(sum[:])[:12])
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		old := `{"version":1,"nextId":2,"comments":[{"id":1,"key":{"baseRef":"main","headRef":"feat"},"headSha":"x","path":"a.go","side":"new","line":3,"hunkId":"","kind":"question","body":"from 0.6","createdAt":"2026-12-14T10:00:00Z","updatedAt":"2026-12-14T10:00:00Z"}],"reviewed":{}}`
		if err := os.WriteFile(filepath.Join(dir, "review.json"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if _, body := a.do(t, "GET", "/api/comments", ""); !strings.Contains(body, "from 0.6") {
		t.Errorf("comments: %s", body)
	}
}
