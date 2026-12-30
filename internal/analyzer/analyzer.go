// Package analyzer defines what the review needs to know about code: symbols,
// the edges between them, entry points and navigation. Implementations are
// language-specific and live in subpackages.
//
// Every type here is plain data without source text: (head sha, SymbolID) is a
// stable handle for top-level symbols, and source is fetched separately.
package analyzer

import (
	"context"
	"slices"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/entries"
)

// SymbolID identifies a declaration. Those of Go are "<pkgpath>.Func",
// "<pkgpath>.(Recv).Method" or "<pkgpath>.Name"; all others begin with the ID of
// their language: "ts:web/src/api.ts#load".
type SymbolID string

// Kind of a symbol.
type Kind string

const (
	KindFunc    Kind = "func"
	KindMethod  Kind = "method"
	KindType    Kind = "type"
	KindVar     Kind = "var"
	KindConst   Kind = "const"
	KindHandler Kind = "handler" // function literal registered as an entry point
	KindField   Kind = "field"
	KindLocal   Kind = "local"
	KindPackage Kind = "package" // an imported package; Pkg is its path, Name is how the file calls it
)

// Location is a place in the head commit. Path is repo-relative with "/"; lines
// are 1-based, Col is a 1-based byte column. StartLine includes the doc comment.
type Location struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Col       int    `json:"col"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	// External: not in the repository. Path is then a library path, see
	// LibraryPrefix, or "" if there is no source, as for built-in types.
	External bool `json:"external,omitempty"`
}

// LibraryPrefix starts paths of files outside the repository, such as
// "lib:github.com/x/y@v1.2.0/z.go" and "lib:std/net/http/server.go".
const LibraryPrefix = "lib:"

// Declared is what the source says about one declaration. Lines include its comment.
type Declared struct {
	From, To int
	Doc      string
}

// Span is an identifier in a file; columns are 1-based bytes, End is exclusive.
type Span struct {
	Line int `json:"line"`
	Col  int `json:"col"`
	End  int `json:"end"`
}

// Symbol is a declaration.
type Symbol struct {
	ID        SymbolID `json:"id"`
	Name      string   `json:"name"` // "Create", or "Service.Create" for methods
	Pkg       string   `json:"pkg"`
	Signature string   `json:"signature"`
	Kind      Kind     `json:"kind"`
	Loc       Location `json:"loc"`
	Test      bool     `json:"test,omitempty"`
	AliasOf   SymbolID `json:"aliasOf,omitempty"` // the type a type alias stands for
}

// Change of a symbol between base and head.
type Change string

const (
	Added    Change = "added"
	Modified Change = "modified"
	Deleted  Change = "deleted"
)

// ChangedSymbol is a symbol touched by the diff. Deleted symbols have their base location.
type ChangedSymbol struct {
	Symbol
	Change  Change   `json:"change"`
	HunkIDs []string `json:"hunkIds"`
}

// EdgeKind says how one symbol reaches another.
type EdgeKind string

const (
	EdgeCall    EdgeKind = "call"    // static call
	EdgeDynamic EdgeKind = "dynamic" // call through an interface or function value
	EdgeRef     EdgeKind = "ref"     // function used as a value
	EdgeUse     EdgeKind = "use"     // type, variable or constant used
)

// Edge between two symbols; Site is the place in From.
type Edge struct {
	From SymbolID `json:"from"`
	To   SymbolID `json:"to"`
	Kind EdgeKind `json:"kind"`
	Site Location `json:"site"`
	// When says under which conditions the place runs, such as "if err != nil".
	When string `json:"when,omitempty"`
}

// Similar is a declaration that looks like another one.
type Similar struct {
	Symbol Symbol  `json:"symbol"`
	Score  float64 `json:"score"` // 1: the same but for names
}

// EntryKind of an entry point: the ID of the module that has found it, or one of these.
type EntryKind string

const (
	EntryMain      EntryKind = "main"
	EntryExported  EntryKind = "exported"
	EntryTest      EntryKind = "test"
	EntryUnreached EntryKind = "unreached"
)

// Entry is a place where execution enters the code. Site is where it is registered.
type Entry struct {
	Symbol SymbolID  `json:"symbol"`
	Kind   EntryKind `json:"kind"`
	Tag    string    `json:"tag"` // the kind in a word, for people
	Label  string    `json:"label"`
	Site   Location  `json:"site"`
}

// Mode tells how complete the analysis is.
type Mode string

const (
	ModeFull    Mode = "full"
	ModePartial Mode = "partial" // some packages do not type-check
	ModeAST     Mode = "ast"     // declarations only, no graph
	// ModeStructure: no more than declarations is known of the languages of the change.
	ModeStructure Mode = "structure"
)

// Problem explains an incomplete analysis.
type Problem struct {
	Package string `json:"package"`
	Message string `json:"message"`
	// Kind tells apart what is no broken code; "" for the rest.
	Kind ProblemKind `json:"kind,omitempty"`
}

// Broken reports whether some of the problems are in the code itself, and not only in
// what could be followed or is installed on this computer.
func Broken(problems []Problem) bool {
	return slices.ContainsFunc(problems, func(p Problem) bool { return p.Kind == "" })
}

// ProblemKind says what a problem is about.
type ProblemKind string

// Kinds of problems that people read about in other words than of broken code.
const (
	ProblemCalls     ProblemKind = "calls"     // some could not be followed
	ProblemLibraries ProblemKind = "libraries" // missing on this computer, or not those the code asks for
	ProblemProgram   ProblemKind = "program"   // of a language is not installed; Package is the language
)

// Status is the outcome of Load.
type Status struct {
	Mode     Mode      `json:"mode"`
	Problems []Problem `json:"problems"`
	// Unseen are places that register a handler which could not be found, as when a
	// library is wrapped. They have no Symbol.
	Unseen []Entry `json:"unseen,omitempty"`
	// Failed are entry point modules that did not finish, with the reason.
	Failed map[EntryKind]string `json:"failed,omitempty"`
	Cached bool                 `json:"cached,omitempty"` // taken from an earlier run
	// Languages are those of the change that have been analyzed.
	Languages []LanguageStatus `json:"languages,omitempty"`
}

// LanguageStatus is the outcome for one language of a change that may have several.
type LanguageStatus struct {
	ID    string `json:"id"` // see package lang
	Mode  Mode   `json:"mode"`
	Error string `json:"error,omitempty"` // nothing is known of its files then
}

// Stages of Load, in order. StageCache may be missing, or the only one. With several modules Load and Check alternate.
const (
	StageCache  = "cache"  // looking for the result of an earlier run
	StageExport = "export" // reading the head commit
	StageLoad   = "load"   // listing packages, downloading missing modules
	StageCheck  = "check"  // type-checking packages; the only one that counts
	StageGraph  = "graph"  // building the call graph
)

// Progress of Load. Total is 0 when the amount of work is unknown.
type Progress struct {
	Stage       string
	Done, Total int
}

// Source provides the reviewed commits.
type Source interface {
	// Export writes the head commit into dir.
	Export(ctx context.Context, dir string) error
	// Files returns files of the head commit by repo-relative path.
	Files(ctx context.Context, want func(path string) bool) (map[string][]byte, error)
	// BaseFiles returns files located directly in dir of the base commit, by repo-relative path.
	BaseFiles(ctx context.Context, dir string, want func(path string) bool) (map[string][]byte, error)
}

// Selective is an Analyzer that leaves out languages a change does not touch. It is
// told of the change before Load.
type Selective interface {
	Touched(files []diffparse.FileDiff)
}

// TreeSource is a Source that can tell what the head commit contains.
type TreeSource interface {
	Source
	// Tree returns the same string only for the same files.
	Tree(ctx context.Context) (string, error)
}

// Keeper is an Analyzer that can keep its results for later runs. Keep is called
// once Load has succeeded; it may run next to the other methods.
type Keeper interface {
	Keep(ctx context.Context)
}

// Place in a source file; columns are 1-based bytes.
type Place struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Fragment is a whole piece of syntax. To is the place after its end.
type Fragment struct {
	Kind string `json:"kind"` // "name", "call", "expression", "statement", "statements", "signature", "declaration" or "function"
	From Place  `json:"from"`
	To   Place  `json:"to"`
	// Name is where the name it is about starts: the called function of a call.
	// Zero if there is none.
	Name Place `json:"name"`
}

// Analyzer answers questions about the head commit. Load must succeed first;
// afterwards all methods are safe for concurrent use.
type Analyzer interface {
	Load(ctx context.Context, src Source, progress func(Progress)) (Status, error)
	ChangedSymbols(ctx context.Context, files []diffparse.FileDiff) ([]ChangedSymbol, error)
	Symbol(id SymbolID) (Symbol, bool)
	// At returns the innermost declaration or handler around a line.
	At(path string, line int) (Symbol, bool)
	// Find returns up to limit declarations whose name contains the query, ignoring
	// case; the closest matches and production code come first.
	Find(query string, limit int) []Symbol
	// Resolve finds what a name written in a text about the symbol near stands for;
	// near may be empty. Several results are equally good matches.
	Resolve(name string, near SymbolID) []Symbol
	// Fragments returns the whole pieces of syntax around a place or a selection in
	// a source, the smallest first. The path tells the language. It does not need Load.
	Fragments(path string, src []byte, from, to Place) []Fragment
	EntryPoints() []Entry
	Callers(id SymbolID) []Edge
	Callees(id SymbolID) []Edge
	// TypeUses returns the types of the repository a type declaration mentions.
	// Callees does not list them: control does not flow through declarations.
	TypeUses(id SymbolID) []Edge
	// Definition resolves the identifier at a position of the head commit.
	Definition(path string, line, col int) (Symbol, bool)
	// Library returns the file on this computer behind a library path. Only files
	// the reviewed code refers to are known.
	Library(path string) (file string, ok bool)
	// Declared finds the declaration whose name is on a line of a source. It does
	// not need Load.
	Declared(path string, src []byte, line int) (Declared, bool)
	// Occurrences returns every place of the file that names the same thing as the
	// identifier at a position, that one and the declaration included, in order.
	Occurrences(path string, line, col int) []Span
	// Similar returns up to limit functions that look like they do the same as id,
	// the most alike first. They are candidates: the code has to be compared.
	Similar(id SymbolID, limit int) []Similar
	// References returns up to limit uses of a symbol and their total number.
	References(id SymbolID, limit int) (locs []Location, total int)
}

// Outlining is an Analyzer that lists what a single source declares.
type Outlining interface {
	// Outline returns the declarations with their lines; nil if nothing is known of
	// the language. It does not need Load.
	Outline(path string, src []byte) []Symbol
}

// MarkerKind is something a reviewer easily overlooks, see Marker.
type MarkerKind struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`
}

