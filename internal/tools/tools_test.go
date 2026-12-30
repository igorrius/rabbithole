package tools

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func script(version string) string { return "#!/bin/sh\necho 'Version " + version + "'\n" }

func tgz(t *testing.T, files map[string]string, link bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, text := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(text))
	}
	if link {
		_ = tw.WriteHeader(&tar.Header{Name: "package/evil", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha512.Sum512(b)
	return "sha512-" + base64.StdEncoding.EncodeToString(s[:])
}

func tool(url, sha string) Tool {
	return Tool{ID: "fake", Name: "Fake", Command: "fake", Version: "7.0.2", Major: 7, VersionArgs: []string{"--version"},
		Packages: map[string]Package{Platform(): {URL: url, SHA512: sha, Program: "package/lib/fake"}}}
}

func skipWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
}

func TestInstall(t *testing.T) {
	skipWindows(t)
	good := tgz(t, map[string]string{"package/lib/fake": script("7.0.2"), "package/lib/lib.d.ts": "x"}, false)
	bad := tgz(t, map[string]string{"../../escape": "x"}, false)
	linked := tgz(t, map[string]string{"package/lib/fake": script("7.0.2")}, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good":
			_, _ = w.Write(good)
		case "/bad":
			_, _ = w.Write(bad)
		case "/link":
			_, _ = w.Write(linked)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	home := t.TempDir()

	for name, tt := range map[string]Tool{
		"checksum":  tool(srv.URL+"/good", sum(bad)),
		"escape":    tool(srv.URL+"/bad", sum(bad)),
		"link":      tool(srv.URL+"/link", sum(linked)),
		"not found": tool(srv.URL+"/none", sum(good)),
	} {
		if _, err := Install(t.Context(), tt, home, srv.Client()); err == nil {
			t.Errorf("%s: installed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "..", "escape")); err == nil {
		t.Error("a file was written out of the directory")
	}

	hexed := tool(srv.URL+"/good", "")
	s := sha256.Sum256(good)
	p := hexed.Packages[Platform()]
	p.SHA512, p.SHA256 = "", hex.EncodeToString(s[:])
	hexed.Packages[Platform()] = p
	if _, err := Install(t.Context(), hexed, t.TempDir(), srv.Client()); err != nil {
		t.Errorf("a sum in hex: %v", err)
	}
	f, err := Install(t.Context(), tool(srv.URL+"/good", sum(good)), home, srv.Client())
	if err != nil || f.Version != "7.0.2" || f.From != "rabbithole" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := os.Stat(filepath.Join(home, "tools", "fake", "7.0.2", "package", "lib", "lib.d.ts")); err != nil {
		t.Error("the files beside the program are missing")
	}
	entries, _ := os.ReadDir(filepath.Join(home, "tools", "fake"))
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestFind(t *testing.T) {
	skipWindows(t)
	home, repo, bin := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(p, text string) string {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tt := tool("", sum(nil))
	t.Setenv("PATH", filepath.Join(repo, "node_modules", ".bin"))
	write(filepath.Join(repo, "node_modules", ".bin", "fake"), script("7.3.0"))
	if _, err := Find(t.Context(), tt, home, "", repo); !errors.Is(err, ErrMissing) {
		t.Errorf("a program of the repository was taken: %v", err)
	}

	t.Setenv("PATH", bin)
	write(filepath.Join(bin, "fake"), script("5.9.3"))
	if _, err := Find(t.Context(), tt, home, "", repo); !errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "7 or newer") {
		t.Errorf("an old version was taken: %v", err)
	}
	own := write(filepath.Join(tt.Dir(home), "package", "lib", "fake"), script("7.0.2"))
	if f, err := Find(t.Context(), tt, home, "", repo); err != nil || f.Path != own {
		t.Errorf("%+v %v", f, err)
	}
	write(filepath.Join(bin, "fake"), script("7.1.1-rc"))
	if f, err := Find(t.Context(), tt, home, "", repo); err != nil || f.From != "path" || f.Version != "7.1.1-rc" {
		t.Errorf("%+v %v", f, err)
	}
	set := write(filepath.Join(t.TempDir(), "mine"), script("8.0.0"))
	if f, err := Find(t.Context(), tt, home, set, repo); err != nil || f.Path != set || f.From != "settings" {
		t.Errorf("%+v %v", f, err)
	}
}

// Programs such as those of rustup read in the current directory which version to run.
func TestVersionIsNotAskedInTheRepository(t *testing.T) {
	skipWindows(t)
	bin, repo := t.TempDir(), t.TempDir()
	p := filepath.Join(bin, "fake")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n[ -e toolchain ] || echo 7.0.2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "toolchain"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	if _, err := Find(t.Context(), tool("", sum(nil)), t.TempDir(), p, ""); err != nil {
		t.Error(err)
	}
}

func TestInstallOtherArchives(t *testing.T) {
	skipWindows(t)
	var gz, good, bad bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(script("7.0.2")))
	_ = w.Close()
	for buf, name := range map[*bytes.Buffer]string{&good: "package/lib/fake", &bad: "../escape"} {
		z := zip.NewWriter(buf)
		f, _ := z.Create(name)
		_, _ = f.Write([]byte(script("7.0.2")))
		_ = z.Close()
	}
	archives := map[string][]byte{"/fake.gz": gz.Bytes(), "/good.zip": good.Bytes(), "/bad.zip": bad.Bytes()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archives[r.URL.Path]) }))
	defer srv.Close()
	for name, ok := range map[string]bool{"/fake.gz": true, "/good.zip": true, "/bad.zip": false} {
		tt := tool(srv.URL+name, sum(archives[name]))
		if name == "/fake.gz" {
			p := tt.Packages[Platform()]
			p.Program = "fake"
			tt.Packages[Platform()] = p
		}
		if _, err := Install(t.Context(), tt, t.TempDir(), srv.Client()); (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestProxyIsNotUsed(t *testing.T) {
	skipWindows(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "rustup"), []byte(script("7.0.2")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("rustup", filepath.Join(bin, "fake")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	tt := tool("", sum(nil))
	tt.Proxy = "rustup"
	if _, err := Find(t.Context(), tt, t.TempDir(), "", ""); !errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "rustup") {
		t.Error(err)
	}
}

// Linux does not start a file that is open for writing, as that of a program just
// installed is while another process that was started meanwhile holds it.
func TestVersionOfAProgramStillBusy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux refuses it")
	}
	p := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(p, []byte(script("1.2.3")), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(150*time.Millisecond, func() { _ = f.Close() })
	tool := Tool{Name: "tool", VersionArgs: []string{"--version"}}
	if v, err := tool.versionOf(t.Context(), p); err != nil || v != "1.2.3" {
		t.Fatalf("got %q, %v", v, err)
	}
}

func TestAScriptOfNodeIsNotTheProgram(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("#!/usr/bin/env node\nconsole.log('Version 7.1.2')\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(filepath.ListSeparator)+os.Getenv("PATH"))
	_, err := Find(t.Context(), Tool{ID: "tool", Name: "Tool", Command: "tool"}, t.TempDir(), "", "")
	if runtime.GOOS != "windows" && (!errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "script of Node.js")) {
		t.Fatalf("got %v", err)
	}
}
