// Package tools finds and installs the programs that languages need, such as a
// language server. A program is described by data. It is never taken from the
// reviewed repository, and it is installed only when the user asks, with a pinned
// version and checksum, into the directory of rabbithole.
package tools

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Tool is a program of a language.
type Tool struct {
	ID   string `json:"id"`   // also the name of its directory
	Name string `json:"name"` // for people
	// Command is the name of the program without ".exe".
	Command string `json:"command"`
	// Version is the one installed; Major is the least one taken from elsewhere.
	Version string `json:"version"`
	Major   int    `json:"-"`
	// VersionArgs make the program print its version.
	VersionArgs []string `json:"-"`
	// Proxy is a program beside the command that the command may be another name of,
	// such as rustup: it asks the project which version to run, so it is not used.
	Proxy string `json:"-"`
	// Env is what the program needs of this computer to start, such as the place of its
	// runtime; an error if that is not there. nil if it needs nothing.
	Env func() ([]string, error) `json:"-"`
	// Packages to install, by GOOS/GOARCH.
	Packages map[string]Package `json:"-"`
	// RunsProjectCode: the program may run code of the reviewed project.
	RunsProjectCode bool `json:"runsProjectCode"`
}

// Package is an archive (.tgz, .zip, .nupkg) with the program, or the program itself (.gz).
type Package struct {
	URL string
	// SHA512 of the archive, in base64 as npm gives it; or SHA256 in hex as GitHub does.
	SHA512, SHA256 string
	// Program is its path in the archive; its name for .gz.
	Program string
	// Size when unpacked, in bytes, for people.
	Size int64
}

// Found is a program that can be used.
type Found struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	// From: "settings", "path" or "rabbithole".
	From string `json:"from"`
}

// ErrMissing: the program is not there, or too old.
var ErrMissing = errors.New("not found")

// Platform is the key of Packages for this computer.
func Platform() string { return runtime.GOOS + "/" + runtime.GOARCH }

// Installable reports whether there is a package for this computer.
func (t Tool) Installable() (Package, bool) {
	p, ok := t.Packages[Platform()]
	return p, ok
}

func (t Tool) file() string {
	if runtime.GOOS == "windows" {
		return t.Command + ".exe"
	}
	return t.Command
}

// Dir is where rabbithole keeps its copy.
func (t Tool) Dir(home string) string { return filepath.Join(home, "tools", t.ID, t.Version) }

// Find looks in the settings, in PATH, then in the directory of rabbithole. A
// program inside repo is never taken.
func Find(ctx context.Context, t Tool, home, configured, repo string) (Found, error) {
	var tried []string
	try := func(p, from string) (Found, bool) {
		if p == "" || inside(p, repo) {
			return Found{}, false
		}
		if t.proxy(p) {
			tried = append(tried, fmt.Sprintf("%s: only starts what %s has installed", p, t.Proxy))
			return Found{}, false
		}
		if ofNode(p) {
			tried = append(tried, p+": is a script of Node.js, which rabbithole does not start")
			return Found{}, false
		}
		v, err := t.versionOf(ctx, p)
		if err != nil {
			tried = append(tried, fmt.Sprintf("%s: %v", p, err))
			return Found{}, false
		}
		return Found{Path: p, Version: v, From: from}, true
	}
	if f, ok := try(configured, "settings"); ok {
		return f, nil
	}
	if p, err := exec.LookPath(t.file()); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			if f, ok := try(abs, "path"); ok {
				return f, nil
			}
		}
	}
	if pkg, ok := t.Installable(); ok {
		own := filepath.Join(t.Dir(home), filepath.FromSlash(pkg.Program))
		if _, err := os.Stat(own); err == nil {
			if f, ok := try(own, "rabbithole"); ok {
				return f, nil
			}
		}
	}
	if len(tried) > 0 {
		return Found{}, fmt.Errorf("%w: %s", ErrMissing, strings.Join(tried, "; "))
	}
	return Found{}, ErrMissing
}

// ofNode returns whether p is a script for Node.js, as npm installs beside the program
// of TypeScript 7. It tells its version, but does not work as a server, which gets
// nothing of the environment.
func ofNode(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	line := make([]byte, 128)
	n, _ := io.ReadFull(f, line)
	first, _, _ := strings.Cut(string(line[:n]), "\n")
	return strings.HasPrefix(first, "#!") && strings.Contains(first, "node")
}

func (t Tool) proxy(p string) bool {
	if t.Proxy == "" {
		return false
	}
	name := t.Proxy
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	a, err1 := os.Stat(p)
	b, err2 := os.Stat(filepath.Join(filepath.Dir(p), name))
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

func inside(p, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var versionText = regexp.MustCompile(`(\d+)\.(\d+)(\.\d+)?(-[0-9A-Za-z.-]+)?`)

// versionOf runs the program; it must print a version not older than Major.
func (t Tool) versionOf(ctx context.Context, p string) (string, error) {
	env, err := t.Environment()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, t.VersionArgs...)
	// Not the directory rabbithole was started in: that is the reviewed repository, and
	// some programs, such as those of rustup, ask it which version to run.
	cmd.Env, cmd.Dir = env, filepath.Dir(p)
	out, err := cmd.Output()
	// A program just written is busy for a moment if another one was started meanwhile:
	// that one has inherited the open file, until it runs (golang/go#22315).
	for errors.Is(err, syscall.ETXTBSY) && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
		cmd = exec.CommandContext(ctx, p, t.VersionArgs...)
		cmd.Env, cmd.Dir = env, filepath.Dir(p)
		out, err = cmd.Output()
	}
	if err != nil {
		return "", fmt.Errorf("does not start: %w", err)
	}
	m := versionText.FindStringSubmatch(string(out))
	if m == nil {
		return "", errors.New("prints no version")
	}
	if major, _ := strconv.Atoi(m[1]); major < t.Major {
		return "", fmt.Errorf("version %s, %d or newer is needed", m[0], t.Major)
	}
	return m[0], nil
}

