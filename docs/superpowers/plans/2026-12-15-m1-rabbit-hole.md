# M1 — Rabbit Hole Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

> Status: **approved** (15.12.2026), inline execution.

**Goal:** The reviewer sees from which entry points execution reaches the changed code, dives along those routes, jumps to definitions and usages, reads the surrounding unchanged code in place, and always knows the way back.

**Architecture:** `gitx` exports the head commit into a temporary directory; `goanalyzer` loads it once (`go/packages` → SSA → VTA) into an in-memory symbol graph, then the directory is deleted. `routes` turns graph + changed symbols into a pruned tree, using only the `Analyzer` interface. The server analyzes in the background and reports progress over SSE; the M0 UI works from the first second, and routes, annotations and navigation appear when ready.

**Tech Stack:** Go 1.27, `golang.org/x/tools` v0.54 (`go/packages`, `go/ssa`, `go/callgraph/vta`); existing React 19 + CodeMirror 6, vitest. No new frontend dependencies.

**Spec:** `docs/superpowers/specs/2026-12-15-rabbithole-design.md` (§3, §4, §5, §6.2, §6.6, §8 M1, §9)

## What the prototype showed

A throwaway prototype was run before writing this plan (8 cores, Go 1.27).

| Question | Result |
|---|---|
| Speed on `x/tools` (247k lines, 551 packages incl. tests) | load 12 s with a cold build cache, 0.7 s warm; SSA 0.3 s; VTA 1.1 s; about 600 MB memory |
| Next commit, exported to a new directory | 11 s again without `-trimpath`, **0.9 s with it** |
| Interface call `h.S.Save()` with two implementations | VTA finds only the one actually injected |
| Handler passed as a value (`mux.HandleFunc("…", h.Create)`), callback into the stdlib (`once.Do(func…)`) | **No call edge.** "ref" edges and entry-point patterns have to cover these |
| One broken package | Its SSA is skipped, the rest is fine. An unresolvable import also marks every dependent package ill-typed (5 of 6 in the fixture), but identifiers that did resolve keep their type info |

## Deviations from the spec

1. **Temporary export instead of `git worktree --detach`** (§6.1, marked as a proposal). `git worktree add` writes to the user's `.git/worktrees` and runs their `post-checkout` hook, which contradicts "never modifies the user's repo". `read-tree` + `checkout-index` with a private `GIT_INDEX_FILE` leaves no trace.
2. **The base commit is parsed, not analyzed.** It is needed only to name deleted and modified declarations, so AST is enough and analysis costs half as much.
3. **`go 1.24` → `go 1.27`** in `go.mod` (Igor: use the latest). `x/tools` v0.54 needs at least 1.26. Older `x/tools` cannot be relied on to read export data from newer Go releases.
4. **`Similar` is left out of `Analyzer`** until M3, where it gets its first caller.

## Out of scope for M1

Flow panel, branch conditions on edges, similar code and `.rabbithole.yaml` (M3); AI (M2); opening stdlib/dependency sources (F12 shows the signature only); navigation from deleted lines; re-anchoring comments by symbol after a push; consumer/worker entry patterns other than those in Task 4.

## Room left for M2

M2's MCP server should give the model short answers with a handle, and full text only on request. M1 builds no store for that, but keeps the way open:

- **The handle already exists:** `(head sha, SymbolID)`. IDs of top-level symbols contain no line numbers or temporary paths, so they mean the same thing after a restart.
- **Short form and full text are separate:** `Symbol`, `Edge` and `routes.Tree` carry names, signatures and locations but never source; source comes only from `/api/block`.
- **A persistent index can be added behind `Analyzer`:** all its types are plain JSON-serializable data without `go/types` or SSA pointers. It would be keyed by `(head sha, analyzer version)` and live with the review database, which M1.5a moves to `os.UserConfigDir()/rabbithole`.
- **Not built now:** re-analysis takes about 2 s with a warm build cache, so a disk index would not yet pay for its invalidation logic. Full-text search over it is an M2 decision.

## Global Constraints

