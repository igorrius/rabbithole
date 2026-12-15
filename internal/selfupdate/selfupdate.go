// Package selfupdate replaces the running binary with the latest GitHub release.
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultBaseURL is where releases are published.
const DefaultBaseURL = "https://github.com/igorrius/rabbithole/releases"

const (
	binaryName    = "rabbithole"
	checksumsName = "checksums.txt"
	maxDownload   = 256 << 20
)

// Updater finds and installs releases for one platform.
type Updater struct {
	BaseURL      string // releases URL without a trailing slash
	Client       *http.Client
	GOOS, GOARCH string
	// Report is told what Install is doing; done and total are bytes of the
	// download, total is 0 when the server does not say.
	Report func(stage Stage, done, total int64)
}

// Stage of Install.
type Stage int

const (
	Downloading Stage = iota
	Verifying
	Installing
)

func (u *Updater) report(stage Stage, done, total int64) {
	if u.Report != nil {
		u.Report(stage, done, total)
	}
}

// countingReader reports how much of a download has arrived.
type countingReader struct {
	r    io.Reader
	n    int64
	read func(n int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	c.read(c.n)
	return n, err
}

// Latest returns the tag of the newest release. It follows the /latest redirect
// instead of calling the API, which is rate-limited for anonymous clients.
func (u *Updater) Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.BaseURL+"/latest", nil)
	if err != nil {
		return "", fmt.Errorf("latest release: %w", err)
	}
	client := *u.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("latest release: %w", err)
	}
	defer res.Body.Close()
	loc, err := res.Location()
	if err != nil {
		return "", fmt.Errorf("latest release: unexpected response %s", res.Status)
	}
	tag := path.Base(loc.Path)
	if path.Base(path.Dir(loc.Path)) != "tag" {
		return "", errors.New("latest release: no release has been published yet")
	}
	if _, err := parseVersion(tag); err != nil {
		return "", fmt.Errorf("latest release: %w", err)
	}
	return tag, nil
}

// Install downloads release tag, verifies its checksum and atomically replaces target.
// On any error target is left untouched.
func (u *Updater) Install(ctx context.Context, tag, target string) error {
	archive := fmt.Sprintf("%s_%s_%s.tar.gz", binaryName, u.GOOS, u.GOARCH)
	base := u.BaseURL + "/download/" + tag + "/"
	u.report(Downloading, 0, 0)
	sums, err := u.get(ctx, base+checksumsName, func(int64, int64) {})
	if err != nil {
		return err
	}
	want, err := findChecksum(sums, archive)
	if err != nil {
		return err
	}
	data, err := u.get(ctx, base+archive, func(done, total int64) { u.report(Downloading, done, total) })
	if err != nil {
		return err
	}
	u.report(Verifying, 0, 0)
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", archive, got, want)
	}
	bin, err := extractBinary(data)
	if err != nil {
		return fmt.Errorf("unpack %s: %w", archive, err)
	}
	u.report(Installing, 0, 0)
	return replaceFile(target, bin)
}

func (u *Updater) get(ctx context.Context, url string, progress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	res, err := u.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, res.Status)
	}
	body := &countingReader{r: res.Body, read: func(n int64) { progress(n, max(res.ContentLength, 0)) }}
	data, err := io.ReadAll(io.LimitReader(body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("download %s: larger than %d bytes", url, maxDownload)
	}
	return data, nil
}

func findChecksum(sums []byte, name string) (string, error) {
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			return f[0], nil
		}
	}
	return "", fmt.Errorf("the release has no build for this platform (%s)", name)
}

func extractBinary(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("no %s inside", binaryName)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == binaryName && h.Typeflag == tar.TypeReg {
			if h.Size > maxDownload {
				return nil, fmt.Errorf("%s is larger than %d bytes", binaryName, maxDownload)
			}
			return io.ReadAll(tr)
		}
	}
}

// replaceFile writes next to target and renames, so a running binary keeps working.
func replaceFile(target string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(target), "."+binaryName+"-*")
	if err != nil {
		return fmt.Errorf("replace %s: %w", target, err)
	}
	defer func() {
		if err != nil {
			_ = f.Close() // the first error is what matters
			os.Remove(f.Name())
			err = fmt.Errorf("replace %s: %w", target, err)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(0o755); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}

// Newer reports whether release latest is newer than current.
func Newer(latest, current string) (bool, error) {
	l, err := parseVersion(latest)
	if err != nil {
		return false, err
	}
	c, err := parseVersion(current)
	if err != nil {
		return false, err
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i], nil
		}
	}
	return false, nil
}

// parseVersion accepts only vMAJOR.MINOR.PATCH, the form release tags use.
func parseVersion(s string) (v [3]int, err error) {
	rest, ok := strings.CutPrefix(s, "v")
	parts := strings.Split(rest, ".")
	if !ok || len(parts) != 3 {
		return v, fmt.Errorf("%q is not a release version", s)
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return v, fmt.Errorf("%q is not a release version", s)
		}
		v[i] = int(n)
	}
	return v, nil
}
