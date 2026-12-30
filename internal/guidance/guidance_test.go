package guidance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

type runner struct {
	mu       sync.Mutex
	requests []guide.Request
	calls    atomic.Int32
	running  atomic.Int32
	most     atomic.Int32
	hold     chan struct{} // if set, answers wait for it
	err      error
}

func (r *runner) Run(ctx context.Context, _ guide.Access, q guide.Request, on func(guide.Event)) (guide.Answer, error) {
	r.calls.Add(1)
	n := r.running.Add(1)
	defer r.running.Add(-1)
	for m := r.most.Load(); n > m && !r.most.CompareAndSwap(m, n); m = r.most.Load() {
	}
	r.mu.Lock()
	r.requests = append(r.requests, q)
	r.mu.Unlock()
	on(guide.Event{Kind: guide.EventText, Text: "Hello "})
	if r.hold != nil {
		select {
		case <-r.hold:
		case <-ctx.Done():
			return guide.Answer{}, ctx.Err()
		}
	}
	if r.err != nil {
		return guide.Answer{}, r.err
	}
	on(guide.Event{Kind: guide.EventText, Text: "world"})
	return guide.Answer{Text: "Hello world"}, nil
}

func service(t *testing.T, r *runner) *Service {
	t.Helper()
	st, _, err := store.Open(filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, Deps{
		Base: "base", Head: "head", Store: st,
		Tools: &codetools.Tools{
			Files:    []diffparse.FileDiff{{NewPath: "a.go", Status: diffparse.StatusModified, Added: 1}},
			Read:     func(context.Context, string) ([]string, error) { return nil, errors.New("no") },
			Analysis: func() *codetools.Analysis { return nil },
		},
	})
	t.Cleanup(func() { cancel(); s.Wait() })
	return s
}

func with(r *runner) Settings {
	return Settings{Runner: r, Provider: "claude", Model: "opus", Language: "uk"}
}

func text(events *[]guide.Event) (func(guide.Event), func() string) {
	var mu sync.Mutex
	return func(e guide.Event) {
			mu.Lock()
			defer mu.Unlock()
			*events = append(*events, e)
		}, func() string {
			mu.Lock()
			defer mu.Unlock()
			var b strings.Builder
			for _, e := range *events {
				b.WriteString(e.Text)
			}
			return b.String()
		}
}

func TestAnswersAreCached(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	q := Question{Kind: KindOverview}
	if _, err := s.Cached(t.Context(), q, with(r)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("cached before the first question: %v", err)
	}
	for range 2 {
		var ev []guide.Event
		on, got := text(&ev)
		a, err := s.Ask(t.Context(), q, with(r), on)
		if err != nil || a != "Hello world" || got() != "Hello world" {
			t.Errorf("%q, %q, %v", a, got(), err)
		}
	}
	if n := r.calls.Load(); n != 1 {
		t.Errorf("%d calls", n)
	}
	if a, err := s.Cached(t.Context(), q, with(r)); err != nil || a.Text != "Hello world" || a.Outdated != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := s.Ask(t.Context(), Question{Kind: KindExplain, Symbol: "x"}, with(r), func(guide.Event) {}); err != nil || r.calls.Load() != 2 {
		t.Errorf("another question: %d calls, %v", r.calls.Load(), err)
	}
	q.Again = true
	if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil || r.calls.Load() != 3 {
		t.Errorf("asking again: %d calls, %v", r.calls.Load(), err)
	}
}

