// Package gone finds protection that a change has taken away: checks, locks,
// cleanup and tests. What is not there any more is easily overlooked in a diff.
//
// It compares the syntax of both versions of the changed files, so it also works
// where the code does not compile. It says nothing when the protection may have
// moved or is written in another way.
//
// How a language writes such protection is for its Reader to say.
package gone

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/parallel"
)

// Found is a place in the new version where something is missing.
type Found struct {
	Path string
	Line int
	Text string
}

// Reader reads the functions of a file. p is the path it has in the new version of the
// code, so that a file that was moved keeps its functions. It is called for several files
// at once.
type Reader func(path, p string, src []byte) []*Function

// Find compares the changed files with the base, given by old path. Files the base
// does not have are left out, unless they are new.
func Find(files []diffparse.FileDiff, base map[string][]byte, read Reader) []Found {
	c := change{old: map[string]*Function{}, now: map[string]*Function{}}
	old, now := map[string][]*Function{}, map[string][]*Function{}
	type version struct {
		into    map[string][]*Function
		path, p string
		src     []byte
		blocks  map[int]int
		read    []*Function
	}
	var versions []*version
	note := func(into map[string][]*Function, path, p string, src []byte, blocks map[int]int) {
		versions = append(versions, &version{into: into, path: path, p: p, src: src, blocks: blocks})
	}
	block := 0
	for _, f := range files {
		if len(f.Hunks) == 0 {
			continue
		}
		src := base[f.OldPath]
		if f.OldPath != "" && src == nil {
			continue
		}
		deleted, added := map[int]int{}, map[int]int{}
		for _, h := range f.Hunks {
			block++
			for _, l := range h.Lines {
				switch l.Kind {
				case diffparse.KindDel:
					deleted[l.OldNo] = block
				case diffparse.KindAdd:
					added[l.NewNo] = block
				default:
					block++
				}
			}
		}
		note(old, f.OldPath, f.Path(), src, deleted)
		if f.NewPath != "" {
			note(now, f.NewPath, f.Path(), apply(src, f), added)
		}
	}
	parallel.Each(context.Background(), len(versions), func(i int) {
		v := versions[i]
		v.read = read(v.path, v.p, v.src)
	})
	for _, v := range versions {
		for _, f := range v.read {
			f.path = v.path
			for i := range f.Things {
				f.Things[i].block = v.blocks[f.Things[i].Line]
			}
			id := f.Scope + " " + f.Name
			v.into[id] = append(v.into[id], f)
		}
	}
	c.pair(old, now)
	for id, f := range c.now {
		f.since(c.old[id])
		for _, t := range f.Things {
			if t.fresh {
				c.gained = append(c.gained, t)
			}
		}
	}

	var out []Found
	for _, id := range slices.Sorted(maps.Keys(c.old)) {
		was, is := c.old[id], c.now[id]
		if is == nil || is.Generated {
			continue
		}
		say := func(line int, format string, args ...any) {
			p, n, _ := diffparse.Follow(files, was.path, line)
			if p != is.path {
				n = is.From // the function has moved to another file
			}
			out = append(out, Found{is.path, min(max(n, is.From), is.To), fmt.Sprintf(format, args...)})
		}
		if was.Test {
			c.weakerTest(was, is, say)
		} else {
			c.lost(was, is, say)
		}
	}
	out = append(out, c.lostTests(files)...)
	slices.SortStableFunc(out, func(x, y Found) int { return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line)) })
	return out
}

type change struct {
	old, now map[string]*Function // by scope and name
	gained   []Thing              // what is fresh
}

// pair finds the same function in both versions. Of several with one name, those with the
// same parameters are the same, and what is left is if there is only one in both.
func (c *change) pair(old, now map[string][]*Function) {
	for id, list := range old {
		others := slices.Clone(now[id])
		if len(list) == 1 && len(others) == 1 {
			c.old[id], c.now[id] = list[0], others[0]
			delete(now, id)
			continue
		}
		var left []*Function
		for i, f := range list {
			at := slices.IndexFunc(others, func(x *Function) bool { return x.Params == f.Params })
			if at < 0 {
				left = append(left, f)
				continue
			}
			own := fmt.Sprintf("%s %d", id, i)
			c.old[own], c.now[own] = f, others[at]
			others = slices.Delete(others, at, at+1)
		}
		if len(left) == 1 && len(others) == 1 {
			c.old[id], c.now[id] = left[0], others[0]
			left, others = nil, nil
		}
		for i, f := range left {
			c.old[fmt.Sprintf("%s old %d", id, i)] = f
		}
		now[id] = others
	}
	for id, list := range now {
		for i, f := range list {
			c.now[fmt.Sprintf("%s new %d", id, i)] = f
		}
	}
}