- Nothing is written to the user's repo, index, or `.git`. Code of the reviewed branch is never executed: no `go generate`, `go test`, `go run`.
- `go/packages` config: `Mode: LoadSyntax|NeedModule`, `Tests: true`, `BuildFlags: ["-trimpath"]`, user env plus `GOWORK` unset. `GOFLAGS` is not overridden, so `vendor/` keeps working.
- Loading may download missing modules through the user's own Go settings (`GOPROXY`, `GOPRIVATE`), as `go build` would.
- Analysis never blocks the UI or any M0 endpoint, and its failure never breaks them.
- Paths in the API are repo-relative with `/`. Lines are 1-based; columns are 1-based **bytes** (as in `go/token`).
- `routes` and `server` import `internal/analyzer`, never `goanalyzer`. Only `cmd` wires the implementation.
- Limits: at most 50 entry points and 2000 nodes in a route response, 200 references, 10-minute analysis timeout. Hitting a limit is always shown in the UI.
- Keymap: `F12` or Ctrl/Cmd+click definition, `Shift+F12` usages, `Alt+←` or `Esc` one level up. M0 keys stay unchanged.

## Review Focus

1. **Branch does not compile, or a private dependency cannot be fetched**: routes still appear from static calls, with a banner naming the packages. → Task 3 `TestBrokenPackageFallsBackToStatic`, `TestMissingDependency`.
2. **A widely used helper changed** (hundreds of routes): response stays capped and says how many entries are hidden. → Task 5 `TestCapsEntriesAndNodes`.
3. **Cyrillic text before an identifier on the line**: F12 resolves the identifier under the cursor, not a neighbour. → Task 8 `columns.test.ts`.
4. **No Go in the change, or no `go` on PATH**: M0 features work and the routes panel says why it is empty. → Task 7 `TestAnalysisFailureKeepsReviewWorking`, Task 9 `routeState.test.ts`.
5. **Ctrl+C during a long analysis**: exits within 5 s and leaves no temporary export. → Task 11 `TestInterruptDuringAnalysis`.

---

## File Structure

```
internal/gitx/export.go                   commit → directory, without touching .git
internal/analyzer/analyzer.go             interface and shared types
internal/analyzer/goanalyzer/decls.go     AST → declarations, symbol IDs
internal/analyzer/goanalyzer/changed.go   diff + declarations → changed symbols
internal/analyzer/goanalyzer/load.go      modules, go/packages, status
internal/analyzer/goanalyzer/graph.go     VTA edges + static/ref/use edges
internal/analyzer/goanalyzer/entry.go     entry-point pattern table and detection
internal/analyzer/goanalyzer/nav.go       definition, references
internal/analyzer/goanalyzer/testdata/    fixture modules, incl. stub chi/cobra
internal/routes/routes.go                 pruned route tree
internal/server/analysis.go               background run, SSE, analysis endpoints
web/src/nav/{nav,columns}.ts              dive stack; byte ↔ UTF-16 columns
web/src/nav/{Breadcrumb,UsagesPopup}.tsx
web/src/routes/{RouteTree.tsx,routeState.ts}
web/src/diff/expand.ts                    fills gaps around hunks with grey lines
web/src/context/{editorContext.tsx,annotations.ts}   inline links and grey blocks
```

---

### Task 1: Export a commit without touching the repo

**Files:** Create `internal/gitx/export.go`, `internal/gitx/export_test.go`.

**Interfaces — Produces:**
- `func (r *Runner) Export(ctx context.Context, sha, dir string) error`: creates `dir`, then runs `read-tree <sha>` and `checkout-index -a --prefix=<dir>/` with `GIT_INDEX_FILE` in a temp location removed afterwards, and `GIT_LFS_SKIP_SMUDGE=1`.
- `func (r *Runner) ListFiles(ctx context.Context, sha, dir string) ([]string, error)`: files directly in `dir` at `sha`.