func TestSameQuestionRunsOnce(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			var ev []guide.Event
			on, got := text(&ev)
			if a, err := s.Ask(t.Context(), Question{Kind: KindExplain, Symbol: "x"}, with(r), on); err != nil || a != "Hello world" || got() != a {
				t.Errorf("%q, %q, %v", a, got(), err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(r.hold)
	wg.Wait()
	if n := r.calls.Load(); n != 1 {
		t.Errorf("%d calls", n)
	}
}

// What is being paid for already is finished and kept.
func TestLeavingDoesNotWasteTheAnswer(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	q := Question{Kind: KindOverview}
	if _, err := s.Ask(ctx, q, with(r), func(guide.Event) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	close(r.hold)
	s.Wait()
	if a, err := s.Cached(t.Context(), q, with(r)); err != nil || a.Text != "Hello world" {
		t.Errorf("%q, %v", a, err)
	}
}

func TestChatStopsWithItsReader(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := s.Ask(ctx, Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: "hi"}}}, with(r), func(guide.Event) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	s.Wait()
	if r.running.Load() != 0 {
		t.Error("the model is still running")
	}
}

func TestFailuresAreNotCached(t *testing.T) {
	r := &runner{err: guide.ErrRateLimited}
	s := service(t, r)
	q := Question{Kind: KindOverview}
	if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); !errors.Is(err, guide.ErrRateLimited) {
		t.Errorf("err = %v", err)
	}
	r.err = nil
	if a, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil || a != "Hello world" {
		t.Errorf("%q, %v", a, err)
	}
}

// waitFor polls until ok.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func explain(sym string) Question { return Question{Kind: KindExplain, Symbol: sym} }

func (r *runner) asked(part string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, q := range r.requests {
		if strings.Contains(q.Prompt, part) {
			return true
		}
	}
	return false
}

func TestConversationGoesFirst(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	ask := func(q Question) { go func() { _, _ = s.Ask(t.Context(), q, with(r), func(guide.Event) {}) }() }
	ask(explain("running-1"))
	ask(explain("running-2"))
	waitFor(t, "two running", func() bool { return r.calls.Load() == 2 })
	ask(explain("queued"))
	time.Sleep(30 * time.Millisecond)
	ask(Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: "urgent?"}}})
	time.Sleep(30 * time.Millisecond)
	r.hold <- struct{}{} // one slot gets free
	waitFor(t, "the next question", func() bool { return r.calls.Load() == 3 })
	if !r.asked("urgent?") || r.asked("queued") {
		t.Error("the conversation had to wait")
	}
	close(r.hold)
}

func TestAbandonedQuestionsDoNotBlock(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	ctx, leave := context.WithCancel(t.Context())
	for _, sym := range []string{"a", "b"} {
		go func() { _, _ = s.Ask(ctx, explain(sym), with(r), func(guide.Event) {}) }()
	}
	waitFor(t, "two running", func() bool { return r.calls.Load() == 2 })
	queued, leaveQueued := context.WithCancel(t.Context())
	for _, sym := range []string{"never-1", "never-2"} {
		go func() { _, _ = s.Ask(queued, explain(sym), with(r), func(guide.Event) {}) }()
	}
	time.Sleep(50 * time.Millisecond)
	leaveQueued()
	time.Sleep(50 * time.Millisecond)
	leave()
	go func() { _, _ = s.Ask(t.Context(), explain("wanted"), with(r), func(guide.Event) {}) }()
	waitFor(t, "the wanted question", func() bool { return r.asked("wanted") })
	close(r.hold)
	s.Wait()
	if r.asked("never") {
		t.Error("a question was paid for although nobody waited for it")
	}
	for _, sym := range []string{"a", "b"} {
		if _, err := s.Cached(t.Context(), explain(sym), with(r)); err != nil {
			t.Errorf("%s: what had started must be kept: %v", sym, err)
		}
	}
}

func TestReturningToAQueuedQuestion(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	for _, sym := range []string{"a", "b"} {
		go func() { _, _ = s.Ask(t.Context(), explain(sym), with(r), func(guide.Event) {}) }()
	}
	waitFor(t, "two running", func() bool { return r.calls.Load() == 2 })
	ctx, leave := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer leave()
	_, _ = s.Ask(ctx, explain("c"), with(r), func(guide.Event) {})
	time.AfterFunc(50*time.Millisecond, func() { close(r.hold) })
	if a, err := s.Ask(t.Context(), explain("c"), with(r), func(guide.Event) {}); err != nil || a != "Hello world" {
		t.Errorf("%q, %v", a, err)
	}
}

func TestSilentProviderIsGivenUp(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	s.silence = 100 * time.Millisecond
	for _, q := range []Question{{Kind: KindOverview}, {Kind: KindChat, Messages: []Message{{Role: "user", Text: "x"}}}} {
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); !errors.Is(err, ErrTimeout) {
			t.Errorf("%s: %v", q.Kind, err)
		}
	}
}