// Function is a piece of code with a name, such as a function or a test.
type Function struct {
	// Scope is where its name means it: functions of the same scope and name are the
	// same in both versions.
	Scope, Name string
	// Params are the types of its parameters, where several functions of a scope can have
	// the same name.
	Params string
	// Group is where code and its tests belong together, such as a directory.
	Group    string
	From, To int
	Test     bool // code of tests; Case: a test of its own
	Case     bool
	// Generated: nobody has written it.
	Generated bool
	Things    []Thing
	Names     map[string]bool // every identifier in it
	Loops     int
	Asserts   int
	Helpers   int // calls of other code that may check something for a test
	// Shown is what a template shows, by its text.
	Shown map[string]Shown

	path string
}

// Shown tells how often a template shows something, and under how many conditions in all.
type Shown struct{ Times, Conditions int }

// Kind of a Thing.
type Kind int

// Kinds of things that protect, and what is needed to tell whether they are gone.
const (
	Check   Kind = iota // a condition that ends the function with an error
	Call                // of a function that protects, by its name
	Lock                // what is locked
	Cleanup             // a call that is made in any case at the end
	Plain               // any call, to find a cleanup that is made in another way
	Rescue              // failures are caught; Text says what the function does not do without it, Root may name what fails
	Limit               // a limit of time; Root may name what it is for
	Assert              // a check of a test
	Branch              // any if or switch; Text may be what it asks
	Care                // something is done with care; Root is a name the function has when it does that without
	Guard               // a condition of a template that asks for a right; Names are what it shows
)

// Thing is found in a function.
type Thing struct {
	Kind  Kind
	Text  string
	Root  string   // the variable it begins with
	Names []string // what a check is about, without the variable; for Care, calls that replace it elsewhere
	Line  int
	// Verb is what the function does not do any more, if it is not "call" or "lock".
	Verb string

	fresh bool // on an added line, and the function has more of them than before
	block int  // of deleted and added lines without another one between them; 0: the line is the same
}

// since finds what is new in a function. What stands on a changed line may have been there.
func (f *Function) since(was *Function) {
	type thing struct {
		kind Kind
		text string
	}
	more := map[thing]int{}
	for _, t := range f.Things {
		more[thing{t.Kind, t.Text}]++
	}
	if was != nil {
		for _, t := range was.Things {
			more[thing{t.Kind, t.Text}]--
		}
	}
	for i, t := range f.Things {
		f.Things[i].fresh = t.block > 0 && (t.Text == "" || more[thing{t.Kind, t.Text}] > 0)
	}
}

type saying func(line int, format string, args ...any)

func (f *Function) of(k Kind) []Thing {
	var out []Thing
	for _, t := range f.Things {
		if t.Kind == k {
			out = append(out, t)
		}
	}
	return out
}

func (f *Function) has(k Kind, text string) bool {
	return slices.ContainsFunc(f.Things, func(t Thing) bool { return t.Kind == k && t.Text == text })
}

func (c *change) gains(k Kind, same func(Thing) bool) bool {
	return slices.ContainsFunc(c.gained, func(t Thing) bool { return t.Kind == k && same(t) })
}

