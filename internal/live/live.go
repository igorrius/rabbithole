// Package live keeps a review up to date with its repository. When its commits or
// uncommitted files change, the new version is prepared next to the one on the
// screen; the reviewer decides when to switch.
package live

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/gitx"
)

// Review is one version of the review: it never changes.
type Review interface {
	Handler() http.Handler
	// Start begins the background work; cancelling ctx ends it.
	Start(ctx context.Context)
	// Prepared returns when the review can be shown without waiting.
	Prepared(ctx context.Context)
	// Wait returns when the background work has stopped.
	Wait()
}

// Config of a Host.
type Config struct {
	Git   *gitx.Runner
	Token string
	// Fetch allows asking the remotes of the range for new commits.
	Fetch bool
	// Pull gets new commits that a fetch of the remotes does not bring, such as those
	// of a merge request; it may be nil.
	Pull func(context.Context) error
	// Open makes the review of a range as it is now.
	Open func(gitx.Resolved) (Review, error)
	// Log tells the person at the console.
	Log func(format string, args ...any)

	// Every is how often local refs are looked at, FetchEvery the remotes;
	// 0 means the default.
	Every, FetchEvery time.Duration
}

const (
	defaultEvery      = 3 * time.Second
	defaultFetchEvery = time.Minute
	maxFetchEvery     = 15 * time.Minute // after failures
	maxSubjects       = 5
)

type version struct {
	review Review
	res    gitx.Resolved
	stop   context.CancelFunc
}

func (v *version) end() {
	v.stop()
	v.review.Wait()
}

// News is what the page is told about new commits.
type News struct {
	Head string `json:"head"` // of the review that is served
	// Next is nil if there is nothing new.
	Next *Next `json:"next"`
}

// Next is the version to switch to.
type Next struct {
	Head string `json:"head"`
	// Commits are the subjects of the first new commits, Total their number. It is
	// 0 if commits were only removed or the base has moved.
	Commits []string `json:"commits"`
	Total   int      `json:"total"`
	// Files: no commit is new, but files that are not committed have changed.
	Files bool `json:"files"`
	Ready bool `json:"ready"`
}

// Host serves the current version of a review and prepares the next one.
type Host struct {
	c      Config
	ctx    context.Context
	branch string // HEAD was on at the start
	wg     sync.WaitGroup

	// Of the working copy, for reviews that show it: how it was when it was looked at
	// the last time, and when it was read. Only follow uses them.
	seen, read string

	reopening sync.Mutex

	mu   sync.Mutex
	cur  *version
	next *version
	news *Next
}

// New opens the first version. Cancelling ctx stops everything.
func New(ctx context.Context, res gitx.Resolved, c Config) (*Host, error) {
	if c.Every == 0 {
		c.Every = defaultEvery
	}
	if c.FetchEvery == 0 {
		c.FetchEvery = defaultFetchEvery
	}
	h := &Host{c: c, ctx: ctx, branch: c.Git.Branch(ctx)}
	v, err := h.open(res)
	if err != nil {
		return nil, err
	}
	h.cur = v
	return h, nil
}

func (h *Host) open(res gitx.Resolved) (*version, error) {
	r, err := h.c.Open(res)
	if err != nil {
		return nil, err
	}
	return &version{review: r, res: res, stop: func() {}}, nil
}

func (h *Host) start(v *version) {
	ctx, cancel := context.WithCancel(h.ctx)
	v.stop = cancel
	v.review.Start(ctx)
}

// Start begins the work of the first version and follows the repository.
func (h *Host) Start() {
	h.start(h.cur)
	h.wg.Go(h.follow)
}

// Wait returns when everything has stopped. Cancel the context of New first.
func (h *Host) Wait() {
	h.wg.Wait()
	h.mu.Lock()
	cur, next := h.cur, h.next
	h.mu.Unlock()
	cur.end()
	if next != nil {
		next.end()
	}
}