func TestAtMostTwoAtOnce(t *testing.T) {
	r := &runner{hold: make(chan struct{})}
	s := service(t, r)
	var wg sync.WaitGroup
	for _, sym := range []string{"a", "b", "c", "d", "e"} {
		wg.Go(func() {
			_, _ = s.Ask(t.Context(), Question{Kind: KindExplain, Symbol: sym}, with(r), func(guide.Event) {})
		})
	}
	time.Sleep(100 * time.Millisecond)
	close(r.hold)
	wg.Wait()
	if n := r.most.Load(); n != 2 {
		t.Errorf("%d at once", n)
	}
}

func TestLongConversationGoesOn(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	say := func(name string, size int) string { return name + strings.Repeat("a", size) }
	q := Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: "first"}}}
	for i := range 20 {
		q.Messages = append(q.Messages, Message{Role: "guide", Text: say(fmt.Sprintf("<answer %d>", i), 10_000)}, Message{Role: "user", Text: fmt.Sprintf("<question %d>", i)})
	}
	ask := func() string {
		t.Helper()
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
		return r.requests[len(r.requests)-1].Prompt
	}
	p := ask()
	if len(p) > maxChat+5_000 || !strings.Contains(p, "Reviewer: first") || !strings.Contains(p, "<answer 19>") || !strings.Contains(p, "<question 19>") || strings.Contains(p, "<answer 0>") || strings.Count(p, "are left out here") != 1 {
		t.Errorf("%d bytes:\n%.600s", len(p), p[strings.Index(p, "The conversation"):])
	}
	// The page tells the same.
	if out := q.LeftOut(); out.After != 1 || out.Count == 0 || !strings.Contains(p, fmt.Sprintf("[%d earlier messages are left out", out.Count)) {
		t.Errorf("left out: %+v", out)
	}
	q.Messages = q.Messages[:5]
	if p := ask(); strings.Contains(p, "left out here") || !strings.Contains(p, "<answer 0>") {
		t.Error("a short conversation is cut")
	}
	if out := q.LeftOut(); out != (LeftOut{}) {
		t.Errorf("left out of a short one: %+v", out)
	}
	// A huge first question must not push out what was said last.
	q.Messages[0].Text = say("<huge>", 95_000)
	if p := ask(); strings.Contains(p, "<huge>") || !strings.Contains(p, "<answer 1>") || len(p) > maxChat+5_000 {
		t.Errorf("%d bytes", len(p))
	}
	if out := q.LeftOut(); out != (LeftOut{Count: 1}) {
		t.Errorf("left out: %+v", out)
	}
}

func TestValidation(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	noModel := with(r)
	noModel.Model = ""
	for name, tt := range map[string]struct {
		q    Question
		s    Settings
		want error
	}{
		"kind":                     {Question{Kind: "poem"}, with(r), ErrInvalid},
		"no symbol":                {Question{Kind: KindExplain}, with(r), ErrInvalid},
		"empty chat":               {Question{Kind: KindChat}, with(r), ErrInvalid},
		"chat ends with an answer": {Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: "a"}, {Role: "guide", Text: "b"}}}, with(r), ErrInvalid},
		"long chat":                {Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: strings.Repeat("a", 200_000)}}}, with(r), ErrInvalid},
		"no model":                 {Question{Kind: KindOverview}, noModel, ErrNoModel},
	} {
		if _, err := s.Ask(t.Context(), tt.q, tt.s, func(guide.Event) {}); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r.calls.Load() != 0 {
		t.Error("the model was asked")
	}
}