// Marker is a place in the change that is worth a look. It is found by rules, not by a model.
type Marker struct {
	Kind string // ID of a MarkerKind
	Path string
	Line int
	Text string
	// Places are for comparison: code that still uses what has changed as before, or
	// that does what the marked code leaves out.
	Places []Edge
}

// Marking is an Analyzer that finds markers.
type Marking interface {
	MarkerKinds() []MarkerKind
	// Markers returns those of a change, ordered by place. changed is what
	// ChangedSymbols has returned for the same files.
	Markers(ctx context.Context, files []diffparse.FileDiff, changed []ChangedSymbol) ([]Marker, error)
}

// Measure tells how much there is to a declaration.
type Measure struct {
	Branches int
	// Untested: no test reaches it. It is false if that cannot be told.
	Untested bool
	// Touches are sensitive subjects, such as "money".
	Touches []string
}

// Measuring is an Analyzer that can measure changed declarations.
type Measuring interface {
	Measures(changed []ChangedSymbol) map[SymbolID]Measure
}

// Effect is something a piece of code does outside of the program, such as "writes orders".
type Effect struct {
	// Kind is "database", "service", "message", "cache", "file", "program", "setting",
	// "mail" or "library".
	Kind string `json:"kind"`
	Text string `json:"text"`
	// At is the function that does it, Line the place in it.
	At   Symbol `json:"at"`
	Line int    `json:"line"`
}

