# Languages, stage 2: structure — Implementation Plan

> **For agentic workers:** implement task by task, tick the checkboxes.

**Goal:** Level 1 (structure) for TypeScript/JavaScript, Python, Rust, Java, C# and PHP, next to Go in the same review.

**Architecture:** `internal/syntax` parses one file with a tree-sitter grammar and reads declarations, features and fragments from it, driven by a description of the language. `analyzer/structure` is an `Analyzer` over `codeindex` for any language that has only that. `analyzer/several` joins the analyzers of a review and asks the one whose file or symbol it is.

**Tech stack:** gotreesitter v0.59.0 (pure Go, MIT), CodeMirror language packages in the page.

**Spec:** `docs/superpowers/specs/2026-12-16-languages-design.md`, §4–§7, §9 stage 2, §10.

## Global constraints

- IDs of Go symbols do not change. Others are `<language>:<path>#<name>`, such as `ts:web/src/orders/api.ts#createOrder`.
- Level 1 has no edges at all, not even probable ones. "Nobody calls it" and "no test reaches it" stay silent there.
- The level is visible: in the routes panel and in the settings.
- A language is experimental until it was tried on a real repository.
- Only languages the change touches are started. A language that fails does not spoil the others, and Go does not wait for them.
- No CGO. Import the packages of single grammars (`grammars/typescript`), never `grammars` itself, which embeds all 206.
- Nothing has to be installed, and no code of the project runs.
- A language is added in `internal/lang` (data), `internal/syntax` (grammar and node names) and the color table of the page, nowhere else.

## Review focus

- A file with broken syntax: what could be read is shown, the rest is text; no crash, no endless parse.
- Minified or generated files of megabytes: skipped with a limit, the diff still opens.
- Two declarations with one name (overloads in Java and C#, a getter and a setter): both can be reached, IDs differ and stay stable.
- Non-ASCII text before a name: columns are bytes, as in Go.
- A change without any Go file, and one with a language that is not known.

## Task 1: `internal/syntax`

**Files:** `internal/syntax/{syntax,read,fragment}.go`, `internal/syntax/{typescript,python,rust,java,csharp,php}.go`, tests; `internal/lang/lang.go`.

**Produces:**
- `func For(languageID, path string) (*Grammar, bool)`
- `func (g *Grammar) Read(path string, src []byte) (*codeindex.File, error)`
- `func (g *Grammar) Fragments(src []byte, from, to analyzer.Place) []analyzer.Fragment`
- `func (g *Grammar) Declared(src []byte, line int) (analyzer.Declared, bool)`
- `lang.Language` gets `Level int` (1–3) and `Experimental bool`; `lang.All()` lists the new languages.

- [x] Failing table test per language: the same small service (an entry, two calls deep, an interface, a test) gives the expected names, kinds, lines with doc comment, signatures and `Test`.
- [x] Failing tests of the review focus: broken syntax, a file over the limit, overloads, a name after non-ASCII text.
- [x] Grammar descriptions: which nodes are functions, methods, types, constants, branches, names, bodies. TypeScript also reads `const f = () => …` as a function, and `.tsx`/`.jsx` use the grammar with JSX.
- [x] `Read` with features for similarity and `FactBranches`; a parser is not shared between goroutines.
- [x] `Fragments` and `Declared` with the kinds that `analyzer.Fragment` lists.
- [x] Measure the size of the program before and after: 27.5 and 38.5 MB, the download 10.9 and 15.5 MB.

## Task 2: `analyzer/structure`

**Files:** `internal/analyzer/structure/structure.go`, `structure_test.go`; `internal/analyzer/analyzer.go` (`ModeStructure`), `internal/lang/langtest/`.

**Produces:** `func New(l lang.Language) *Analyzer`, which implements `analyzer.Analyzer` and `analyzer.Measuring` over `*codeindex.Index`.

- [x] Failing tests: changed, added, deleted and moved functions; similar code; search by name; no edges; `Untested` is never true.
- [x] `Source.BaseFiles` takes the language's files: the filter in `gitSource` comes from `lang`, not from `.go`.
- [x] Parse in parallel; skip `node_modules`, `vendor`, `dist`, `target` and hidden directories.
- [ ] `langtest.Run(t, language)`: moved to stage 3, where a second language reaches level 2. Until then one table in `internal/syntax` holds every language to the same checks.

## Task 3: several languages in one review

**Files:** `internal/analyzer/several/several.go`, tests; `internal/server/analysis.go`, `cmd/rabbithole/main.go`, `internal/codeindex/resolve.go`.

**Produces:** `func New(parts []Part) *Analyzer`, `type Part struct { Language lang.Language; Analyzer analyzer.Analyzer }`; `analyzer.Status` gets `Languages []LanguageStatus` with language, level, mode, state, problems.

- [x] Failing tests: a question goes to the owner of the path or ID; lists are merged (entries, changed symbols, markers, `Find`); one part fails or panics and the other still answers.
- [x] Optional interfaces (`Marking`, `Reaching`, `Mentioning`, `Prober`, `Keeper`) pass through to the parts that have them.
- [x] Only languages of the changed files are started.
- [x] `Source.Files` gives languages without a tool their files; only Go needs the exported commit.
- [x] A review with Go alone gives the same result as before: compare with the released version on three repositories, as in stage 1.

## Task 4: the page

**Files:** `web/src/diff/colors.ts`, `web/src/languages.ts`, the routes panel, a "Languages" page of the settings, `web/e2e/layout.e2e.ts`.

- [x] Colors for the new languages. They are part of the page: it comes from this computer, so loading them later saves nothing.
- [x] Where a language has no calls, the panels say so in place of an empty list: "Structure only: calls of TypeScript are not known yet".
- [x] Settings › Languages: name, level, experimental, what is missing.
- [x] Layout and behavior tests in the browser with a change in Go and TypeScript.

## Task 5: the guide

**Files:** `internal/guidance/prompts.go`, `internal/codetools/codetools.go`, tests.

- [x] Prompts name the languages of the change instead of "a Go change", and the level of each: missing calls are no evidence that there are none.
- [x] `promptVersion` of the changed kinds goes up, but the text for a change in Go alone stays the same, so that saved answers remain valid where that is possible.

## Task 6: check and release

- [x] Noise: read the results on real repositories in TypeScript; for the others on code found on this computer: 4,000 files each of Rust and PHP, 3,100 of Python, about a dozen each of Java and C#.
- [x] Time of the first run on 1,200 files next to Go: 1.6 s on one core for 1,165 files; with Go the whole takes as long as before.
- [x] README, CLAUDE.md, status line of the spec.
- [x] Pull request, merge, next free version.