// Environment is that of Env, never nil: nothing else is passed on.
func (t Tool) Environment() ([]string, error) {
	if t.Env == nil {
		return []string{}, nil
	}
	return t.Env()
}

// maxDownload limits an archive.
const maxDownload = 512 << 20

// Install downloads the package for this computer, checks it and unpacks it into the
// directory of rabbithole.
func Install(ctx context.Context, t Tool, home string, client *http.Client) (Found, error) {
	pkg, ok := t.Installable()
	if !ok {
		return Found{}, fmt.Errorf("%s cannot be installed on %s", t.Name, Platform())
	}
	if _, err := t.Environment(); err != nil { // before a large download
		return Found{}, fmt.Errorf("%s: %w", t.Name, err)
	}
	sum, err := checksum(pkg)
	if err != nil {
		return Found{}, fmt.Errorf("checksum of %s: %w", t.Name, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pkg.URL, nil)
	if err != nil {
		return Found{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return Found{}, fmt.Errorf("download %s: %w", t.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Found{}, fmt.Errorf("download %s: %s", t.Name, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return Found{}, fmt.Errorf("download %s: %w", t.Name, err)
	}
	if len(data) > maxDownload {
		return Found{}, fmt.Errorf("download %s: larger than %d MB", t.Name, maxDownload>>20)
	}
	if !sum(data) {
		return Found{}, fmt.Errorf("download %s: the checksum does not match", t.Name)
	}

	dir := t.Dir(home)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return Found{}, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".install-")
	if err != nil {
		return Found{}, err
	}
	defer os.RemoveAll(tmp)
	switch path.Ext(pkg.URL) {
	case ".zip", ".nupkg":
		err = unzip(data, tmp)
	case ".gz":
		if !strings.HasSuffix(pkg.URL, ".tar.gz") {
			err = gunzip(data, filepath.Join(tmp, filepath.FromSlash(pkg.Program)))
			break
		}
		fallthrough
	default:
		err = unpack(data, tmp)
	}
	if err != nil {
		return Found{}, fmt.Errorf("unpack %s: %w", t.Name, err)
	}
	program := filepath.Join(tmp, filepath.FromSlash(pkg.Program))
	if err := os.Chmod(program, 0o755); err != nil {
		return Found{}, fmt.Errorf("unpack %s: %w", t.Name, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return Found{}, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return Found{}, err
	}
	p := filepath.Join(dir, filepath.FromSlash(pkg.Program))
	v, err := t.versionOf(ctx, p)
	if err != nil {
		return Found{}, fmt.Errorf("%s does not work after it was installed: %w", t.Name, err)
	}
	return Found{Path: p, Version: v, From: "rabbithole"}, nil
}

// checksum returns a check of an archive against the sum of its package.
func checksum(p Package) (func([]byte) bool, error) {
	if p.SHA256 != "" {
		want, err := hex.DecodeString(p.SHA256)
		if err != nil || len(want) != sha256.Size {
			return nil, fmt.Errorf("%q", p.SHA256)
		}
		return func(b []byte) bool { got := sha256.Sum256(b); return bytes.Equal(got[:], want) }, nil
	}
	want, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.SHA512, "sha512-"))
	if err != nil || len(want) != sha512.Size {
		return nil, fmt.Errorf("%q", p.SHA512)
	}
	return func(b []byte) bool { got := sha512.Sum512(b); return bytes.Equal(got[:], want) }, nil
}

// unpack writes the files of a .tgz below dir. Links and paths that lead out are refused.
func unpack(data []byte, dir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(path.Clean(strings.TrimPrefix(h.Name, "/")))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%q leads out of the archive", h.Name)
		}
		target := filepath.Join(dir, name)
		if !strings.HasPrefix(target, filepath.Clean(dir)+string(filepath.Separator)) {
			return fmt.Errorf("%q leads out of the archive", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := write(target, tr); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%q is no plain file", h.Name)
		}
	}
}

// gunzip writes the one file of a .gz.
func gunzip(data []byte, to string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return write(to, gz)
}

func write(to string, from io.Reader) error {
	f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(from, maxDownload))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// unzip writes the files of a .zip below dir, with the same rules as unpack.
func unzip(data []byte, dir string) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, e := range z.File {
		name := filepath.FromSlash(path.Clean(e.Name))
		if !filepath.IsLocal(name) || strings.Contains(e.Name, "..") {
			return fmt.Errorf("%q leads out of the archive", e.Name)
		}
		target := filepath.Join(dir, name)
		if e.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if !e.Mode().IsRegular() {
			return fmt.Errorf("%q is no plain file", e.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		r, err := e.Open()
		if err != nil {
			return err
		}
		err = write(target, r)
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