- [x] **Step 1: Failing tests**
  - `TestExportMatchesCommit`: files incl. `a/b/c.go` at commit A, then commit B changes them; `Export(A)` gives A's content.
  - `TestExportLeavesRepoUntouched`: repo has a staged change, a dirty file, and a `post-checkout` hook that writes a marker. After `Export`: `git status --porcelain` and the bytes of `.git/index` are unchanged, `git worktree list` has one line, no marker.
  - `TestListFiles`: returns direct children only.
- [x] **Step 2: Run** `go test ./internal/gitx/...` → FAIL (undefined). **Step 3: Implement.** **Step 4: Run** → PASS.
- [x] **Step 5: Commit** `feat(gitx): export a commit without touching the repository`

---

### Task 2: Analyzer types, declaration index, changed symbols

**Files:** Create `internal/analyzer/analyzer.go`, `goanalyzer/decls.go`, `goanalyzer/changed.go`, tests.

**Interfaces — Produces** (`internal/analyzer`):

```go
type SymbolID string // "<pkgpath>.Func", "<pkgpath>.(Recv).Method", "<pkgpath>.Name"
type Kind string     // "func" | "method" | "type" | "var" | "const" | "handler"
type Location struct{ Path string; Line, Col, EndLine int; External bool }
type Symbol struct{ ID SymbolID; Name, Pkg, Signature string; Kind Kind; Loc Location; Test bool }
type Change string   // "added" | "modified" | "deleted"
type ChangedSymbol struct{ Symbol; Change Change; HunkIDs []string }
type EdgeKind string // "call" | "dynamic" (via interface/func value) | "ref" (function passed as value) | "use" (type/var/const)
type Edge struct{ From, To SymbolID; Kind EdgeKind; Site Location }
type EntryKind string // "http" | "cmd" | "main" | "exported" | "test" | "unreached"
type Entry struct{ Symbol SymbolID; Kind EntryKind; Label string; Site Location }
type Mode string // "full" | "partial" | "ast"
type Problem struct{ Package, Message string }
type Status struct{ Mode Mode; Problems []Problem }
type Source interface { // implemented over gitx in Task 11
    Export(ctx context.Context, dir string) error                      // head commit
    BaseFiles(ctx context.Context, dir string) (map[string][]byte, error) // .go files of one base directory
}
type Analyzer interface {
    Load(ctx context.Context, src Source, progress func(stage string)) (Status, error)
    ChangedSymbols(ctx context.Context, files []diffparse.FileDiff) ([]ChangedSymbol, error)
    Symbol(id SymbolID) (Symbol, bool)
    EntryPoints() []Entry
    Callers(id SymbolID) []Edge
    Callees(id SymbolID) []Edge
    Definition(path string, line, col int) (Symbol, bool)
    References(id SymbolID, limit int) (locs []Location, total int)
}
```

JSON names are camelCase.

Rules:
- Type parameters are dropped from IDs; pointer and value receivers give the same ID. `init` gets `init·<file>·<n>`.
- A declaration spans its doc comment through its closing brace. Grouped `var`/`const`/`type` are separate symbols per spec.
- Added lines map to head declarations, deleted lines to base declarations; context lines count for nothing. Symbols present on both sides are `modified`, so a function moved between files of a package is `modified`, not deleted + added.
- Changes outside declarations (imports, package clause) give no symbol.

- [x] **Step 1: Failing tests**, table-driven over old/new sources in memory, with diffs parsed by `diffparse.Parse`:
  - `TestChangedBody`, `TestChangedDocCommentOnly` → `modified`, with the right `HunkIDs`.
  - `TestAddedAndDeletedFunc`: one of each, deleted symbol has the base location.
  - `TestDeletedLineInsideFunc`: hunk with only `-` lines → that function is `modified`.
  - `TestMovedBetweenFiles` → one `modified`. `TestRenamedFile` → no false `added`/`deleted`.
  - `TestGroupedConst`: changing one const of three → only that one.
  - `TestNeighbourNotTouched`: function that appears only in context lines is absent.
  - `TestGenericMethodID`: `func (s *Set[T]) Add(v T)` → `….(Set).Add`.
  - `TestImportsOnly` → empty. `TestUnparsableFile` → declarations the parser recovered, no error.
