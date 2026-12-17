//go:build unix

package upgrade

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/selfupdate"
)

type fixture struct {
	*Service
	target    string
	checks    atomic.Int32
	restarted chan string
	off       bool
	notReady  error
}

// setup runs version and publishes v1.2.0, whose program is a script.
func setup(t *testing.T, version, script string) *fixture {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "rabbithole", Mode: 0o755, Size: int64(len(script)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(script))
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	f := &fixture{target: filepath.Join(t.TempDir(), "rabbithole"), restarted: make(chan string, 1)}
	if err := os.WriteFile(f.target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		f.checks.Add(1)
		http.Redirect(w, r, "/tag/v1.2.0", http.StatusFound)
	})
	mux.HandleFunc("/download/v1.2.0/rabbithole_linux_amd64.tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) })
	mux.HandleFunc("/download/v1.2.0/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%x  rabbithole_linux_amd64.tar.gz\n", sha256.Sum256(buf.Bytes()))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.Service = New(t.Context(), Config{
		Version: version, Target: f.target,
		Updater: selfupdate.Updater{BaseURL: srv.URL, Client: srv.Client(), GOOS: "linux", GOARCH: "amd64"},
		Off:     func() bool { return f.off },
		Ready:   func() error { return f.notReady },
		Restart: func(tag string) { f.restarted <- tag },
		Log:     t.Logf,
	})
	return f
}

func (f *fixture) do(t *testing.T, method string) (int, State, string) {
	t.Helper()
	w := httptest.NewRecorder()
	f.Handler().ServeHTTP(w, httptest.NewRequest(method, "/api/update", nil))
	var st State
	if method == "GET" {
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, st, w.Body.String()
}

const works = "#!/bin/sh\necho rabbithole v1.2.0\n"

func TestTellsAboutANewerRelease(t *testing.T) {
	for _, tc := range []struct {
		version, latest string
		off             bool
		checks          int32
	}{
		{"v1.1.0", "v1.2.0", false, 1},
		{"v1.2.0", "", false, 1},
		{"v1.1.0", "", true, 0},
		{"dev", "", false, 0},
	} {
		f := setup(t, tc.version, works)
		f.off = tc.off
		for range 3 { // GitHub is asked once
			if _, st, _ := f.do(t, "GET"); st.Latest != tc.latest || st.Version != tc.version {
				t.Errorf("%+v: got %+v", tc, st)
			}
		}
		if n := f.checks.Load(); n != tc.checks {
			t.Errorf("%+v: %d checks", tc, n)
		}
	}
}

func TestInstallsAndRestarts(t *testing.T) {
	f := setup(t, "v1.1.0", works)
	if code, _, body := f.do(t, "POST"); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	select {
	case tag := <-f.restarted:
		if tag != "v1.2.0" {
			t.Fatalf("restarted as %s", tag)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("not restarted")
	}
	if b, _ := os.ReadFile(f.target); string(b) != works {
		t.Fatalf("target holds %q", b)
	}
	if _, st, _ := f.do(t, "GET"); st.Stage != restarting || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	// A second window presses the button as well.
	if code, _, _ := f.do(t, "POST"); code != http.StatusAccepted {
		t.Fatal(code)
	}
	f.Wait()
	if len(f.restarted) != 0 {
		t.Fatal("restarted twice")
	}
}

func TestGoesOnWhenTheUpdateFails(t *testing.T) {
	f := setup(t, "v1.1.0", "#!/bin/sh\nexit 3\n")
	f.do(t, "POST")
	f.Wait()
	if _, st, _ := f.do(t, "GET"); st.Stage != idle || !strings.Contains(st.Error, "does not start") {
		t.Fatalf("%+v", st)
	}
	if len(f.restarted) != 0 {
		t.Fatal("restarted")
	}
}

func TestRefusesWhenItCannotComeBack(t *testing.T) {
	f := setup(t, "v1.1.0", works)
	f.notReady = errors.New("another branch is checked out")
	if code, _, body := f.do(t, "POST"); code != http.StatusConflict || !strings.Contains(body, "another branch") {
		t.Fatalf("%d %s", code, body)
	}
	if b, _ := os.ReadFile(f.target); string(b) != "old" {
		t.Fatal("installed anyway")
	}
}

func (f *fixture) checkNow(t *testing.T) (int, State, string) {
	t.Helper()
	w := httptest.NewRecorder()
	f.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/update?check=now", nil))
	var st State
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, st, w.Body.String()
}

func TestChecksWhenAsked(t *testing.T) {
	f := setup(t, "v1.1.0", works)
	f.off = true // the person asks, so the setting that keeps quiet does not count
	f.do(t, "GET")
	for i := range 2 { // every press asks GitHub, not the answer of hours ago
		if code, st, body := f.checkNow(t); code != http.StatusOK || st.Latest != "v1.2.0" {
			t.Fatalf("%d %+v %s", code, st, body)
		}
		if n := f.checks.Load(); n != int32(i+1) {
			t.Fatalf("%d checks", n)
		}
	}
	f.c.Restart = nil // it cannot update itself here, but it can still tell
	if code, st, _ := f.checkNow(t); code != http.StatusOK || st.Latest != "v1.2.0" {
		t.Fatalf("%d %+v", code, st)
	}

	if code, st, _ := setup(t, "v1.2.0", works).checkNow(t); code != http.StatusOK || st.Latest != "" {
		t.Fatalf("up to date: %d %+v", code, st)
	}
	if code, _, body := setup(t, "dev", works).checkNow(t); code != http.StatusConflict || !strings.Contains(body, "built from source") {
		t.Fatalf("dev: %d %s", code, body)
	}
}

func TestTellsWhyItCouldNotCheck(t *testing.T) {
	f := setup(t, "v1.1.0", works)
	f.c.Updater.BaseURL = "http://127.0.0.1:1"
	if code, _, body := f.checkNow(t); code != http.StatusBadGateway || body == "" {
		t.Fatalf("%d %s", code, body)
	}
}