func (c *change) lost(was, is *Function, say saying) {
	var calls []string // of functions that protect, and are gone
	seen := map[string]bool{}
	once := func(s string) bool {
		first := !seen[s]
		seen[s] = true
		return first
	}
	for _, t := range was.Things {
		if t.block == 0 {
			continue
		}
		switch t.Kind {
		case Call:
			if is.has(Call, t.Text) || c.gains(Call, func(x Thing) bool { return last(x.Text) == last(t.Text) }) || c.checksNow(is) {
				continue
			}
			if once(t.Text) {
				calls = append(calls, t.Text)
				say(t.Line, "%s does not %s %s any more", is.Name, cmp.Or(t.Verb, "call"), t.Text)
			}
		case Lock:
			// A transaction is no lock, although it protects from the same.
			if slices.ContainsFunc(is.of(Lock), func(x Thing) bool { return x.Verb == t.Verb }) || c.gains(Lock, func(x Thing) bool { return last(x.Text) == last(t.Text) }) {
				continue
			}
			if once("lock " + t.Text) {
				say(t.Line, "%s does not %s %s any more", is.Name, cmp.Or(t.Verb, "lock"), t.Text)
			}
		case Cleanup:
			if !is.Names[t.Root] || is.has(Cleanup, t.Text) || is.has(Plain, t.Text) || seen["lock a lock on "+t.Text[:max(strings.LastIndexByte(t.Text, '.'), 0)]] {
				continue
			}
			if once("cleanup " + t.Text) {
				say(t.Line, "%s does not call %s() at the end any more", is.Name, t.Text)
			}
		case Rescue:
			if t.Root != "" && !is.Names[t.Root] {
				continue // what could fail is gone too
			}
			if len(is.of(Rescue)) == 0 && !c.gains(Rescue, func(Thing) bool { return true }) && once("recover") {
				say(t.Line, "%s %s any more", is.Name, t.Text)
			}
		case Limit:
			if t.Root != "" && !is.Names[t.Root] {
				continue // what took so long is gone too
			}
			if len(is.of(Limit)) == 0 && !c.gains(Limit, func(Thing) bool { return true }) && once("limit") {
				say(t.Line, "%s has no time limit any more: %s is gone", is.Name, t.Text)
			}
		case Care:
			again := func(x Thing) bool { return x.Kind == Plain && slices.Contains(t.Names, x.Text) }
			if is.Names[t.Root] && !slices.ContainsFunc(is.Things, again) && !c.gains(Plain, again) && once("care "+t.Text) {
				say(t.Line, "%s does not %s %s any more", is.Name, t.Verb, t.Text)
			}
		case Guard:
			if c.unguarded(was, is, t) && once("guard "+t.Text) {
				say(t.Line, "%s does not ask %s any more, and what stood behind it is still there", is.Name, t.Text)
			}
		}
	}
	if !was.Generated {
		c.lostChecks(was, is, calls, say)
	}
}

// unguarded reports whether most of what a guard has shown is still there, under fewer
// conditions than before. Another condition in its place may ask the same.
func (c *change) unguarded(was, is *Function, guard Thing) bool {
	if c.gains(Guard, func(x Thing) bool { return x.Text == guard.Text }) {
		return false
	}
	open := 0
	for _, s := range guard.Names {
		old, now := was.Shown[s], is.Shown[s]
		if now.Times >= old.Times && now.Conditions < old.Conditions &&
			!slices.ContainsFunc(is.of(Guard), func(x Thing) bool { return x.block > 0 && slices.Contains(x.Names, s) }) {
			open++
		}
	}
	return open > 0 && open*2 >= len(guard.Names)
}

// asksOnly reports whether a condition is nothing but a call of one of the functions.
func asksOnly(cond string, calls []string) bool {
	cond = strings.TrimPrefix(cond, "!")
	return strings.HasSuffix(cond, ")") && !strings.Contains(cond, "&&") && !strings.Contains(cond, "||") &&
		slices.ContainsFunc(calls, func(f string) bool { return strings.HasPrefix(cond, f+"(") })
}

// checksNow reports whether the function has got a call that checks something: the
// old checks may be there.
func (c *change) checksNow(f *Function) bool {
	return slices.ContainsFunc(f.Things, func(t Thing) bool { return t.Kind == Call && t.fresh })
}

// manyChecks in one function are told in one marker.
const manyChecks = 2