- [x] **Step 2: Run** `go test ./internal/analyzer/...` → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [x] **Step 5: Commit** `feat(analyzer): interface, declaration index and changed symbols`

---

### Task 3: Load packages and build the symbol graph

**Files:** Create `goanalyzer/load.go`, `goanalyzer/graph.go`, `goanalyzer/testdata/{basic,broken,multi}/`, tests; Modify `go.mod`, `go.sum`.

**Interfaces — Produces:** `func New(cacheDir string) *Analyzer` with `Load`, `Symbol`, `Callers`, `Callees` working.

Approach:
- Export into `os.MkdirTemp(<cacheDir>/export, "")` and remove it when `Load` returns. At start, remove sibling directories older than 24 h (left by a killed process).
- With a root `go.work`: one load over all its modules. Otherwise one load per `go.mod` found (skipping `vendor`, `testdata`, `node_modules`), merged by `SymbolID`.
- `call`/`dynamic` edges come from VTA seeded with CHA. An SSA function maps to a symbol by the **innermost registered declaration around its position**, which folds closures, generic instances and test variants. Wrappers without syntax (`$bound`, thunks) are contracted.
- One AST + `types.Info` walk adds `ref` and `use` edges for every package, and static `call` edges for packages SSA skipped. Edges start only at functions, methods, handlers and vars.
- Mode: `full` when no package has errors; `partial` when some do; `ast` when loading gave no packages (then: declarations only, no edges). At most 20 problems are kept, root causes before dependents.

- [ ] **Step 1: Failing tests**
  - `TestInterfaceCallResolved`: two `Saver` implementations, one injected → `(H).Create` has one `dynamic` edge, to `(S).Save`.
  - `TestClosureFolded`: `once.Do(func(){ h.S.Save(2) })` → edge from `(H).Get`.
  - `TestGenericCollapsed`: `Map[int]` and `Map[string]` → one symbol `Map`.
  - `TestFuncValueRef`: `Map(x, check)` → `ref` edge to `check`.
  - `TestUseEdge`: function reading const `MaxQty` → `use` edge.
  - `TestTestVariantMerged`: package with `_test.go` → no duplicate symbols or edges; test functions have `Test == true`.
  - `TestRecursion`: self-call gives one edge and terminates.
  - `TestMultiModule`: nested `go.mod` without `go.work`, and with it → symbols of both modules.
  - `TestBrokenPackageFallsBackToStatic`: `undefinedThing` in `broken` → mode `partial`, problem names the package, edge `broken.Bad → (S).Save` exists.
  - `TestMissingDependency` (`GOPROXY=off`): mode `partial`, edges between local packages exist.
  - `TestNoGoMod` → mode `ast`, no error.
  - `TestExportRemoved`: export directory is empty after success and after a cancelled context.
- [ ] **Step 2: Run** → FAIL. **Step 3:** `go get golang.org/x/tools@v0.54.0`, **implement.** **Step 4: Run** `go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat(analyzer): load Go packages and build the VTA symbol graph`

---

### Task 4: Entry points

**Files:** Create `goanalyzer/entry.go`, `goanalyzer/testdata/entries/` (with `replace` to local stub `chi` and `cobra` modules), tests.

**Interfaces — Produces:** `EntryPoints() []Entry`; entry literals registered as `handler` symbols with ID `<enclosing>$<label>`, **before** Task 3 builds edges.

Patterns are rows of one table (callee full name, index of the route argument, index of the handler argument, fixed HTTP method), so adding a framework is adding rows:

| Source | Recognized | Label |
|---|---|---|
| `net/http` | `HandleFunc`, `Handle` (package and `ServeMux`) | `POST /order` |
| `chi/v5` | `Get Post Put Patch Delete Head Options`, `Method`, `MethodFunc`, `Handle`, `HandleFunc`; prefix from enclosing `Route(…, func)` literals | `POST /api/order` |
| `cobra` | `Run`, `RunE` in a `cobra.Command` literal, name from `Use` | `cmd serve` |
| Go | `main.main` | `main <dir>` |
| Go | `Test* Benchmark* Fuzz* Example*` | function name |
| Go | exported, not in `main`/`internal`, no callers | symbol name |

