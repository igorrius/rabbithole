// Package codetools answers questions of a model about the code under review in
// short plain text: signatures and places first, source only on request. Nothing
// here can change anything.
package codetools

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/routes"
)

const (
	maxLines  = 400 // of source in one answer
	maxItems  = 40  // in a list
	maxRoutes = 12
)

// Analysis is the result of a finished code analysis.
type Analysis struct {
	Analyzer analyzer.Analyzer
	Changed  []analyzer.ChangedSymbol
	Tree     routes.Tree
	// Linked tells whether the calls of a symbol are known; nil: by its language.
	Linked func(analyzer.Symbol) bool
}

// linked reports whether calls of a symbol are known.
func (an *Analysis) linked(s analyzer.Symbol) bool {
	if an.Linked != nil {
		return an.Linked(s)
	}
	return lang.OfSymbol(string(s.ID)).Level >= lang.LevelLinks
}

// Tools answers questions about one review.
type Tools struct {
	Files []diffparse.FileDiff
	// Read returns the lines of a file of the head commit.
	Read func(ctx context.Context, path string) ([]string, error)
	// Analysis returns nil until the analysis is ready.
	Analysis func() *Analysis
}

// Input holds the arguments of all tools; each uses its own.
type Input struct {
	Symbol string
	Path   string
	Query  string
	From   int
	To     int
}

// Spec describes a tool to the model.
type Spec struct {
	Name        string
	Description string
	Args        []string // of symbol, path, query, from, to
}

// Specs lists the tools.
var Specs = []Spec{
	{"change", "What the reviewed change consists of: files, changed declarations, and routes from entry points to them. Start here.", nil},
	{"symbol", "Signature and place of a declaration, whether the change touches it, its nearest callers and callees. Takes a full symbol ID or a name such as svc.Service.Create.", []string{"symbol"}},
	{"source", "Source of one declaration with line numbers. Lines added by the change are marked with +.", []string{"symbol"}},
	{"callers", "Everything in the repository that calls or uses a declaration, with places.", []string{"symbol"}},
	{"callees", "Everything in the repository that a declaration calls or uses, with places.", []string{"symbol"}},
	{"routes_to", "How execution reaches a declaration: call paths from entry points such as HTTP routes, commands and main.", []string{"symbol"}},
	{"diff", "The diff of one file or one declaration, old lines included.", []string{"symbol", "path"}},
	{"find", "Declarations whose name contains the query, ignoring case. Use it to look for existing code that already does the same.", []string{"query"}},
	{"similar", "Functions of the repository that look like they do the same as a declaration, by structure, literals and names. These are candidates: compare the source before you claim a repetition.", []string{"symbol"}},
	{"file", "Lines of any text file of the repository, for what is no declaration.", []string{"path", "from", "to"}},
}

// Call runs a tool. Problems the model can solve itself are answers, not errors.
func (t *Tools) Call(ctx context.Context, name string, in Input) (string, error) {
	switch name {
	case "change":
		return t.change(), nil
	case "diff":
		return t.diff(in)
	case "file":
		return t.file(ctx, in)
	}
	if !slices.ContainsFunc(Specs, func(s Spec) bool { return s.Name == name }) {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	an := t.Analysis()
	if an == nil {
		return "The code analysis is not ready. Use change, diff and file for now.", nil
	}
	if name == "find" {
		return find(an, in.Query), nil
	}
	s, problem := lookup(an, in.Symbol)
	if problem != "" {
		return problem, nil
	}
	if name == "callers" || name == "callees" || name == "routes_to" {
		if l := lang.OfSymbol(string(s.ID)); !an.linked(s) {
			return fmt.Sprintf("What calls what is not known in %s code. That says nothing about %s: read the files that may use it.", l.Name, label(s)), nil
		}
	}
	switch name {
	case "symbol":
		return t.symbol(an, s), nil
	case "source":
		return t.source(ctx, s)
	case "similar":
		return similar(an, s), nil
	case "callers":
		return list(an, an.Analyzer.Callers(s.ID), true, "Nothing in the repository calls or uses "+label(s)+"."), nil
	case "callees":
		return list(an, an.Analyzer.Callees(s.ID), false, label(s)+" uses nothing else of the repository."), nil
	default: // routes_to
		return routesTo(an, s), nil
	}
}

// label is the short name people use: svc.Service.Create.
func label(s analyzer.Symbol) string {
	if s.Kind == analyzer.KindHandler || s.Pkg == "" {
		return s.Name
	}
	return path.Base(s.Pkg) + "." + s.Name
}

// lookup finds a symbol by ID or by name, or explains what to try instead.
func lookup(an *Analysis, name string) (analyzer.Symbol, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return analyzer.Symbol{}, "Say which symbol is meant."
	}
	if s, ok := an.Analyzer.Symbol(analyzer.SymbolID(name)); ok {
		if s.Loc.External {
			return s, fmt.Sprintf("%s is outside the repository: %s", name, s.Signature)
		}
		return s, ""
	}
	last := name[strings.LastIndexAny(name, "./)#")+1:]
	candidates := an.Analyzer.Find(last, 1<<20) // all: the package narrows them down below
	var exact []analyzer.Symbol
	for _, s := range candidates {
		if s.Name == name || label(s) == name {
			exact = append(exact, s)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], ""
	case len(exact) > 1:
		return analyzer.Symbol{}, "Several symbols have this name, use a full ID:\n" + describe(exact)
	case len(candidates) > 0:
		return analyzer.Symbol{}, fmt.Sprintf("No symbol is called exactly %q. Similar ones:\n%s", name, describe(candidates))
	}
	return analyzer.Symbol{}, fmt.Sprintf("Nothing is called %q in the repository.", name)
}