// Reaching is an Analyzer that knows what code does outside of the program.
type Reaching interface {
	// Effects returns what a function does itself and through the code it calls, the
	// nearest first, each once.
	Effects(id SymbolID) []Effect
}

// Spot is a line of a declaration.
type Spot struct {
	Symbol SymbolID `json:"symbol"`
	Path   string   `json:"path"`
	Line   int      `json:"line"`
}

// Check is a place that compares a value or parses it.
type Check struct {
	Spot
	Text string `json:"text"` // as the code has it
	// Weak: it only tells whether there is something at all.
	Weak bool `json:"weak,omitempty"`
}

// Flow is the way of a value from a request into an SQL statement.
type Flow struct {
	Entry SymbolID `json:"entry"` // what handles the request
	Value string   `json:"value"` // as the client calls it, "" for all of what was sent
	// Kind is "number", "date" and the like for what cannot be any text, else "".
	Kind string `json:"kind,omitempty"`
	// Text: it becomes a part of the statement itself, not a value given along with it.
	Text bool   `json:"text,omitempty"`
	SQL  string `json:"sql"` // what the statement does: "writes orders"
	// Steps are where the value is read, the calls it is passed to, and the statement.
	Steps  []Spot  `json:"steps"`
	Checks []Check `json:"checks"` // on the way there
	// Ruled: a tag of its field says what is allowed.
	Ruled bool `json:"ruled,omitempty"`
	// InPath: it is a part of the address, so it says what the request is about.
	InPath bool `json:"inPath,omitempty"`
}