Finding the handler in an argument: function values mentioned in it (`wrap(http.HandlerFunc(h.Get))` → `h.Get`), else the called in-module constructor (`h.Create()` → `Create`), else `ServeHTTP` of the argument's static type. A non-constant path is shown as its source text.

- [ ] **Step 1: Failing tests**: one per table row plus
  - `TestWrappedHandler`, `TestHandlerConstructor`, `TestServeHTTPValue` for the three handler rules.
  - `TestInlineHandlersSeparate`: two inline handlers in one `routes()` → two `handler` symbols, each with only its own callees.
  - `TestChiNestedPrefix`: `Route("/api", …Route("/v1", …Get("/x")))` → `GET /api/v1/x`.
  - `TestCobraPackageVar`: `var serveCmd = &cobra.Command{RunE: func…}` → `cmd serve`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(analyzer): entry-point detection`

---

### Task 5: Route tree

**Files:** Create `internal/routes/routes.go`, `internal/routes/routes_test.go`.

**Interfaces — Consumes:** `analyzer.Analyzer`. **Produces:**

```go
type Node struct{ Symbol analyzer.Symbol; Change analyzer.Change /* "" = unchanged */; HunkIDs []string
    Site analyzer.Location /* call site in the parent */; Via analyzer.EdgeKind; Repeat bool; Children []Node }
type Route struct{ Entry analyzer.Entry; Root Node }
type Tree struct{ Routes, Tests []Route; Deleted []analyzer.ChangedSymbol; HiddenEntries int; Truncated bool }
func Build(a analyzer.Analyzer, changed []analyzer.ChangedSymbol) Tree
```

Algorithm: walk callers up from every changed symbol, stopping at entry points, to get the relevant set. From each entry, walk breadth-first down inside that set; each symbol is expanded once per route, later occurrences get `Repeat` and no children. A changed symbol that no entry reaches becomes the root of an `unreached` route, so no change is ever missing from the tree. Children are ordered by call-site position; routes by shortest distance to a change, then label. Edges from tests feed only `Tests`.

- [ ] **Step 1: Failing tests** with an in-memory fake `Analyzer`:
  - `TestPrunesIrrelevantBranches`, `TestStopsAtEntry` (`main` does not swallow `POST /order`), `TestCycle`, `TestDiamondRepeat`.
  - `TestUnreachedChangeShown`, `TestTestsSeparated`, `TestDeletedListed`.
  - `TestEveryChangedSymbolPresent`: each non-deleted changed symbol is in at least one route.
  - `TestCapsEntriesAndNodes`: helper with 300 entries → 50 routes, `HiddenEntries == 250`; at most 2000 nodes with `Truncated`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(routes): pruned route tree from entry points to changes`

---

### Task 6: Definition and references

**Files:** Create `goanalyzer/nav.go`, `goanalyzer/nav_test.go`.

**Interfaces — Produces:** `Definition`, `References` from Task 2. Locals and struct fields get position-based IDs (`<path>:<line>:<name>`), so both methods work for them too.