func (h *Host) follow() {
	look := time.NewTicker(h.c.Every)
	defer look.Stop()
	var remotes []string
	if h.c.Fetch {
		remotes = h.c.Git.RemotesOf(h.ctx, h.cur.res.BaseRef, h.cur.res.HeadRef)
	}
	pause := h.c.FetchEvery
	fetchAt := time.Now().Add(pause)
	var rest time.Time
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-look.C:
		}
		if (len(remotes) > 0 || h.pulls()) && time.Now().After(fetchAt) {
			pause = h.fetch(remotes, pause)
			fetchAt = time.Now().Add(pause)
		}
		if start := time.Now(); start.After(rest) {
			h.look()
			// In a huge working copy git takes long to look at it, and is not to be busy all the time.
			rest = time.Now().Add(4 * time.Since(start))
		}
	}
}

func (h *Host) pulls() bool { return h.c.Fetch && h.c.Pull != nil }

// fetch asks the remotes and returns when to do it again: later after failures,
// such as no network.
func (h *Host) fetch(remotes []string, pause time.Duration) time.Duration {
	for _, r := range remotes {
		ctx, cancel := context.WithTimeout(h.ctx, time.Minute)
		err := h.c.Git.Fetch(ctx, r)
		cancel()
		if err != nil {
			return min(2*pause, maxFetchEvery)
		}
	}
	if h.pulls() {
		ctx, cancel := context.WithTimeout(h.ctx, time.Minute)
		defer cancel()
		if err := h.c.Pull(ctx); err != nil {
			return min(2*pause, maxFetchEvery)
		}
	}
	return h.c.FetchEvery
}

// look compares the refs with what is served or prepared already.
func (h *Host) look() {
	h.mu.Lock()
	was := h.cur.res
	if h.next != nil {
		was = h.next.res
	}
	h.mu.Unlock()
	if was.HeadRef == "HEAD" && h.c.Git.Branch(h.ctx) != h.branch {
		return // another branch was checked out: that is not this review
	}
	heads, err := h.c.Git.Heads(h.ctx, was.BaseRev(), was.HeadRef)
	if err != nil {
		return // a missing ref may come back, for example during a rebase
	}
	news := heads[0] != was.BaseSHA || heads[1] != was.Commit
	if was.Uncommitted {
		state, err := h.c.Git.WorktreeState(h.ctx)
		if err != nil {
			return
		}
		if state != h.seen {
			h.seen = state
			return // somebody is writing: wait until nothing changes between two looks
		}
		if !news && state == h.read {
			return
		}
	} else if !news {
		return
	}
	res, err := gitx.Resolve(h.ctx, h.c.Git, was.Range(), false, nil)
	if err != nil || res.Unread {
		return // tried again at the next look: a file may have gone meanwhile
	}
	h.read = h.seen
	res.About = was.About
	h.prepare(res)
}

// SameBranch returns an error if the review is of HEAD and another branch was checked
// out since: started again, rabbithole would show that one.
func (h *Host) SameBranch() error {
	h.mu.Lock()
	ref := h.cur.res.HeadRef
	h.mu.Unlock()
	if ref == "HEAD" && h.c.Git.Branch(h.ctx) != h.branch {
		was := cmp.Or(strings.TrimPrefix(h.branch, "refs/heads/"), "the reviewed commit")
		return fmt.Errorf("another branch is checked out now: go back to %s, then update", was)
	}
	return nil
}

func same(a, b gitx.Resolved) bool { return a.HeadSHA == b.HeadSHA && a.MergeBaseSHA == b.MergeBaseSHA }

