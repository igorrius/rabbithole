package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func targz(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// release serves one release; latest is the path /latest redirects to.
func release(t *testing.T, latest string, archive []byte, sums string) *Updater {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/latest", http.RedirectHandler(latest, http.StatusFound))
	mux.HandleFunc("/download/v1.2.0/rabbithole_linux_amd64.tar.gz", func(w http.ResponseWriter, _ *http.Request) { w.Write(archive) })
	mux.HandleFunc("/download/v1.2.0/checksums.txt", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sums) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return &Updater{BaseURL: s.URL, Client: s.Client(), GOOS: "linux", GOARCH: "amd64"}
}

func TestLatest(t *testing.T) {
	tag, err := release(t, "/tag/v1.2.0", nil, "").Latest(context.Background())
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("got %q, %v", tag, err)
	}
	// GitHub redirects to the plain releases page when nothing is published.
	_, err = release(t, "/releases", nil, "").Latest(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no release") {
		t.Fatalf("got %v", err)
	}
}

func TestInstall(t *testing.T) {
	good := targz(t, "rabbithole", "new binary")
	empty := targz(t, "README", "x")
	sum := func(b []byte) string { return fmt.Sprintf("%x  rabbithole_linux_amd64.tar.gz\n", sha256.Sum256(b)) }
	for _, tc := range []struct {
		name, sums, wantErr string
		archive             []byte
	}{
		{"ok", sum(good), "", good},
		{"tampered", sum(empty), "checksum mismatch", good},
		{"other platform only", "00  rabbithole_darwin_arm64.tar.gz\n", "no build for this platform", good},
		{"no binary inside", sum(empty), "no rabbithole inside", empty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "rabbithole")
			if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
				t.Fatal(err)
			}
			err := release(t, "/tag/v1.2.0", tc.archive, tc.sums).Install(context.Background(), "v1.2.0", target)
			want := "new binary"
			if tc.wantErr != "" {
				want = "old binary"
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(target)
			if string(got) != want {
				t.Fatalf("target holds %q, want %q", got, want)
			}
			if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o755 {
				t.Fatalf("mode %v", fi.Mode())
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Fatalf("temp files left: %v", left)
			}
		})
	}
}

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"v1.10.0", "v1.9.9", true}, {"v1.2.0", "v1.2.0", false}, {"v1.2.0", "v2.0.0", false},
	} {
		if got, err := Newer(tc.latest, tc.current); err != nil || got != tc.want {
			t.Errorf("Newer(%s, %s) = %v, %v", tc.latest, tc.current, got, err)
		}
	}
	if _, err := Newer("v1.2.0", "dev"); err == nil {
		t.Error("dev accepted as a release version")
	}
}

func TestInstallReportsProgress(t *testing.T) {
	archive := targz(t, "rabbithole", "new binary")
	u := release(t, "", archive, fmt.Sprintf("%x  rabbithole_linux_amd64.tar.gz\n", sha256.Sum256(archive)))
	var stages []Stage
	var got, total int64
	u.Report = func(s Stage, done, all int64) {
		if len(stages) == 0 || stages[len(stages)-1] != s {
			stages = append(stages, s)
		}
		if s == Downloading {
			got, total = done, all
		}
	}
	if err := u.Install(context.Background(), "v1.2.0", filepath.Join(t.TempDir(), "rabbithole")); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(stages) != fmt.Sprint([]Stage{Downloading, Verifying, Installing}) || got != int64(len(archive)) || total != got {
		t.Errorf("stages %v, downloaded %d of %d, want %d", stages, got, total, len(archive))
	}
}
