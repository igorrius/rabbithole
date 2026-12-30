// Package guidance asks the AI guide about a review: it builds the questions,
// shares and caches the answers, and limits how much runs at once.
package guidance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/looks"
	"github.com/igorrius/rabbithole/internal/store"
)

// maxChat is how many bytes of a conversation a provider gets. The middle of a
// longer one is left out, so that it can go on.
const maxChat = 100_000

// A provider that stays silent or never ends must not block the guide.
const (
	silenceLimit = 3 * time.Minute
	answerLimit  = 15 * time.Minute
)

// Kind of a question.
type Kind string

const (
	KindOverview Kind = "overview" // what the change does and why
	KindExplain  Kind = "explain"  // one declaration
	KindChat     Kind = "chat"     // anything, in a conversation
	KindTask     Kind = "task"     // whether the change does what the task asks for
	KindLook     Kind = "look"     // the change, for one subject
	KindModule   Kind = "module"   // write an entry point module, in a conversation
	KindRule     Kind = "rule"     // write a rule of the team, in a conversation
)

var (
	ErrInvalid = errors.New("invalid question")
	ErrNoModel = errors.New("no model is chosen")
	ErrTimeout = errors.New("the guide did not answer in time")
)

// Message of a conversation.
type Message struct {
	Role string `json:"role"` // "user" | "guide"
	Text string `json:"text"`
}

// Fragment is a piece of code a question is about.
type Fragment struct {
	Text   string `json:"text"`
	Symbol string `json:"symbol"` // what the name in it stands for, if known
}

// Question to the guide.
type Question struct {
	Kind   Kind     `json:"kind"`
	Symbol string   `json:"symbol"` // what to explain, or where the reviewer is
	Trail  []string `json:"trail"`  // how the reviewer got here, from the entry point
	Path   string   `json:"path"`   // the open file
	Line   int      `json:"line"`   // of the cursor
	// Fragment is the piece of code the question is about, at Path and Line.
	Fragment *Fragment `json:"fragment"`
	Messages []Message `json:"messages"` // the conversation, the new question last
	Look     string    `json:"look"`     // the subject of a look
	Module   string    `json:"module"`   // the entry point module or the rule to change, or ""
	Again    bool      `json:"again"`    // ignore the cached answer
}

// Thorough reports whether a question is worth a thorough model: one about the
// change as a whole. Others are asked while reading and should be answered soon.
func (k Kind) Thorough() bool {
	return k == KindOverview || k == KindTask || k == KindLook || k.writes()
}

// writes reports whether the answer is a program, made in a conversation.
func (k Kind) writes() bool { return k == KindModule || k == KindRule }

// Settings say who answers a question and how.
type Settings struct {
	Runner   guide.Runner
	Access   guide.Access
	Provider string
	// ProviderName is for people.
	ProviderName string
	Model        string
	Language     string // BCP 47 tag
}

// Deps of a Service.
type Deps struct {
	Review     store.ReviewKey
	Base, Head string // commits of the review
	Store      *store.Store
	Tools      *codetools.Tools
	// Delta returns what has changed from an earlier head commit to this one; nil
	// means that every commit is explained anew.
	Delta func(ctx context.Context, from string) ([]diffparse.FileDiff, error)
	// Task returns what the change was supposed to do, or "".
	Task func(ctx context.Context) string
	// Looks returns the subjects the change can be looked at for.
	Looks func(ctx context.Context) []looks.Look
	// Grant opens the tools to a provider for one question; nil means no tools.
	// Questions about modules get the tools for writing them.
	Grant func(Kind) (*guide.ToolServer, func())
	// Modules tells what a writer of modules has to know: how they work, and the
	// code of the one to change, if it is given.
	Modules func(ctx context.Context, id string) string
	// Rules does the same for rules.
	Rules func(ctx context.Context, id string) string
}

