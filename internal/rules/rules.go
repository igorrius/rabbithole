// Package rules runs agreements of a team over a change. A rule is a small
// JavaScript program in the sandbox of modrt: it gets facts about the change and
// says where an agreement is broken.
package rules

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/modrt"
	"github.com/igorrius/rabbithole/internal/shelf"
)

// Version of the facts. Rules for another one are not run.
const Version = 1

// Facts are what a rule gets.
type Facts struct {
	Functions []Function `json:"functions"`
	Files     []File     `json:"files"`
}

// Function is a new or modified function, method or handler.
type Function struct {
	Name      string   `json:"name"`
	Recv      string   `json:"recv"`
	Pkg       string   `json:"pkg"`
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	EndLine   int      `json:"endLine"`
	Signature string   `json:"signature"`
	Change    string   `json:"change"`
	Test      bool     `json:"test"`
	Entries   []string `json:"entries"`
	Code      string   `json:"code"`
	Uses      []Use    `json:"uses"`
	// Language is the ID of package lang, such as "go" or "ts"; "" means Go.
	Language string `json:"language,omitempty"`
}

// Use is something a function mentions.
type Use struct {
	Pkg  string `json:"pkg"`
	Recv string `json:"recv"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

// File is a changed file.
type File struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   []Line `json:"added"`
	Deleted []Line `json:"deleted"`
}

// Line of a file.
type Line struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Found is a place that breaks an agreement.
type Found struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Info is what a rule says about itself.
type Info struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Languages the rule is for; none means Go, as rules were written before others.
	Languages []string `json:"languages,omitempty"`
}

// For reports whether a rule is about code of a language.
func (i Info) For(language string) bool {
	if language == "" {
		language = "go"
	}
	if len(i.Languages) == 0 {
		return language == "go"
	}
	return slices.Contains(i.Languages, language)
}

// ErrInvalid marks a rule that cannot be used; the message says why.
var ErrInvalid = errors.New("this rule cannot be used")

const (
	maxName  = 30
	maxAbout = 400
	maxText  = 300
	maxFound = 1000
)

// Facts of a large change take longer to look through than what modules get.
var limits = modrt.Limits{Memory: 128 << 20, Timeout: 5 * time.Second}

// Rule is one agreement.
type Rule struct {
	code string
	info Info
}

// New checks the code of a rule and reads what it says about itself.
func New(ctx context.Context, code string) (*Rule, error) {
	r := &Rule{code: code}
	err := r.run(ctx, nil, func(i *modrt.Instance) error {
		out, err := i.Call(ctx, "info", nil)
		if err != nil {
			return fmt.Errorf("info(): %w", err)
		}
		if err := json.Unmarshal(out, &r.info); err != nil {
			return fmt.Errorf("info(): %w", err)
		}
		if !i.Has("check") {
			return errors.New("it does not export the function check")
		}
		return nil
	})
	if err == nil {
		r.info.Name, r.info.Description = shelf.Plain(r.info.Name, maxName), shelf.Plain(r.info.Description, maxAbout)
		if r.info.Name == "" || r.info.Description == "" {
			err = errors.New("info() needs name and description")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return r, nil
}

func (r *Rule) run(ctx context.Context, log func(string), use func(*modrt.Instance) error) error {
	e, err := modrt.Shared()
	if err != nil {
		return err
	}
	i, err := e.Load(ctx, r.code, func(_, line string) {
		if log != nil {
			log(shelf.Plain(line, 1000))
		}
	}, limits)
	if err != nil {
		return err
	}
	defer i.Close()
	return use(i)
}

// Info describes the rule.
func (r *Rule) Info() Info { return r.info }

// Check runs the rule and hands what it prints to log, which may be nil. Findings
// outside of the files in the facts are dropped.
func (r *Rule) Check(ctx context.Context, f Facts, log func(string)) ([]Found, error) {
	f.Functions = slices.DeleteFunc(slices.Clone(f.Functions), func(x Function) bool { return !r.info.For(x.Language) })
	var all []Found
	for _, part := range parts(f, maxPart) {
		in, err := json.Marshal(part)
		if err != nil {
			return nil, err
		}
		err = r.run(ctx, log, func(i *modrt.Instance) error {
			out, err := i.Call(ctx, "check", in)
			if err != nil {
				return err
			}
			var found []Found
			if err := json.Unmarshal(out, &found); err != nil {
				return fmt.Errorf("check() has to return a list of places: %w", err)
			}
			all = append(all, found...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(all) > maxFound {
		return nil, fmt.Errorf("check() returned %d places, at most %d are allowed", len(all), maxFound)
	}
	known := map[string]bool{}
	for _, x := range f.Functions {
		known[x.Path] = true
	}
	for _, x := range f.Files {
		known[x.Path] = true
	}
	out := []Found{}
	for _, x := range all {
		if x.Text = shelf.Plain(x.Text, maxText); x.Text != "" && x.Line > 0 && known[x.Path] {
			out = append(out, x)
		}
	}
	return out, nil
}

// maxPart is how much a rule gets at once, about: the sandbox takes twice as much.
const maxPart = modrt.MaxCallSize / 2

// parts splits the facts about a lot of code. The files come with the first part.
func parts(f Facts, limit int) []Facts {
	files := []File{}
	size := 0
	for _, x := range f.Files {
		n := 200
		for _, l := range x.Added {
			n += len(l.Text) + 40
		}
		for _, l := range x.Deleted {
			n += len(l.Text) + 40
		}
		if size += n; size > limit {
			x.Added, x.Deleted = []Line{}, []Line{}
			size -= n - 200
		}
		files = append(files, x)
	}
	out := []Facts{{Functions: []Function{}, Files: files}}
	for _, x := range f.Functions {
		n := 400 + len(x.Code) + len(x.Signature) + 130*len(x.Uses)
		if size+n > limit && size > 0 {
			out = append(out, Facts{Functions: []Function{}, Files: []File{}})
			size = 0
		}
		size += n
		last := &out[len(out)-1]
		last.Functions = append(last.Functions, x)
	}
	return out
}

// Own is a rule of the user.
type Own struct {
	shelf.Item
	// Rule is nil if the code cannot be used; Problem says why.
	Rule    *Rule
	Problem string
}

// Store keeps the rules of the user for all reviews.
type Store struct{ *shelf.Shelf }

// NewStore returns the store in a directory, which need not exist.
func NewStore(dir string) *Store {
	return &Store{&shelf.Shelf{Dir: dir, Facts: Version, Word: "rule", Name: func(ctx context.Context, _, code string) (string, error) {
		r, err := New(ctx, code)
		if err != nil {
			return "", err
		}
		return r.info.Name, nil
	}}}
}

// List returns all rules, also those that cannot be used.
func (s *Store) List(ctx context.Context) ([]Own, error) {
	items, err := s.Shelf.List()
	if err != nil {
		return nil, fmt.Errorf("read rules: %w", err)
	}
	var out []Own
	for _, i := range items {
		o := Own{Item: i}
		if o.Facts != Version {
			o.Problem = "It was written for another version of rabbithole."
		} else if o.Rule, err = New(ctx, o.Code); err != nil {
			o.Rule, o.Problem = nil, err.Error()
		}
		out = append(out, o)
	}
	return out, nil
}

//go:embed example.js
var example string

//go:embed guide.md
var guide string

// Example is a complete rule.
var Example = strings.TrimSpace(example) + "\n"

// Guide tells how to write a rule, with the example.
func Guide() string { return guide + "\nA complete rule:\n```js\n" + Example + "```\n" }
