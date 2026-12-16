package workshop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/store"
)

// RuleShop is the place where rules of a team are written. As with modules, a model
// can try and propose, and a person decides.
type RuleShop struct {
	// Change returns the facts about the change, All those about the whole code, as if
	// every function were new.
	Change, All func(context.Context) (rules.Facts, error)
	Drafts      *store.Store
	Review      store.ReviewKey
	By          func() string
}

// RuleFound is what a drafted rule has found when it was tried.
type RuleFound struct {
	Info   rules.Info    `json:"info"`
	Places []rules.Found `json:"places"` // in the change
	// All is how many there are in the whole code, Examples the first of them.
	All      int           `json:"all"`
	Examples []rules.Found `json:"examples"`
}

const (
	// RuleDraft begins the ID of a drafted rule: drafts of modules and rules are kept together.
	RuleDraft = "r_"
	// RulePrefix begins what a drafted rule is a version of.
	RulePrefix = "rule:"

	maxExamples  = 20
	maxFactsText = 200 << 10
)

// Tools lists what a model can do here.
func (w *RuleShop) Tools() []Tool {
	text := func(doc string) map[string]any { return map[string]any{"type": "string", "description": doc} }
	return []Tool{
		{"rule_facts", "What check() gets for a function, as JSON, so that you see the real data. Functions of the whole code are found, not only those of the change.",
			object([]string{"name"}, map[string]any{"name": text("a part of the function's name, such as Create or Orders.Create; at most 5 are returned")}), w.facts},
		{"rule_test", "Checks the code of a rule, runs it on the change and on the whole code, as if all of it were new, and keeps it as a draft. Returns the draft's ID, what was found, and the log.",
			object([]string{"code"}, map[string]any{"code": text("the whole JavaScript"), "rule": text("ID of the rule this is a new version of; leave it out for a new one")}), w.test},
		{"rule_propose", "Shows a tested draft to the reviewer, who decides. Call it once, when the results are right.",
			object([]string{"draft"}, map[string]any{"draft": text("ID from rule_test")}), w.propose},
	}
}

func (w *RuleShop) facts(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Name string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	all, err := w.All(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	n, total := 0, 0
	for _, f := range all.Functions {
		name := f.Name
		if f.Recv != "" {
			name = f.Recv + "." + f.Name
		}
		if !strings.Contains(strings.ToLower(name), strings.ToLower(in.Name)) {
			continue
		}
		if total++; n >= 5 || b.Len() > maxFactsText {
			continue
		}
		n++
		raw, err := json.Marshal(f)
		if err != nil {
			return "", err
		}
		b.Write(append(raw, '\n'))
	}
	if n == 0 {
		return "No function has such a name.", nil
	}
	return fmt.Sprintf("%d of %d functions:\n%s", n, total, b.String()), nil
}

func (w *RuleShop) test(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Code, Rule string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	r, err := rules.New(ctx, in.Code)
	if err != nil {
		return "", err
	}
	var log []string
	note := func(line string) {
		if len(log) < maxLog {
			log = append(log, line)
		}
	}
	logged := func() string {
		if len(log) == 0 {
			return ""
		}
		return "\nLog:\n" + strings.Join(log, "\n") + "\n"
	}
	run := func(facts func(context.Context) (rules.Facts, error)) ([]rules.Found, error) {
		f, err := facts(ctx)
		if err != nil {
			return nil, err
		}
		found, err := r.Check(ctx, f, note)
		if err != nil {
			return nil, errors.New(err.Error() + logged())
		}
		return found, nil
	}
	start := time.Now()
	change, err := run(w.Change)
	if err != nil {
		return "", err
	}
	all, err := run(w.All)
	if err != nil {
		return "", fmt.Errorf("on the whole code: %w", err)
	}
	took := time.Since(start)
	f := RuleFound{Info: r.Info(), Places: change[:min(len(change), maxPlaces)], All: len(all), Examples: all[:min(len(all), maxExamples)]}
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	id := RuleDraft + strings.TrimPrefix(newID(), "d_")
	if err := w.Drafts.SaveDraft(ctx, w.Review, store.Draft{ID: id, Module: RulePrefix + in.Rule, Code: in.Code, By: w.By(), Found: raw}); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Draft %s, %d ms\n", id, took.Milliseconds())
	list := func(title string, l []rules.Found, total int) {
		fmt.Fprintf(&b, "\n%s: %d\n", title, total)
		for _, x := range l {
			fmt.Fprintf(&b, "%s:%d %s\n", x.Path, x.Line, x.Text)
		}
	}
	list("In the change", f.Places, len(change))
	list("In the whole code", f.Examples, len(all))
	return b.String() + logged(), nil
}

func (w *RuleShop) propose(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Draft string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if !strings.HasPrefix(in.Draft, RuleDraft) {
		return "", fmt.Errorf("there is no draft %.20q: rule_test returns the ID", in.Draft)
	}
	if err := w.Drafts.ProposeDraft(ctx, w.Review, in.Draft); errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("there is no draft %.20q: rule_test returns the ID", in.Draft)
	} else if err != nil {
		return "", err
	}
	return "The reviewer sees it now and decides whether to turn it on.", nil
}
