package modules

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modrt"
)

// ErrInvalid marks a module that cannot be used; the message says why.
var ErrInvalid = errors.New("this module cannot be used")

const (
	maxFound     = 2000
	maxLabel     = 200
	maxInterests = 500
)

// engine is shared: compiling QuickJS takes half a second, once.
var engine = sync.OnceValues(modrt.New)

// Script is a module written in JavaScript. It runs in a sandbox with no way out.
type Script struct {
	code      string
	info      entries.Info
	interests entries.Interests
}

// NewScript checks the code of a module and reads what it says about itself. id
// is the one it is known by here, whatever the code says.
func NewScript(ctx context.Context, id, code string) (*Script, error) {
	s := &Script{code: code}
	err := s.run(ctx, nil, func(i *modrt.Instance) error {
		for fn, v := range map[string]any{"info": &s.info, "interests": &s.interests} {
			out, err := i.Call(ctx, fn, nil)
			if err != nil {
				return fmt.Errorf("%s(): %w", fn, err)
			}
			if err := json.Unmarshal(out, v); err != nil {
				return fmt.Errorf("%s(): %w", fn, err)
			}
		}
		if !i.Has("detect") {
			return errors.New("it does not export the function detect")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	s.info.ID = id
	if err := s.check(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return s, nil
}

func (s *Script) check() error {
	i, in := &s.info, s.interests
	i.Name, i.Tag, i.Description = plain(i.Name, 60), plain(i.Tag, 12), plain(i.Description, 400)
	if i.Name == "" || i.Tag == "" || i.Description == "" {
		return errors.New("info() needs name, tag and description")
	}
	if len(i.Libraries) > 20 {
		i.Libraries = i.Libraries[:20]
	}
	for k := range i.Libraries {
		i.Libraries[k] = plain(i.Libraries[k], maxLabel)
	}
	n := len(in.Calls) + len(in.CallsWith) + len(in.Literals)
	if n == 0 && !in.Tables {
		return errors.New("interests() asks for nothing")
	}
	if n > maxInterests {
		return fmt.Errorf("interests() asks for %d things, at most %d are allowed", n, maxInterests)
	}
	if in.Tables && (in.Handler == nil || (in.Handler.Interface == "" && len(in.Handler.Params) == 0)) {
		return errors.New("interests().tables needs interests().handler")
	}
	return nil
}

// plain makes a text of a module fit for a line in the UI.
func plain(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// run loads the module for one use.
func (s *Script) run(ctx context.Context, log func(string), use func(*modrt.Instance) error) error {
	e, err := engine()
	if err != nil {
		return err
	}
	i, err := e.Load(ctx, s.code, func(_, line string) {
		if log != nil {
			log(plain(line, 1000))
		}
	}, modrt.Limits{})
	if err != nil {
		return err
	}
	defer i.Close()
	return use(i)
}

// Info describes the module.
func (s *Script) Info() entries.Info { return s.info }

// Interests of the module.
func (s *Script) Interests() entries.Interests { return s.interests }

// Hash identifies the code: a saved analysis is only good for the same one.
func (s *Script) Hash() string { return hash(s.code) }

func hash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// Detect runs the module.
func (s *Script) Detect(facts entries.Facts) ([]entries.Found, error) {
	return s.DetectLog(context.Background(), facts, nil)
}

// DetectLog runs the module and hands what it prints to log.
func (s *Script) DetectLog(ctx context.Context, facts entries.Facts, log func(string)) ([]entries.Found, error) {
	in, err := json.Marshal(facts)
	if err != nil {
		return nil, err
	}
	var found []entries.Found
	err = s.run(ctx, log, func(i *modrt.Instance) error {
		out, err := i.Call(ctx, "detect", in)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(out, &found); err != nil {
			return fmt.Errorf("detect() has to return a list of entry points: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(found) > maxFound {
		return nil, fmt.Errorf("detect() returned %d entry points, at most %d are allowed", len(found), maxFound)
	}
	for i := range found {
		if found[i].Label = plain(found[i].Label, maxLabel); found[i].Label == "" {
			found[i].Label = "?"
		}
	}
	return found, nil
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// idFor makes an ID from a name.
func idFor(name string, taken func(string) bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > 30 {
		base = strings.Trim(base[:30], "-")
	}
	if !idPattern.MatchString(base) {
		base = "module"
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