- [ ] **Step 1: Failing tests**
  - `TestDefinition`, table: call across packages, method through an interface (→ interface method), struct field, local variable, type in a signature, the declaration itself; cursor on the first byte, last byte and just after the identifier all resolve; whitespace → not found.
  - `TestDefinitionStdlib`: `External == true`, `Signature` is set.
  - `TestDefinitionInBrokenPackage`: resolved identifiers still work.
  - `TestReferences`: uses in two packages and a test file, sorted by path and line, without duplicates from test variants; `limit` 1 → 1 location and the full `total`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(analyzer): go to definition and find references`

---

### Task 7: Background analysis and API

**Files:** Create `internal/server/analysis.go`, `internal/server/analysis_test.go`; Modify `internal/server/server.go` (`Deps`, routes).

**Interfaces — Produces:** `Deps` gains `Analyzer analyzer.Analyzer` (nil = disabled) and `Source analyzer.Source`; `func (s *Server) StartAnalysis(ctx context.Context)` returns at once. Cancelling `ctx` also ends open SSE streams, otherwise `http.Server.Shutdown` would wait for them.

| Method & path | Response |
|---|---|
| `GET /api/analysis` | `{state: "off"\|"running"\|"ready"\|"failed", stage, mode, problems[], error}` |
| `GET /api/analysis/events` | SSE: same object, immediately and on each change (token via `?t=`) |
| `GET /api/routes` | `routes.Tree` |
| `GET /api/context/{path}` | `{symbols: [{symbol, change, callers: [Edge+Symbol], calls: [Edge+Symbol]}]}` for changed symbols of the file; external callees omitted |
| `GET /api/block?symbol=` | `{symbol, text}`: declaration source at head, read with `git show` |
| `GET /api/definition?path=&line=&col=` | `Symbol`; 404 when nothing is there |
| `GET /api/references?symbol=` | `{locations: [{…Location, text}], total}`, `text` = trimmed source line |

The last five return 409 while the state is not `ready`.

- [ ] **Step 1: Failing tests** with a fake analyzer:
  - `TestReviewAvailableWhileAnalyzing`: analyzer blocks → `/api/review` and `/api/diff` answer 200, `/api/routes` 409.
  - `TestAnalysisFailureKeepsReviewWorking`: `Load` returns an error, and separately panics → state `failed` with the message, `/api/review` 200.
  - `TestEventsStream`: running → ready received; stream closes on context cancel.
  - `TestContextEndpoint`, `TestBlockEndpoint`, `TestDefinitionEndpoint`, `TestReferencesEndpoint`: shapes above.
  - `TestAnalysisRequiresToken`: every new endpoint → 401 without a token.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** `go test -race ./internal/server/...` → PASS.
- [ ] **Step 5: Commit** `feat(server): background analysis and navigation API`

---

### Task 8: Dive stack, go to definition, whole-file view

**Files:** Create `web/src/nav/{nav.ts,columns.ts,Breadcrumb.tsx,UsagesPopup.tsx}`, `web/src/diff/expand.ts`, tests; Modify `App.tsx`, `api.ts`, `types.ts`, `keymap.ts`, `diff/DiffView.tsx`, `comments/anchor.ts`.

**Interfaces — Produces:**
- `type Frame = { path: string; line: number; label: string }`; `navReducer(stack: Frame[], a: {type: "reset"|"push", frame: Frame} | {type: "back"} | {type: "to", index: number}): Frame[]`. Opening from the file tree or Ctrl+P resets; diving pushes; pushing the current place is a no-op; `back` keeps the last frame.
- `byteCol(line: string, utf16: number): number` and `utf16Col(line: string, byte: number): number`, both 1-based on the byte side.
- `expandDoc(fd: FileDiff | null, newText: string, ranges: {from: number; to: number}[]): DiffDoc`: `diffDoc` plus unchanged lines of `ranges` with `kind: "grey"` and correct numbers on both sides; `fd === null` → the whole file grey.

Behaviour:
- `Alt+←` and `Esc` restore the previous file **and cursor line**; `Alt+←` must not trigger browser back. `Esc` closes an open comment box or popup first.
- Targets outside the diff open as a grey read-only file view. Comments work there, with an empty `hunkId`.
- `Shift+F12` lists usages with their source line; Enter dives. For an external symbol or an empty result, a short message appears at the cursor.

- [ ] **Step 1: Failing tests**
  - `nav.test.ts`: each rule above.
  - `columns.test.ts`: `log("кількість", req.Qty)` and a line with an emoji; round trip returns the same column.
  - `expand.test.ts`: gap between two hunks filled with correct `oldNo`/`newNo` after an insertion; overlap with a hunk adds no duplicates; `fd === null`; hunk IDs unchanged.
  - `anchor.test.ts`: `grey` line → `{side: "new", line, hunkId: ""}`.
- [ ] **Step 2: Run** `cd web && npm test` → FAIL. **Step 3: Implement.** **Step 4: Run** `npm test && npm run build` → PASS.
- [ ] **Step 5: Commit** `feat(web): dive stack, go to definition and usages`

---

### Task 9: Route tree panel

**Files:** Create `web/src/routes/{RouteTree.tsx,routeState.ts}`, tests; Modify `App.tsx`, `layout/Layout.tsx`, `theme.css`.

**Interfaces — Produces:**
- `nodeStatus(n: RouteNode, reviewed: Record<string, boolean>): "none" | "changed" | "reviewed"`: `reviewed` when all `hunkIds` are reviewed.
- `initialExpanded(t: RouteTree): Set<string>`: opens paths leading to changes in the first 5 routes.
- `panelMessage(a: Analysis, t: RouteTree | null, hasGoFiles: boolean): string | null`.

Behaviour: the left panel has Routes above Changed files (§5). `●`/`✓` as in the file tree; a repeated node shows `↑` and jumps to its first occurrence. Clicking a node sets the dive stack to the full path from the entry point. Arrow keys and Enter work. Tests and Deleted are collapsed groups. `partial`/`ast` shows a banner with the problem list, `HiddenEntries` shows "N more entry points".

- [ ] **Step 1: Failing tests** `routeState.test.ts`: the three functions, incl. distinct messages for running, failed, no Go files in the change, and no changed declarations.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(web): route tree panel`

