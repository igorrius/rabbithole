// Package upgrade tells the page of a running review that a newer release exists,
// installs it on request and has rabbithole started again.
package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/selfupdate"
)

const (
	// The page asks often, GitHub is asked seldom.
	checkEvery   = 6 * time.Hour
	checkAgain   = 30 * time.Minute // after a failure, such as no network
	checkTimeout = 15 * time.Second
)

// Config of a Service.
type Config struct {
	// Version that is running; one that was built from source is never replaced.
	Version string
	Updater selfupdate.Updater
	// Target is the binary to replace.
	Target string
	// Off tells whether the user does not want to be told about releases.
	Off func() bool
	// Ready returns why rabbithole cannot be started again as it is now, or nil.
	Ready func() error
	// Restart is called once, when the new version is installed. Nil means that the
	// system cannot do it: nothing is offered then.
	Restart func(tag string)
	// Log tells the person at the console.
	Log func(format string, args ...any)
}

// Stages of an upgrade.
const (
	idle       = ""
	installing = "installing"
	restarting = "restarting"
)

// State is what the page is told.
type State struct {
	Version string `json:"version"` // that is running
	Latest  string `json:"latest"`  // a newer release, or ""
	Stage   string `json:"stage"`
	Percent int    `json:"percent"` // of the download, 0 if unknown
	Error   string `json:"error,omitempty"`
}

// Service answers at /api/update.
type Service struct {
	c   Config
	ctx context.Context
	wg  sync.WaitGroup

	checking sync.Mutex
	checkAt  time.Time // guarded by checking

	mu    sync.Mutex
	state State
}

// New returns a service; cancelling ctx stops an installation.
func New(ctx context.Context, c Config) *Service {
	return &Service{c: c, ctx: ctx, state: State{Version: c.Version}}
}

// Wait returns when nothing is being installed any more.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) get() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Service) set(change func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.state)
}

func (s *Service) enabled() bool {
	return s.c.Restart != nil && strings.HasPrefix(s.c.Version, "v")
}

// check looks for a newer release, if it is time to.
func (s *Service) check() {
	s.checking.Lock()
	defer s.checking.Unlock()
	if time.Now().Before(s.checkAt) || s.get().Stage != idle || s.c.Off() {
		return
	}
	s.checkAt = time.Now().Add(checkAgain)
	ctx, cancel := context.WithTimeout(s.ctx, checkTimeout)
	defer cancel()
	latest, err := s.newer(ctx)
	if err != nil {
		return // not worth a message: the user has not asked
	}
	s.checkAt = time.Now().Add(checkEvery)
	s.set(func(st *State) { st.Latest = latest })
}

// checkNow asks at once, because the person has asked: it does not wait for the time
// of the next check and does not keep quiet when releases are turned off.
func (s *Service) checkNow() error {
	if !strings.HasPrefix(s.c.Version, "v") {
		return errFromSource
	}
	s.checking.Lock()
	defer s.checking.Unlock()
	if s.get().Stage != idle {
		return nil // it is being installed, the state tells
	}
	ctx, cancel := context.WithTimeout(s.ctx, checkTimeout)
	defer cancel()
	latest, err := s.newer(ctx)
	if err != nil {
		return err
	}
	s.checkAt = time.Now().Add(checkEvery)
	s.set(func(st *State) { st.Latest, st.Error = latest, "" })
	return nil
}

var errFromSource = errors.New("this rabbithole is built from source: it has no releases to compare with")

// newer returns the latest release, or "" if it is not newer than this one.
func (s *Service) newer(ctx context.Context) (string, error) {
	latest, err := s.c.Updater.Latest(ctx)
	if err != nil {
		return "", err
	}
	if ok, err := selfupdate.Newer(latest, s.c.Version); err != nil || !ok {
		return "", err
	}
	return latest, nil
}

var errBusy = errors.New("the update is already running")

// start begins an upgrade and returns at once.
func (s *Service) start() error {
	if err := s.c.Ready(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Stage != idle {
		return errBusy
	}
	s.state.Stage, s.state.Percent, s.state.Error = installing, 0, ""
	s.wg.Go(func() {
		tag, err := s.install()
		if err != nil {
			s.c.Log("The update failed, %s goes on: %v", s.c.Version, err)
			s.set(func(st *State) { st.Stage, st.Error = idle, err.Error() })
			return
		}
		s.set(func(st *State) { st.Stage = restarting })
		s.c.Restart(tag)
	})
	return nil
}

func (s *Service) install() (string, error) {
	tag, err := s.newer(s.ctx)
	if err != nil {
		return "", err
	}
	if tag == "" {
		return "", fmt.Errorf("rabbithole %s is up to date", s.c.Version)
	}
	s.c.Log("Updating rabbithole %s → %s", s.c.Version, tag)
	u := s.c.Updater
	u.Report = func(stage selfupdate.Stage, done, total int64) {
		if stage == selfupdate.Downloading && total > 0 {
			s.set(func(st *State) { st.Percent = int(done * 100 / total) })
		}
	}
	if err := u.Install(s.ctx, tag, s.c.Target); err != nil {
		return "", err
	}
	// This process gives way to the new one, so it had better start.
	ctx, cancel := context.WithTimeout(s.ctx, checkTimeout)
	defer cancel()
	if out, err := exec.CommandContext(ctx, s.c.Target, "--version").Output(); err != nil || !strings.Contains(string(out), tag) {
		return "", fmt.Errorf("%s is installed but does not start here: %q, %v", tag, strings.TrimSpace(string(out)), err)
	}
	return tag, nil
}

// Handler serves GET (the State; with ?check=now it asks for a newer release first) and POST (install and start again). It does not
// check who asks.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("check") == "now" {
			if err := s.checkNow(); errors.Is(err, errFromSource) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			} else if err != nil {
				http.Error(w, fmt.Sprintf("could not ask GitHub: %v", err), http.StatusBadGateway)
				return
			}
		} else if s.enabled() {
			s.check()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s.get())
	})
	mux.HandleFunc("POST /api/update", func(w http.ResponseWriter, _ *http.Request) {
		if !s.enabled() {
			http.Error(w, "this rabbithole cannot update itself while it runs; use `rabbithole update`", http.StatusConflict)
			return
		}
		if err := s.start(); err != nil && !errors.Is(err, errBusy) { // another window was faster
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}