// prepare replaces the next version.
func (h *Host) prepare(res gitx.Resolved) {
	h.mu.Lock()
	old, cur := h.next, h.cur
	if same(res, cur.res) || (old != nil && same(res, old.res)) {
		// Only the base branch has moved, or it has come back to what is served.
		if same(res, cur.res) {
			cur.res, h.next, h.news = res, nil, nil
		} else {
			old.res, old = res, nil
		}
		h.mu.Unlock()
		if old != nil {
			old.end()
		}
		return
	}
	h.next, h.news = nil, nil
	h.mu.Unlock()
	if old != nil {
		old.end()
	}

	v, err := h.open(res)
	if err != nil {
		h.c.Log("The new version could not be read: %v", err)
		h.mu.Lock()
		h.cur.res.BaseSHA = res.BaseSHA // do not try the same again and again
		h.mu.Unlock()
		return
	}
	subjects, total, _ := h.c.Git.Subjects(h.ctx, cur.res.Commit, res.Commit, maxSubjects)
	if subjects == nil {
		subjects = []string{}
	}
	h.start(v)
	h.mu.Lock()
	h.next, h.news = v, &Next{Head: res.HeadSHA, Commits: subjects, Total: total, Files: cur.res.Commit == res.Commit}
	h.mu.Unlock()
	name := res.HeadSHA[:7]
	if res.HasUncommitted() {
		name = "the version with uncommitted changes"
	}
	if cur.res.Commit == res.Commit {
		h.c.Log("Files have changed: preparing %s", name)
	} else {
		h.c.Log("New commits in %s: preparing %s", res.HeadName(), name)
	}
	h.wg.Go(func() {
		v.review.Prepared(h.ctx)
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.next != v || h.ctx.Err() != nil {
			return
		}
		ready := *h.news
		ready.Ready = true
		h.news = &ready
		h.c.Log("The new version is ready: switch to it in the browser")
	})
}

// News tells what is served and what is waiting.
func (h *Host) News() News {
	h.mu.Lock()
	defer h.mu.Unlock()
	return News{Head: h.cur.res.HeadSHA, Next: h.news}
}

// Switch serves the version with the given head, if it is ready.
func (h *Host) Switch(head string) bool {
	h.mu.Lock()
	if h.news == nil || !h.news.Ready || h.news.Head != head {
		ok := h.cur.res.HeadSHA == head // another window was faster
		h.mu.Unlock()
		return ok
	}
	old := h.cur
	h.cur, h.next, h.news = h.next, nil, nil
	h.mu.Unlock()
	h.wg.Go(old.end)
	return true
}

// Reopen prepares the served commit again, for example with other settings, and
// serves the result. The old version stays in use until then.
func (h *Host) Reopen(ctx context.Context) error {
	h.reopening.Lock()
	defer h.reopening.Unlock()
	h.mu.Lock()
	res := h.cur.res
	h.mu.Unlock()
	v, err := h.open(res)
	if err != nil {
		return err
	}
	h.start(v)
	v.review.Prepared(ctx)
	if err := cmp.Or(ctx.Err(), h.ctx.Err()); err != nil {
		v.end()
		return err
	}
	h.mu.Lock()
	old, next := h.cur, h.next
	if old.res.HeadSHA != res.HeadSHA { // switched to new commits meanwhile
		h.mu.Unlock()
		v.end()
		return errMoved
	}
	// New commits were being prepared with the old settings: they are found again.
	h.cur, h.next, h.news = v, nil, nil
	h.mu.Unlock()
	h.wg.Go(old.end)
	if next != nil {
		h.wg.Go(next.end)
	}
	return nil
}

var errMoved = errors.New("a newer version was opened meanwhile")

func (h *Host) current() Review {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur.review
}

// Handler serves the current version, and the news at /api/news.
func (h *Host) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.current().Handler().ServeHTTP(w, r) }))
	mux.Handle("GET /api/news", h.private(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(h.News())
	}))
	mux.Handle("POST /api/reopen", h.private(func(w http.ResponseWriter, r *http.Request) {
		if err := h.Reopen(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.Handle("POST /api/news", h.private(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Head string `json:"head"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if !h.Switch(in.Head) {
			http.Error(w, "this version is not ready any more", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	return mux
}

func (h *Host) private(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Rabbithole-Token")), []byte(h.c.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	})
}