---

### Task 10: Grey context in the editor

**Files:** Create `web/src/context/{annotations.ts,editorContext.tsx}`, tests; Modify `App.tsx`, `theme.css`.

**Interfaces — Consumes:** `/api/context`, `/api/block`, `expandDoc`. **Produces:** `annotationsFor(ctx: FileContext, doc: DiffDoc): Annotation[]` where `Annotation = { index: number; kind: "callers" | "block"; items: ContextItem[] }`.

Behaviour:
- A changed function shows from its first to its last line: lines outside hunks are grey, and runs over 12 lines are folded as `┊ 34 unchanged lines`.
- Under the signature: `↳ called from handler.go:41`, up to 3 callers, then `+N` opening the usages popup.
- Under a changed line that calls in-repo code: `┊ ▸ repo.Save (12 lines)`. Expanding loads the block in place, highlighted; `Enter`/click on its title dives into it.
- Annotations arriving later must not move the line under the cursor or close an open comment box.

- [ ] **Step 1: Failing tests** `annotations.test.ts`: callers go under the signature even when it is outside the hunks; blocks only for calls on added lines; same callee twice on one line → one block; function on deleted lines → none.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** `npm test && npm run build` → PASS.
- [ ] **Step 5: Commit** `feat(web): grey context blocks and caller links`

---

### Task 11: Wiring, end-to-end check, docs

**Files:** Modify `cmd/rabbithole/main.go`, `cmd/rabbithole/e2e_test.go`, `README.md`, the design spec (§6.1, §6.2), `CLAUDE.md` (`go` on PATH).

**Interfaces — Consumes:** everything above. Adds flag `--no-analysis`.

- [ ] **Step 1: Failing tests** (tag `e2e`), on a fixture service with `POST /order → svc.Create → repo.Save` and a change in `repo.Save`:
  - `TestE2ERoutes`: wait for `ready` → `/api/routes` contains that chain; definition of `repo.Save` from the call site is correct; `git status` of the repo is clean.
  - `TestInterruptDuringAnalysis`: SIGINT right after start → exit 0 within 5 s, export directory empty.
- [ ] **Step 2: Run** `go test -tags e2e ./cmd/...` → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS; also `go test -race ./...` and `cd web && npm test`.
- [ ] **Step 5: Manual check** in a browser on this repo and one real service: routes, dive three levels and back, F12 / Shift+F12, grey blocks, commenting on a grey line, light and dark theme. Record time to `ready` in the PR; target is under 5 s with a warm cache.
- [ ] **Step 6:** README (routes, keys, what "partial" means) and a screenshot; update the spec with the deviations above.
- [ ] **Step 7: Commit** `feat(cli): enable Go analysis`