// Tracing is an Analyzer that follows what users send.
type Tracing interface {
	// Traces is false if it cannot tell of this code, so that no flows mean nothing.
	Traces() bool
	// Flows returns those of the whole commit, by entry point.
	Flows() []Flow
}

// Use is a place where something declared elsewhere is mentioned.
type Use struct {
	Symbol Symbol
	Line   int
}

// Implements says that a type implements an interface that everyone knows, such as error.
type Implements struct {
	Line      int    `json:"line"`
	Type      string `json:"type"`
	Interface string `json:"interface"`
	Methods   string `json:"methods"` // what the interface asks for, one per line
}

// Implementing is an Analyzer that knows the interfaces of the standard library.
type Implementing interface {
	// Implements lists the types of a file that implement them, in order.
	Implements(path string) []Implements
}

// Implemented is an interface of the repository, or a method of one, with what
// implements it.
type Implemented struct {
	Symbol Symbol
	By     []Symbol // never empty
}

// Fulfilling is an Analyzer that knows what implements the interfaces of the code.
type Fulfilling interface {
	// Implementations returns the types that implement an interface, or the methods
	// that implement a method of one; production code comes first. None means that
	// there are none in the code that was read, an error that it cannot be told.
	Implementations(id SymbolID) ([]Symbol, error)
	// Implemented lists the interfaces of a file and their methods that something
	// implements, by place, as far as that is known without looking for it.
	Implemented(path string) []Implemented
}

// Mentioning is an Analyzer that lists what code mentions.
type Mentioning interface {
	// Mentions returns what the lines from..to of a file mention, libraries included,
	// in order. Local variables are left out.
	Mentions(path string, from, to int) []Use
	// Functions returns all functions, methods and handlers of the repository.
	Functions() []Symbol
}

// Prober is an Analyzer that can try entry point modules.
type Prober interface {
	// Probe type-checks the head commit again: after Load nothing is left to
	// collect facts from. It does not change the analyzer.
	Probe(ctx context.Context, src Source) (Probe, error)
}

// Probe answers to modules that are being written. It is safe for concurrent use.
type Probe interface {
	Facts(entries.Interests) entries.Facts
	// Try returns what a module finds, and the places where it is not certain what runs.
	Try(entries.Module) (found, unseen []Entry, err error)
}