func describe(symbols []analyzer.Symbol) string {
	var b strings.Builder
	for i, s := range symbols {
		if i == maxItems {
			fmt.Fprintf(&b, "… and %d more\n", len(symbols)-i)
			break
		}
		fmt.Fprintf(&b, "%s %s %s:%d\n", s.Kind, s.ID, s.Loc.Path, s.Loc.Line)
	}
	return b.String()
}

func find(an *Analysis, query string) string {
	if strings.TrimSpace(query) == "" {
		return "Say what to look for."
	}
	if found := an.Analyzer.Find(strings.TrimSpace(query), 200); len(found) > 0 {
		return describe(found)
	}
	return fmt.Sprintf("Nothing has %q in its name.", query)
}

func (t *Tools) change() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Files (%d):\n", len(t.Files))
	for i, f := range t.Files {
		if i == 4*maxItems {
			fmt.Fprintf(&b, "… and %d more\n", len(t.Files)-i)
			break
		}
		fmt.Fprintf(&b, "%s %s +%d -%d", f.Status, f.Path(), f.Added, f.Deleted)
		if f.OldPath != "" && f.NewPath != "" && f.OldPath != f.NewPath {
			fmt.Fprintf(&b, " (was %s)", f.OldPath)
		}
		b.WriteByte('\n')
	}
	an := t.Analysis()
	if an == nil {
		b.WriteString("\nThe code analysis is not ready: changed declarations and routes are unknown.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\nChanged declarations (%d):\n", len(an.Changed))
	// Production code first: that is what the change is about.
	changed := slices.Clone(an.Changed)
	slices.SortStableFunc(changed, func(a, b analyzer.ChangedSymbol) int { return cmp.Compare(btoi(a.Test), btoi(b.Test)) })
	for i, c := range changed {
		if i == 3*maxItems {
			fmt.Fprintf(&b, "… and %d more\n", len(changed)-i)
			break
		}
		fmt.Fprintf(&b, "%s %s %s %s:%d\n", c.Change, c.Kind, c.ID, c.Loc.Path, c.Loc.Line)
	}
	if names := t.unlinked(an); names != "" {
		fmt.Fprintf(&b, "\nOf %s only declarations are known: no calls, no uses, no routes. That they are missing here is no evidence that there are none.\n", names)
	}
	b.WriteString(repeated(an, changed))
	b.WriteString("\nRoutes to the change (* changed):\n")
	n := 0
	for _, r := range an.Tree.Routes {
		if n == maxItems {
			fmt.Fprintf(&b, "… and %d more\n", len(an.Tree.Routes)+an.Tree.HiddenEntries-n)
			break
		}
		n++
		fmt.Fprintf(&b, "%s: %s\n", r.Entry.Label, firstPath(r.Root))
	}
	return b.String()
}

// Languages lists those of the change in the order in which analyzers know them.
func (t *Tools) Languages() []lang.Language {
	return slices.DeleteFunc(slices.Clone(lang.All()), func(l lang.Language) bool {
		return !slices.ContainsFunc(t.Files, func(f diffparse.FileDiff) bool { return l.Has(f.Path()) })
	})
}

