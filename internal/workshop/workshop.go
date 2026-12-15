// Package workshop lets a model write entry point modules. It can look at facts
// and try its code, and propose the result. It can never turn a module on: that
// is a button for a person, who has seen what the module finds.
package workshop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/store"
)

// idle is how long the type-checked code is kept between two uses.
const idle = 10 * time.Minute

const (
	maxPlaces = 200 // kept with a draft
	maxLog    = 50  // lines
)

// Workshop is the place where modules for one review are written.
type Workshop struct {
	// Open type-checks the code of the review.
	Open   func(context.Context) (analyzer.Probe, error)
	Drafts *store.Store
	Review store.ReviewKey
	By     func() string // name of the provider that writes

	mu    sync.Mutex
	probe analyzer.Probe
	timer *time.Timer
}

// Found is what a draft has found when it was tried.
type Found struct {
	Info   entries.Info     `json:"info"`
	Places []analyzer.Entry `json:"places"`
	Total  int              `json:"total"`
	Unseen []analyzer.Entry `json:"unseen"`
}

// Tool of the workshop, as a model sees it.
type Tool struct {
	Name, Description string
	Schema            map[string]any
	Run               func(ctx context.Context, args json.RawMessage) (string, error)
}

func object(required []string, props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required}
}

// Tools lists what a model can do here.
func (w *Workshop) Tools() []Tool {
	text := func(doc string) map[string]any { return map[string]any{"type": "string", "description": doc} }
	return []Tool{
		{"module_facts", "The facts a module with these interests would get for the code under review. Look at them before you write detect().",
			object([]string{"interests"}, map[string]any{"interests": map[string]any{"type": "object", "description": "what interests() would return"}}), w.facts},
		{"module_test", "Checks the code of a module, runs it on the code under review, and keeps it as a draft. Returns the draft's ID, the entry points with the code they lead to, problems and the log.",
			object([]string{"code"}, map[string]any{"code": text("the whole JavaScript"), "module": text("ID of the module this is a new version of; leave it out for a new one")}), w.test},
		{"module_propose", "Shows a tested draft to the reviewer, who decides. Call it once, when the results are right.",
			object([]string{"draft"}, map[string]any{"draft": text("ID from module_test")}), w.propose},
	}
}

func (w *Workshop) open(ctx context.Context) (analyzer.Probe, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.probe == nil {
		p, err := w.Open(ctx)
		if err != nil {
			return nil, fmt.Errorf("the code could not be analyzed: %w", err)
		}
		w.probe = p
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(idle, w.Close)
	return w.probe, nil
}

// Close lets go of the type-checked code, which takes a lot of memory.
func (w *Workshop) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.probe = nil
}

func (w *Workshop) facts(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Interests entries.Interests `json:"interests"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("the interests do not fit: %w", err)
	}
	p, err := w.open(ctx)
	if err != nil {
		return "", err
	}
	facts := p.Facts(in.Interests).Facts
	if len(facts) == 0 {
		return "Nothing in this code fits. Check the import path, recv and name: the symbol and find tools show them.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d facts:\n", len(facts))
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, f := range facts {
		if err := enc.Encode(f); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func (w *Workshop) test(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Code, Module string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	m, err := modules.NewScript(ctx, "draft", in.Code)
	if err != nil {
		return "", err
	}
	p, err := w.open(ctx)
	if err != nil {
		return "", err
	}
	l := &logged{Script: m, ctx: ctx}
	start := time.Now()
	found, unseen, err := p.Try(l)
	took := time.Since(start)
	if err != nil {
		return "", errors.New(err.Error() + l.text())
	}
	f := Found{Info: m.Info(), Places: found[:min(len(found), maxPlaces)], Total: len(found), Unseen: unseen}
	if f.Places == nil {
		f.Places = []analyzer.Entry{}
	}
	if f.Unseen == nil {
		f.Unseen = []analyzer.Entry{}
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	id := newID()
	if err := w.Drafts.SaveDraft(ctx, w.Review, store.Draft{ID: id, Module: in.Module, Code: in.Code, By: w.By(), Found: raw}); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Draft %s: %d entry points in %d ms\n", id, len(found), took.Milliseconds())
	for _, e := range found {
		fmt.Fprintf(&b, "%s → %s (%s:%d)\n", e.Label, e.Symbol, e.Site.Path, e.Site.Line)
	}
	if len(unseen) > 0 {
		fmt.Fprintf(&b, "\nPlaces where it is not certain what runs (%d):\n", len(unseen))
		for _, e := range unseen {
			fmt.Fprintf(&b, "%s (%s:%d)\n", e.Label, e.Site.Path, e.Site.Line)
		}
	}
	if len(found) == 0 {
		b.WriteString("Entry points whose handler is not a declaration of this repository are left out.\n")
	}
	return b.String() + l.text(), nil
}

// logged runs a module and remembers what it prints.
type logged struct {
	*modules.Script
	ctx   context.Context
	lines []string
}

func (l *logged) Detect(f entries.Facts) ([]entries.Found, error) {
	return l.DetectLog(l.ctx, f, func(line string) {
		if len(l.lines) < maxLog {
			l.lines = append(l.lines, line)
		}
	})
}

func (l *logged) text() string {
	if len(l.lines) == 0 {
		return ""
	}
	return "\nLog:\n" + strings.Join(l.lines, "\n") + "\n"
}

func (w *Workshop) propose(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Draft string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if err := w.Drafts.ProposeDraft(ctx, w.Review, in.Draft); errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("there is no draft %.20q: module_test returns the ID", in.Draft)
	} else if err != nil {
		return "", err
	}
	return "The reviewer sees it now and decides whether to turn it on.", nil
}

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b) // never fails
	return "d_" + hex.EncodeToString(b)
}
