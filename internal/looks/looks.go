// Package looks holds what the guide can look at more closely on request: one
// subject at a time, next to the overview, which covers everything.
package looks

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Look is one subject.
type Look struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Text tells the guide what to look at, in plain words.
	Text string `json:"text"`
	// Own is a look of the user.
	Own bool `json:"own"`
}

// Key names the look in saved results: an own look whose text is different now
// is another one.
func (l Look) Key() string {
	if !l.Own {
		return "look:" + l.ID
	}
	sum := sha256.Sum256([]byte(l.Text))
	return "look:" + l.ID + ":" + hex.EncodeToString(sum[:8])
}

// Builtin looks come with rabbithole. Raise the version of the prompt in package
// guidance when a text changes.
func Builtin() []Look {
	return []Look{
		{ID: "security", Name: "Security", Text: `Go deeper than an overview can. For every entry point the change touches, follow the data of the caller to each place where it is used: queries, commands, paths, URLs, templates, logs, messages to other services. At each step ask who controls the value and what checks it. Then the access: is this very object allowed to this caller, also when an id of another tenant is sent? Then what an attacker can make expensive or repeat.`},
		{ID: "concurrency", Name: "Concurrency", Text: `Goroutines, locks, channels, contexts and everything that is shared. Who else reads or writes this state at the same time, also from another request or another instance of the service? What happens between a check and its use? Does every goroutine end, also when the context is cancelled or an error comes first? Can a lock be held during a slow call, taken twice, or in another order? For consumers and jobs: two at once, and the same message twice.`},
		{ID: "failures", Name: "Errors and failures", Text: `What happens when something goes wrong half-way: an error in the middle of several steps, a timeout, a cancelled request, a restart, a service that is down or slow. Is the error returned with enough context, or lost? What state is left behind, and does a retry repair it or repeat the harm? Are transactions, rows, bodies and files closed on every way out? Are timeouts set?`},
		{ID: "performance", Name: "Performance", Text: `What grows with the data or the load: queries inside loops, missing limits and pages, whole tables or files in memory, queries that no index helps as far as the migrations show, work repeated in every iteration, locks that make requests wait. Name the size at which it starts to hurt. Leave out small savings that nobody would notice.`},
		{ID: "tests", Name: "Tests", Text: `Whether the tests would notice if the change were wrong. Find the tests of the changed code. For each important behaviour of the change, and each way it can fail, say which test covers it, or make a note at the line that nothing checks. Look for tests that cannot fail, that only repeat the code, or that depend on time, order or the network. The notes go to the code that is not covered, not to the tests.`},
	}
}

// Limits of own looks.
const (
	MaxOwn  = 20
	maxName = 60
	maxText = 4000
)

// ErrInvalid marks a look that cannot be saved.
var ErrInvalid = errors.New("invalid look")

// Validate checks own looks before they are saved.
func Validate(own []Look) error {
	if len(own) > MaxOwn {
		return fmt.Errorf("%w: at most %d", ErrInvalid, MaxOwn)
	}
	ids := map[string]bool{}
	for _, l := range Builtin() {
		ids[l.ID] = true
	}
	for _, l := range own {
		switch {
		case strings.TrimSpace(l.Name) == "" || strings.TrimSpace(l.Text) == "":
			return fmt.Errorf("%w: it needs a name and a text", ErrInvalid)
		case utf8.RuneCountInString(l.Name) > maxName || strings.ContainsAny(l.Name, "\r\n"):
			return fmt.Errorf("%w: the name is one line of at most %d letters", ErrInvalid, maxName)
		case utf8.RuneCountInString(l.Text) > maxText:
			return fmt.Errorf("%w: the text has at most %d letters", ErrInvalid, maxText)
		case l.ID == "" || ids[l.ID]:
			return fmt.Errorf("%w: its id is missing or taken", ErrInvalid)
		}
		ids[l.ID] = true
	}
	return nil
}

// All returns the built-in looks and those of the user.
func All(own []Look) []Look { return append(Builtin(), own...) }