// unlinked names the languages of the change whose calls are not known.
func (t *Tools) unlinked(an *Analysis) string {
	var names []string
	for _, l := range t.Languages() {
		if !an.linked(analyzer.Symbol{ID: analyzer.SymbolID(l.ID + ":"), Loc: analyzer.Location{Path: "a" + l.Extensions[0]}}) {
			names = append(names, l.Name)
		}
	}
	return strings.Join(names, ", ")
}

// maxRepeated limits the candidates for repeated code in the overview of a change.
const maxRepeated = 15

// repeated lists new functions that look like something that is there already.
func repeated(an *Analysis, changed []analyzer.ChangedSymbol) string {
	var b strings.Builder
	n := 0
	for _, c := range changed {
		if c.Change != analyzer.Added || c.Test || n == maxRepeated {
			continue
		}
		like := an.Analyzer.Similar(c.ID, 1)
		if len(like) == 0 {
			continue
		}
		if n++; n == 1 {
			b.WriteString("\nNew functions that look like others (candidates for repeated code, compare the source before you claim it):\n")
		}
		fmt.Fprintf(&b, "%s ~ %s %s:%d (%.0f%%)\n", c.ID, like[0].Symbol.ID, like[0].Symbol.Loc.Path, like[0].Symbol.Loc.Line, 100*like[0].Score)
	}
	return b.String()
}

func similar(an *Analysis, s analyzer.Symbol) string {
	like := an.Analyzer.Similar(s.ID, 8)
	if len(like) == 0 {
		return "Nothing in the repository looks like " + label(s) + "."
	}
	var b strings.Builder
	for _, l := range like {
		fmt.Fprintf(&b, "%.0f%% %s %s %s:%d\n", 100*l.Score, l.Symbol.ID, l.Symbol.Signature, l.Symbol.Loc.Path, l.Symbol.Loc.Line)
	}
	return b.String()
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// firstPath follows the first child down to the last change on the way.
func firstPath(n routes.Node) string {
	var parts []string
	for {
		name := label(n.Symbol)
		if n.Change != "" {
			name += "*"
		}
		parts = append(parts, name)
		if len(n.Children) == 0 {
			return strings.Join(parts, " → ")
		}
		n = n.Children[0]
	}
}

func (t *Tools) changeOf(an *Analysis, id analyzer.SymbolID) *analyzer.ChangedSymbol {
	for i := range an.Changed {
		if an.Changed[i].ID == id {
			return &an.Changed[i]
		}
	}
	return nil
}

func (t *Tools) symbol(an *Analysis, s analyzer.Symbol) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n%s\n%s:%d-%d\n", s.Kind, s.ID, s.Signature, s.Loc.Path, s.Loc.Line, s.Loc.EndLine)
	if c := t.changeOf(an, s.ID); c != nil {
		fmt.Fprintf(&b, "%s in this change\n", c.Change)
	} else {
		b.WriteString("not changed\n")
	}
	for _, part := range []struct {
		title string
		edges []analyzer.Edge
		from  bool
	}{{"called by", an.Analyzer.Callers(s.ID), true}, {"calls", an.Analyzer.Callees(s.ID), false}} {
		if len(part.edges) == 0 {
			continue
		}
		const few = 12
		fmt.Fprintf(&b, "\n%s (%d):\n%s", part.title, len(part.edges), edges(an, part.edges[:min(few, len(part.edges))], part.from))
		if len(part.edges) > few {
			b.WriteString("…\n")
		}
	}
	return b.String()
}

func edges(an *Analysis, list []analyzer.Edge, from bool) string {
	var b strings.Builder
	for _, e := range list {
		far := e.To
		if from {
			far = e.From
		}
		test := ""
		if s, ok := an.Analyzer.Symbol(far); ok && s.Test {
			test = " [test]"
		}
		when := ""
		if e.When != "" {
			when = ", " + e.When
		}
		fmt.Fprintf(&b, "%s (%s%s) %s:%d%s\n", far, e.Kind, when, e.Site.Path, e.Site.Line, test)
	}
	return b.String()
}

func list(an *Analysis, all []analyzer.Edge, from bool, none string) string {
	if len(all) == 0 {
		return none
	}
	return fmt.Sprintf("%d:\n%s", len(all), edges(an, all, from))
}