// Service answers questions about one review.
type Service struct {
	ctx   context.Context // ends with the program
	d     Deps
	queue queue
	wg    sync.WaitGroup
	// silence is silenceLimit, shorter in tests.
	silence time.Duration

	translating sync.Mutex

	mu      sync.Mutex
	flights map[string]*flight
}

// New returns a service; cancelling ctx stops everything that is running.
func New(ctx context.Context, d Deps) *Service {
	return &Service{ctx: ctx, d: d, silence: silenceLimit, flights: map[string]*flight{}}
}

// Wait returns when no question is running any more.
func (s *Service) Wait() { s.wg.Wait() }

// flight is a running question with everybody who waits for it.
type flight struct {
	followers atomic.Int32 // changed under Service.mu
	started   bool         // guarded by Service.mu
	cancel    context.CancelFunc

	mu      sync.Mutex
	events  []guide.Event
	changed chan struct{} // closed and replaced on every event
	done    bool
	answer  string
	err     error
}

func (f *flight) update(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
	close(f.changed)
	f.changed = make(chan struct{})
}

// follow reports all events, earlier ones included, until the answer is there.
func (f *flight) follow(ctx context.Context, on func(guide.Event)) (string, error) {
	for seen := 0; ; {
		f.mu.Lock()
		events, changed, done, answer, err := f.events[seen:], f.changed, f.done, f.answer, f.err
		f.mu.Unlock()
		for _, e := range events {
			on(e)
		}
		seen += len(events)
		if done {
			return answer, err
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// Ask answers a question. Events arrive on the caller's goroutine. Overviews and
// explanations are finished and cached even if the caller leaves; a chat stops.
func (s *Service) Ask(ctx context.Context, q Question, set Settings, on func(guide.Event)) (string, error) {
	q, err := s.resolve(ctx, q)
	if err != nil {
		return "", err
	}
	if set.Model == "" {
		return "", ErrNoModel
	}
	if q.Kind.Thorough() && !q.Kind.writes() && len(s.d.Tools.Files) == 0 {
		return "", fmt.Errorf("%w: nothing has changed in this review", ErrInvalid)
	}
	if q.Kind == KindChat || q.Kind.writes() {
		t := &ticket{urgent: true, watched: func() bool { return true }}
		if err := s.queue.enter(ctx, t); err != nil {
			return "", err
		}
		defer s.queue.leave(t)
		return s.answer(ctx, q, set, on)
	}
	key := s.key(q, set)
	cached := func() (string, bool) {
		if q.Again {
			return "", false
		}
		a, err := s.latest(ctx, q, set)
		return a.Text, err == nil
	}
	if a, ok := cached(); ok {
		on(guide.Event{Kind: guide.EventText, Text: a})
		return a, nil
	}
	s.mu.Lock()
	f := s.flights[key]
	if f == nil {
		// The same question may have been answered since the first look.
		if a, ok := cached(); ok {
			s.mu.Unlock()
			on(guide.Event{Kind: guide.EventText, Text: a})
			return a, nil
		}
		f = s.launch(key, q, set)
	}
	f.followers.Add(1)
	s.mu.Unlock()
	s.queue.next()

	answer, err := f.follow(ctx, on)
	s.mu.Lock()
	if f.followers.Add(-1) == 0 && !f.started {
		f.cancel() // it has cost nothing yet
		s.forget(key, f)
	}
	s.mu.Unlock()
	s.queue.next()
	return answer, err
}

// launch starts answering in the background. Caller holds mu.
func (s *Service) launch(key string, q Question, set Settings) *flight {
	ctx, cancel := context.WithCancel(s.ctx)
	f := &flight{changed: make(chan struct{}), cancel: cancel}
	s.flights[key] = f
	s.wg.Go(func() {
		defer cancel()
		answer, builtOn, err := s.fly(ctx, f, q, set)
		if err == nil {
			r := s.result(q, set, answer)
			r.BuiltOn = builtOn
			_ = s.d.Store.SaveResult(s.ctx, r) // without it the model is only asked again
		}
		s.mu.Lock()
		s.forget(key, f)
		s.mu.Unlock()
		f.update(func() { f.done, f.answer, f.err = true, answer, err })
	})
	return f
}

func (s *Service) fly(ctx context.Context, f *flight, q Question, set Settings) (answer, builtOn string, err error) {
	t := &ticket{watched: func() bool { return f.followers.Load() > 0 }}
	if err := s.queue.enter(ctx, t); err != nil {
		return "", "", err
	}
	defer s.queue.leave(t)
	s.mu.Lock()
	f.started = true
	s.mu.Unlock()
	on := func(e guide.Event) { f.update(func() { f.events = append(f.events, e) }) }
	if (q.Kind == KindOverview || q.Kind == KindTask || q.Kind == KindLook) && !q.Again {
		if e, ok := s.previous(ctx, q); ok && s.worthUpdating(e) {
			if q.Kind == KindTask {
				answer, err = s.ask(ctx, q, set, s.taskUpdatePrompt(e)+s.taskContext(ctx)+s.prompt(ctx, Question{}, set.Language), on)
				return answer, e.Head, err
			}
			if q.Kind == KindLook {
				answer, err = s.ask(ctx, q, set, s.lookPrompt(ctx, q)+lookUpdate+updateNotes+s.earlierText(e, "answer")+s.taskContext(ctx)+s.prompt(ctx, Question{}, set.Language), on)
				return merge(answer, e), e.Head, err
			}
			answer, err := s.ask(ctx, q, set, s.updatePrompt(e)+s.dismissedNotes(ctx)+s.taskContext(ctx)+s.prompt(ctx, Question{}, set.Language), on)
			return merge(answer, e), e.Head, err
		}
	}
	answer, err = s.answer(ctx, q, set, on)
	return answer, "", err
}

// forget removes a flight unless a newer one took its place. Caller holds mu.
func (s *Service) forget(key string, f *flight) {
	if s.flights[key] == f {
		delete(s.flights, key)
	}
}

// Cached is an earlier answer for the same code.
type Cached struct {
	Text string
	// Outdated says what is different now: "instruction", "model", "language",
	// "analysis", "commits". The reviewer decides whether a new answer is worth its price.
	Outdated []string
}

// Cached returns the latest answer for the same code, or store.ErrNotFound. It
// never asks the model.
func (s *Service) Cached(ctx context.Context, q Question, set Settings) (Cached, error) {
	q, err := s.resolve(ctx, q)
	if err != nil {
		return Cached{}, err
	}
	if q.Kind == KindChat || q.Kind.writes() {
		return Cached{}, store.ErrNotFound
	}
	was, err := s.latest(ctx, q, set)
	if q.Kind == KindLook && errors.Is(err, store.ErrNotFound) {
		// Nobody will ask again by itself, so what is known stays on the screen.
		if e, ok := s.previous(ctx, q); ok {
			text, notes := rawHints(e.Text)
			return Cached{Text: joinHints(text, moved(e.delta, notes)), Outdated: []string{"commits"}}, nil
		}
	}
	if err != nil {
		return Cached{}, err
	}
	now := s.result(q, set, "")
	c := Cached{Text: was.Text}
	for _, d := range []struct {
		what    string
		changed bool
	}{
		{"instruction", was.Prompt != now.Prompt}, {"model", was.Provider != now.Provider || was.Model != now.Model},
		{"language", was.Language != now.Language}, {"analysis", !was.Analyzed && now.Analyzed},
	} {
		if d.changed {
			c.Outdated = append(c.Outdated, d.what)
		}
	}
	return c, nil
}

func (s *Service) result(q Question, set Settings, text string) store.Result {
	return store.Result{
		Review: s.d.Review, Base: s.d.Base, Head: s.d.Head, Kind: string(q.Kind), Symbol: q.Symbol, Provider: set.Provider, Model: set.Model, Language: set.Language,
		Prompt: promptVersion[q.Kind], Analyzed: s.d.Tools.Analysis() != nil, Text: text,
	}
}

// latest finds the newest answer for the same code, whatever made it.
func (s *Service) latest(ctx context.Context, q Question, set Settings) (store.Result, error) {
	r, err := s.d.Store.LatestResult(ctx, s.d.Base, s.d.Head, string(q.Kind), q.Symbol)
	if !errors.Is(err, store.ErrNotFound) {
		return r, err
	}
	if r, ok := s.carry(ctx, q); ok {
		return r, nil
	}
	// Up to v0.12 answers were kept by a hash of what they depended on.
	for v := promptVersion[q.Kind]; v > 0; v-- {
		if text, err := s.d.Store.Answer(ctx, s.keyFor(v, q, set)); err == nil {
			r := s.result(q, set, text)
			r.Prompt = v
			return r, nil
		}
	}
	return store.Result{}, store.ErrNotFound
}

// answer asks the provider a question about the code.
func (s *Service) answer(ctx context.Context, q Question, set Settings, on func(guide.Event)) (string, error) {
	return s.ask(ctx, q, set, s.prompt(ctx, q, set.Language), on)
}

func (s *Service) ask(ctx context.Context, q Question, set Settings, prompt string, on func(guide.Event)) (string, error) {
	r := guide.Request{System: system(s.d.Tools.Languages(), set.Language), Prompt: prompt, Model: set.Model, Quick: q.Kind == KindExplain || q.Kind == KindChat}
	if s.d.Grant != nil {
		tools, release := s.d.Grant(q.Kind)
		defer release()
		r.Tools = tools
	}
	return s.run(ctx, set, r, on)
}

// run asks the provider and gives up on one that hangs.
func (s *Service) run(ctx context.Context, set Settings, r guide.Request, on func(guide.Event)) (string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	overall := time.AfterFunc(answerLimit, func() { cancel(ErrTimeout) })
	defer overall.Stop()
	silent := time.AfterFunc(s.silence, func() { cancel(ErrTimeout) })
	defer silent.Stop()

	a, err := set.Runner.Run(ctx, set.Access, r, func(e guide.Event) {
		silent.Reset(s.silence)
		if e.Kind != guide.EventAlive {
			on(e)
		}
	})
	if a.Usage.Cost > 0 {
		on(guide.Event{Kind: guide.EventCost, Cost: a.Usage.Cost}) // also if it was for nothing
	}
	if err != nil && errors.Is(context.Cause(ctx), ErrTimeout) {
		return "", ErrTimeout
	}
	return a.Text, err
}

// Validate checks what does not depend on the review.
func (q Question) Validate() error {
	switch q.Kind {
	case KindOverview, KindTask:
	case KindLook:
		if q.Look == "" {
			return fmt.Errorf("%w: nothing to look at", ErrInvalid)
		}
	case KindExplain:
		if q.Symbol == "" {
			return fmt.Errorf("%w: nothing to explain", ErrInvalid)
		}
	case KindChat, KindModule, KindRule:
		n := len(q.Messages)
		if n == 0 || q.Messages[n-1].Role != "user" || q.Messages[n-1].Text == "" {
			return fmt.Errorf("%w: the last message must be a question", ErrInvalid)
		}
		size := len(q.Messages[n-1].Text)
		if q.Fragment != nil {
			size += len(q.Fragment.Text)
		}
		if size > maxChat {
			return fmt.Errorf("%w: it is too long, at most %d characters", ErrInvalid, maxChat)
		}
	default:
		return fmt.Errorf("%w: kind %.20q", ErrInvalid, q.Kind)
	}
	return nil
}

// key covers everything an answer depends on.
func (s *Service) key(q Question, set Settings) string {
	return s.keyFor(promptVersion[q.Kind], q, set)
}

func (s *Service) keyFor(version int, q Question, set Settings) string {
	analyzed := s.d.Tools.Analysis() != nil // before that the guide knows much less
	b, err := json.Marshal([]any{version, analyzed, s.d.Base, s.d.Head, q.Kind, q.Symbol, set.Provider, set.Model, set.Language})
	if err != nil {
		panic(err) // strings always marshal
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