// calls are gone and told already.
func (c *change) lostChecks(was, is *Function, calls []string, say saying) {
	instead := map[int]int{} // new conditions in place of old ones, by block
	for _, t := range is.of(Branch) {
		if t.fresh {
			instead[t.block]++
		}
	}
	var gone []Thing
	for _, t := range was.of(Check) {
		if t.block == 0 || is.has(Check, t.Text) || is.has(Branch, t.Text) || !is.Names[t.Root] || c.checksNow(is) || asksOnly(t.Text, calls) {
			continue
		}
		about := func(x Thing) bool {
			return slices.ContainsFunc(x.Names, func(n string) bool { return slices.Contains(t.Names, n) })
		}
		if c.gains(Check, about) {
			continue
		}
		if instead[t.block] > 0 {
			instead[t.block]--
			continue
		}
		gone = append(gone, t)
	}
	if len(gone) <= manyChecks {
		for _, t := range gone {
			say(t.Line, "%s does not check %s any more", is.Name, t.Text)
		}
		return
	}
	var texts []string
	for _, t := range gone {
		texts = append(texts, t.Text)
	}
	const shown = 4
	more := ""
	if len(texts) > shown {
		texts, more = texts[:shown], fmt.Sprintf(" and %d more", len(gone)-shown)
	}
	say(gone[0].Line, "%s has lost %d checks: %s%s", is.Name, len(gone), strings.Join(texts, ", "), more)
}

// fewOf: fewer than one check of so many is not worth a word.
const fewOf = 10

func (c *change) weakerTest(was, is *Function, say saying) {
	// A few of very many are easily counted otherwise, or replaced by a better one.
	if !was.Case || (was.Asserts-is.Asserts)*fewOf < was.Asserts || is.Loops > was.Loops || is.Helpers > was.Helpers {
		return
	}
	for _, t := range was.of(Assert) {
		if t.block > 0 {
			n, are := was.Asserts-is.Asserts, "are"
			if n == 1 {
				are = "is"
			}
			say(t.Line, "%s checks less than before: %d of %d checks %s gone", is.Name, n, was.Asserts, are)
			return
		}
	}
}

// lostTests finds tests that are gone while the code they tried is still there.
func (c *change) lostTests(files []diffparse.FileDiff) []Found {
	came := map[string]int{} // new tests by directory
	for id, f := range c.now {
		if c.old[id] == nil && f.Case {
			came[f.Group]++
		}
	}
	gone := map[string][]*Function{}
	code := map[string]bool{} // names of functions that are gone
	for id, f := range c.old {
		switch {
		case c.now[id] != nil:
		case f.Case:
			gone[f.Group] = append(gone[f.Group], f)
		case !f.Test:
			code[last(f.Name)] = true
		}
	}
	var out []Found
	for dir, tests := range gone {
		if came[dir] >= len(tests) {
			continue // renamed, or written anew
		}
		slices.SortFunc(tests, func(x, y *Function) int { return cmp.Or(cmp.Compare(x.path, y.path), cmp.Compare(x.From, y.From)) })
		at := map[string]int{} // the marker of a file
		others := map[string]int{}
		for _, f := range tests {
			needed := slices.ContainsFunc(slices.Collect(maps.Keys(code)), func(n string) bool { return f.Names[n] })
			p, line, _ := diffparse.Follow(files, f.path, f.From)
			if needed || p == "" {
				continue
			}
			if _, again := at[p]; again {
				others[p]++
				continue
			}
			at[p] = len(out)
			out = append(out, Found{p, line, f.Name})
		}
		for p, i := range at {
			switch n := others[p]; n {
			case 0:
				out[i].Text += " is gone, and no new test has come for it"
			case 1:
				out[i].Text += " and 1 more test are gone, and fewer new ones have come"
			default:
				out[i].Text += fmt.Sprintf(" and %d more tests are gone, and fewer new ones have come", n)
			}
		}
	}
	return out
}

// apply makes the new version of a file from the old one.
func apply(src []byte, f diffparse.FileDiff) []byte {
	old := strings.SplitAfter(string(src), "\n")
	var b strings.Builder
	at := 1
	for _, h := range f.Hunks {
		first := h.OldStart
		if h.OldLines == 0 {
			first++ // the hunk comes after this line
		}
		for ; at < first && at <= len(old); at++ {
			b.WriteString(old[at-1])
		}
		for _, l := range h.Lines {
			if l.Kind != diffparse.KindDel {
				b.WriteString(l.Text + "\n")
			}
		}
		at = first + h.OldLines
	}
	for ; at <= len(old); at++ {
		b.WriteString(old[at-1])
	}
	return []byte(b.String())
}

// last is the last name of "a.b.C", "$a->b" and "A::b".
func last(s string) string {
	s = s[strings.LastIndexByte(s, '.')+1:]
	for _, sep := range []string{"->", "::"} {
		s = s[strings.LastIndex(s, sep)+1:]
		s = strings.TrimPrefix(s, sep[1:])
	}
	return s
}