func (t *Tools) source(ctx context.Context, s analyzer.Symbol) (string, error) {
	lines, err := t.Read(ctx, s.Loc.Path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n%s", s.Loc.Path, t.numbered(s.Loc.Path, lines, max(s.Loc.StartLine, 1), s.Loc.EndLine)), nil
}

func (t *Tools) file(ctx context.Context, in Input) (string, error) {
	if in.Path == "" {
		return "Say which file is meant.", nil
	}
	lines, err := t.Read(ctx, in.Path)
	if err != nil {
		return in.Path + " cannot be read in the reviewed commit.", nil
	}
	from := max(in.From, 1)
	to := in.To
	if to == 0 {
		to = from + maxLines - 1
	}
	return fmt.Sprintf("%s, %d lines\n%s", in.Path, len(lines), t.numbered(in.Path, lines, from, to)), nil
}

// numbered prints lines from..to; added ones are marked.
func (t *Tools) numbered(file string, lines []string, from, to int) string {
	added := map[int]bool{}
	for _, f := range t.Files {
		if f.NewPath != file {
			continue
		}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == diffparse.KindAdd {
					added[l.NewNo] = true
				}
			}
		}
	}
	to = min(to, len(lines))
	last := min(to, from+maxLines-1)
	var b strings.Builder
	for n := from; n <= last; n++ {
		mark := ' '
		if added[n] {
			mark = '+'
		}
		fmt.Fprintf(&b, "%d %c %s\n", n, mark, lines[n-1])
	}
	if last < to {
		fmt.Fprintf(&b, "… up to line %d; read the rest with file\n", to)
	}
	return b.String()
}

func (t *Tools) diff(in Input) (string, error) {
	var hunks []string
	file := in.Path
	if in.Symbol != "" {
		an := t.Analysis()
		if an == nil {
			return "The code analysis is not ready. Ask for the diff of a file.", nil
		}
		// Deleted symbols exist only in the change.
		c := t.changeOf(an, analyzer.SymbolID(strings.TrimSpace(in.Symbol)))
		if c == nil {
			s, problem := lookup(an, in.Symbol)
			if problem != "" {
				return problem, nil
			}
			if c = t.changeOf(an, s.ID); c == nil {
				return label(s) + " is not part of the change.", nil
			}
		}
		file, hunks = c.Loc.Path, c.HunkIDs
	}
	if file == "" {
		return "Say which file or symbol is meant.", nil
	}
	var b strings.Builder
	for _, f := range t.Files {
		if f.NewPath != file && f.OldPath != file {
			continue
		}
		fmt.Fprintf(&b, "%s %s\n", f.Status, f.Path())
		for _, h := range f.Hunks {
			if hunks != nil && !slices.Contains(hunks, h.ID) {
				continue
			}
			b.WriteString(h.Header + "\n")
			for _, l := range h.Lines {
				b.WriteString(map[diffparse.LineKind]string{diffparse.KindAdd: "+", diffparse.KindDel: "-", diffparse.KindCtx: " "}[l.Kind] + l.Text + "\n")
			}
		}
	}
	if b.Len() == 0 {
		return file + " is not part of the change.", nil
	}
	return b.String(), nil
}

// routesTo climbs callers to entry points; each step is the shortest one.
func routesTo(an *Analysis, s analyzer.Symbol) string {
	entries := map[analyzer.SymbolID]analyzer.Entry{}
	for _, e := range an.Analyzer.EntryPoints() {
		entries[e.Symbol] = e
	}
	next := map[analyzer.SymbolID]analyzer.SymbolID{s.ID: ""}
	var out, tests []string
	more := 0
	for queue := []analyzer.SymbolID{s.ID}; len(queue) > 0; queue = queue[1:] {
		id := queue[0]
		if e, ok := entries[id]; ok {
			switch {
			case e.Kind == analyzer.EntryTest:
				tests = append(tests, e.Label)
			case len(out) == maxRoutes:
				more++
			default:
				var parts []string
				for at := id; at != ""; at = next[at] {
					sym, _ := an.Analyzer.Symbol(at)
					parts = append(parts, label(sym))
				}
				out = append(out, e.Label+": "+strings.Join(parts, " → "))
			}
		}
		for _, e := range an.Analyzer.Callers(id) {
			if _, entry := entries[id]; entry && e.Kind == analyzer.EdgeRef {
				continue // registered there, not called
			}
			if _, seen := next[e.From]; !seen {
				next[e.From] = id
				queue = append(queue, e.From)
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "No entry point leads to "+label(s)+".")
	}
	if more > 0 {
		out = append(out, fmt.Sprintf("… and %d more", more))
	}
	if n := len(tests); n > 0 {
		out = append(out, fmt.Sprintf("%d tests reach it, for example %s.", n, strings.Join(tests[:min(n, 5)], ", ")))
	}
	return strings.Join(out, "\n")
}
