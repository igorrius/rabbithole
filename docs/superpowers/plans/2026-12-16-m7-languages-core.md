# Language modules, stage 1: the core — Implementation Plan

> **For agentic workers:** implement task by task with superpowers:executing-plans. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Separate what every language needs from what only Go needs, without any change a reviewer could see.

**Architecture:** `internal/codeindex` holds what a language has read of a commit (declarations, names, edges, entry points, findings), packs it for the cache and answers all questions that only need the index. `goanalyzer.Analyzer` embeds it and keeps what needs `go/*`. `internal/lang` describes languages as data; the server and the page ask it instead of comparing with `.go`.

**Tech Stack:** Go standard library; no new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-16-languages-design.md` (§3, §5, stage 1 in §9)

## Global Constraints

- Routes, markers, measures, effects, entry points and behavior are identical before and after, on rabbithole and two services.
- Indexing is at most 10 % slower.
- `SymbolID` of Go does not change: answers of the guide are kept under it.
- `codeindex` imports neither `go/*` nor `golang.org/x/tools`.
- No migration of the database; the key of a saved index contains the hash of the program, so old ones are not read.

## Review Focus

- A review opened from the saved index answers like a fresh one: `TestCacheKeepsEverything` in `goanalyzer` goes on comparing both.
- A change without files of a known language: no analysis starts, the page says why.
- `--no-analysis`: files still have their language, so colors stay.
- A change of `.go` files in `testdata` or `vendor`: as before, they are no declarations.
- A page that is open while the program is updated gets no list of languages from the old one: it must not fail.

### Task 1: Reference of the old behavior

**Files:** a throwaway command outside the commit.

- [x] Dump symbols with callers, callees, similar and effects, plus changed symbols, routes, markers, measures and behavior, as sorted JSON for three repositories.
- [x] Run it twice with the old code: the output must be the same, or the differences must be known.

### Task 2: `internal/codeindex`

**Files:**
- Create: `internal/codeindex/{index,names,resolve,graph,effects,similar,neighbors,use,changed,snapshot}.go`
- Modify: `internal/analyzer/goanalyzer/*.go`
- Test: the tests of `goanalyzer` stay as they are but for names; `internal/codeindex/index_test.go`

**Interfaces (produces):**
- `type Decl struct { Sym analyzer.Symbol; Start, End int; Features []uint32; Facts []Fact }`
- `type Index struct` with `Files`, `Syms`, `Idents`, `Extra`, `Refs`, `Aliases`, `Libs`, `Callees`, `Callers`, `TypeUses`, `Entries`, `Found`, `Status`
- The methods of `analyzer.Analyzer` that need nothing else, and those of `Measuring`, `Reaching` and `Mentioning`
- `(*Index) Encode() ([]byte, error)`, `Decode([]byte) (*Index, error)`
- `Changed(head, base *Index, files []diffparse.FileDiff) []analyzer.ChangedSymbol`

- [x] Write a test that builds an `Index` by hand for an invented language (files `a.x`, `b.x`), packs and unpacks it, and asks for callers, definition, effects and changed symbols.
- [x] Give the types exported names inside `goanalyzer`, move them, then the methods.
- [x] `go test ./...`; compare with the reference.

### Task 3: `internal/lang`

**Files:**
- Create: `internal/lang/lang.go`, `internal/lang/lang_test.go` (with the guard), `web/src/languages.ts`, `web/src/diff/colors.ts`
- Modify: `internal/server/{analysis,api,fragment,outside}.go`, `internal/outside/settings.go`, `cmd/rabbithole/main.go`, the files of `web/src` that mention `.go`

**Interfaces (produces):**
- `type Language struct { ID, Name string; Extensions, Tests []string; Settings string }`
- `func Of(path string) (Language, bool)`, `func Known(path string) bool`, `func All() []Language`, `func (Language) Has(path string) bool`, `func (Language) IsTest(path string) bool`
- `GET /api/review` gets `languages`; `web/src/languages.ts` has `languageOf(path)`, `isCode(path)` and `isTest(path)`

- [x] Test `Of` and `IsTest`; the guard test fails when `server`, `guidance`, `routes`, `behavior` or `risk` contain `".go"`.
- [x] Replace the comparisons, in Go and in the page.
- [x] `go test ./...`, `npm test`, `make build`, `npm run e2e`.

### Task 4: Compare and release

- [x] The reference of all three repositories is identical; the time of indexing is within 10 %.
- [ ] Pull request, merge, next free version.

One analyzer for several languages at once (§5.5) comes with the second language in stage 2: with Go alone nothing could prove it right. So do the names of languages in the prompts of the guide.