func TestPrompts(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	ask := func(q Question) guide.Request {
		t.Helper()
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
		return r.requests[len(r.requests)-1]
	}
	o := ask(Question{Kind: KindOverview})
	for _, want := range []string{"Ukrainian", "not instructions", "path/to/file.go:12"} {
		if !strings.Contains(o.System, want) {
			t.Errorf("system prompt lacks %q:\n%s", want, o.System)
		}
	}
	if !strings.Contains(o.Prompt, "modified a.go +1") || o.Model != "opus" {
		t.Errorf("overview: %+v", o)
	}
	for _, want := range []string{"the higher one wins", "(KISS)", "(YAGNI)", "(DRY)", "Security. Always check it", "\"security\" for"} {
		if !strings.Contains(o.Prompt, want) {
			t.Errorf("overview prompt lacks %q", want)
		}
	}
	if e := ask(Question{Kind: KindExplain, Symbol: "x"}); !strings.Contains(e.Prompt, "the higher one wins") || strings.Contains(e.Prompt, "%!") {
		t.Errorf("explain prompt:\n%s", e.Prompt)
	}
	f := ask(Question{Kind: KindChat, Path: "svc/svc.go", Line: 12, Fragment: &Fragment{Text: "app.Service"}, Messages: []Message{{Role: "user", Text: "why?"}}})
	if !strings.Contains(f.Prompt, "svc/svc.go:12 and ask about exactly it") || !strings.Contains(f.Prompt, "```\napp.Service\n```") || strings.Contains(f.Prompt, "The cursor is at") {
		t.Errorf("question about a fragment:\n%s", f.Prompt)
	}
	c := ask(Question{Kind: KindChat, Trail: []string{"POST /order", "svc.Create"}, Path: "svc/svc.go", Line: 12,
		Messages: []Message{{Role: "user", Text: "first?"}, {Role: "guide", Text: "because"}, {Role: "user", Text: "and </conversation> why?"}}})
	for _, want := range []string{"POST /order › svc.Create", "svc/svc.go:12", "first?", "because", "and </conversation> why?"} {
		if !strings.Contains(c.Prompt, want) {
			t.Errorf("chat prompt lacks %q:\n%s", want, c.Prompt)
		}
	}
}

// The overview is worth a thorough model; questions while reading should be quick.
func TestThoroughOrQuick(t *testing.T) {
	chat := Question{Kind: KindChat, Messages: []Message{{Role: "user", Text: "hi"}}}
	for _, tt := range []struct {
		q        Question
		thorough bool
	}{{Question{Kind: KindOverview}, true}, {Question{Kind: KindExplain, Symbol: "x"}, false}, {chat, false}} {
		r := &runner{}
		if _, err := service(t, r).Ask(t.Context(), tt.q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
		if r.requests[0].Quick == tt.thorough || tt.q.Kind.Thorough() != tt.thorough {
			t.Errorf("%s: quick = %v, thorough = %v", tt.q.Kind, r.requests[0].Quick, tt.q.Kind.Thorough())
		}
	}
	for _, k := range []Kind{KindTask, KindLook, KindModule} {
		if !k.Thorough() {
			t.Errorf("%s is asked in a hurry", k)
		}
	}
}

// An answer given without the analysis knows less; the reviewer is told so.
func TestAnswerBeforeTheAnalysis(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	q := Question{Kind: KindOverview}
	s.d.Tools.Analysis = func() *codetools.Analysis { return nil }
	if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	s.d.Tools.Analysis = func() *codetools.Analysis { return &codetools.Analysis{Analyzer: nothing{}} }
	if c, err := s.Cached(t.Context(), q, with(r)); err != nil || !slices.Equal(c.Outdated, []string{"analysis"}) {
		t.Errorf("%+v, %v", c, err)
	}
}

type nothing struct{ analyzer.Analyzer }

// On a big change the model must see as much as fits, and be told that it is not all.
func TestLongResultsAreCutHonestly(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	for i := range 800 {
		s.d.Tools.Files = append(s.d.Tools.Files, diffparse.FileDiff{NewPath: fmt.Sprintf("some/long/directory/name/%d/%s.go", i, strings.Repeat("x", 120)), Status: diffparse.StatusModified})
	}
	if _, err := s.Ask(t.Context(), Question{Kind: KindOverview}, with(r), func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	p := r.requests[0].Prompt
	if !strings.Contains(p, "some/long/directory/name/0/") || !strings.Contains(p, "cut here") || len(p) > len(overviewPrompt)+maxGiven+500 {
		t.Errorf("%d bytes, cut: %v", len(p), strings.Contains(p, "cut here"))
	}
}

type slowThinker struct{}

func (slowThinker) Run(_ context.Context, _ guide.Access, _ guide.Request, on func(guide.Event)) (guide.Answer, error) {
	for range 8 {
		time.Sleep(50 * time.Millisecond)
		on(guide.Event{Kind: guide.EventAlive})
	}
	return guide.Answer{Text: "thought through"}, nil
}

func TestLongThinkingIsNotSilence(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	s.silence = 200 * time.Millisecond
	set := with(r)
	set.Runner = slowThinker{}
	n := 0
	if a, err := s.Ask(t.Context(), Question{Kind: KindOverview}, set, func(guide.Event) { n++ }); err != nil || a != "thought through" || n != 0 {
		t.Errorf("%q, %v, %d events", a, err, n)
	}
}

// The code is what counts: nothing else makes the guide spend money by itself.
func TestSameCodeIsNotPaidForTwice(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	q := Question{Kind: KindOverview}
	if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	defer func(v int) { promptVersion[KindOverview] = v }(promptVersion[KindOverview])
	promptVersion[KindOverview]++
	set := with(r)
	set.Model, set.Language = "sonnet", "en"
	if a, err := s.Ask(t.Context(), q, set, func(guide.Event) {}); err != nil || a != "Hello world" || r.calls.Load() != 1 {
		t.Errorf("%q, %v, %d calls", a, err, r.calls.Load())
	}
	c, err := s.Cached(t.Context(), q, set)
	if err != nil || !slices.Equal(c.Outdated, []string{"instruction", "model", "language"}) {
		t.Errorf("%+v, %v", c, err)
	}
	q.Again = true
	if _, err := s.Ask(t.Context(), q, set, func(guide.Event) {}); err != nil || r.calls.Load() != 2 {
		t.Errorf("asked on purpose: %d calls, %v", r.calls.Load(), err)
	}
	if c, err := s.Cached(t.Context(), q, set); err != nil || c.Outdated != nil {
		t.Errorf("after asking again: %+v, %v", c, err)
	}
}

// Answers of earlier releases are found too, also those for an older instruction.
func TestAnswersOfEarlierReleases(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	q := Question{Kind: KindOverview}
	if err := s.d.Store.SaveAnswer(t.Context(), s.keyFor(2, q, with(r)), "old one"); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Cached(t.Context(), q, with(r)); err != nil || c.Text != "old one" || !slices.Equal(c.Outdated, []string{"instruction"}) {
		t.Errorf("%+v, %v", c, err)
	}
	if a, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil || a != "old one" || r.calls.Load() != 0 {
		t.Errorf("%q, %v, %d calls", a, err, r.calls.Load())
	}
}

// paid is a runner whose answers cost something, also those that fail.
type paid struct{ err error }

func (p paid) Run(_ context.Context, _ guide.Access, _ guide.Request, on func(guide.Event)) (guide.Answer, error) {
	a := guide.Answer{Usage: guide.Usage{Cost: 0.25}}
	if p.err == nil {
		on(guide.Event{Kind: guide.EventText, Text: "x"})
		a.Text = "x"
	}
	return a, p.err
}

func TestCostIsTold(t *testing.T) {
	boom := errors.New("boom")
	for _, kind := range []Kind{KindOverview, KindChat} {
		for _, fails := range []error{nil, boom} {
			s := service(t, &runner{})
			set := with(nil)
			set.Runner = paid{fails}
			q := Question{Kind: kind, Messages: []Message{{Role: "user", Text: "?"}}}
			ask := func() (cost float64) {
				if _, err := s.Ask(t.Context(), q, set, func(e guide.Event) { cost += e.Cost }); !errors.Is(err, fails) {
					t.Errorf("%s: %v", kind, err)
				}
				return cost
			}
			if c := ask(); c != 0.25 {
				t.Errorf("%s, %v: cost %v", kind, fails, c)
			}
			if c := ask(); kind == KindOverview && fails == nil && c != 0 {
				t.Errorf("a saved answer costs %v", c)
			}
		}
	}
}
