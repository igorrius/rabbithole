# rabbithole — project instructions

IDE-like local code review tool for AI-generated code: Go in depth, TypeScript, Python, PHP, Rust, Java and C# through their language servers. One Go binary, UI in the browser.

## Source of truth
- Design (Ukrainian): `docs/superpowers/specs/2026-12-15-rabbithole-design.md` — read before any non-trivial change.
- Plans: `docs/superpowers/plans/` — implement task by task, tick checkboxes as you go.
- Milestones: M0 IDE shell → M1 Go analyzer ("rabbit hole") → M2 AI guide (`claude -p` + MCP) → M3 Flow/strategies.

## Non-negotiables (from the design)
- The tool never modifies the user's repo or working tree and publishes nothing but the comments the reviewer has chosen and confirmed in the window that shows them (`internal/server/send.go`).
- IDE first, not a canvas. Diff and navigation must work instantly without AI; AI never blocks the UI.
- Analysis behind the `Analyzer` interface, with a visible level per language (`lang.Level`): where calls are not known, say so and never guess; AI behind the `Provider` interface.
- Server binds 127.0.0.1 only, random port, one-time token.

## Layout
- `cmd/rabbithole` — entrypoint/wiring
- `internal/...` — Go packages (one responsibility per package)
  - `analyzer` — interface and data types; `analyzer/goanalyzer` — Go implementation (go/packages, SSA, VTA)
  - `syntax` — reads single files with tree-sitter grammars in pure Go (gotreesitter): declarations, features, fragments; one file of node names per language. Import single grammars, never the package with all of them
  - `analyzer/linked` — `Analyzer` for languages with a language server (`lang.Server`): calls from the syntax, what they call from the server, navigation asked live; never a program from the repository, nothing of the environment
  - `cargo` — describes a Rust project to rust-analyzer from its manifests, so that neither Cargo nor rustc ever runs
  - `jvm` — the same for Java: finds the JDK, the libraries of Maven and the directories with sources, so that neither Maven nor Gradle ever runs
  - `dotnet` — the same for C#: project files are read as XML, deleted from the export with everything else that is no source, and replaced by our own, so that MSBuild evaluates nothing of the project; the server starts outside of it, because .NET runs programs from the current directory
  - `lsp` — client for language servers; `tools` — programs of languages: found in the settings, `PATH`, or installed on request with a pinned checksum
  - `analyzer/structure` — `Analyzer` for languages of which only the syntax is known: no edges, ever; `analyzer/several` — joins the languages of a review, asks the one of the path or the symbol ID, starts only those the change touches
  - `lang` — languages as data: their files, tests and how they read settings. The server and the page ask it (`web/src/languages.ts`); a test fails when other packages compare with `.go`
  - `codeindex` — what a language has read of a commit, as plain data, and every answer that needs no more: navigation, search, similar code, effects, unused and untested code, contracts, neighbors, the saved index. It must not know any language; `goanalyzer` embeds it
    - `goanalyzer/detect` — rules for markers, one file per kind; they say nothing when not certain. `contract.go` next to it notes what others rely on; `implement.go` notes what implements interfaces; `goanalyzer/gone` reads Go for `gone`; `goanalyzer/trail` follows values from requests to SQL over SSA, once per function and value (`input.go` next to it turns that into `codeindex.Flows`, whose markers and tab know no language)
  - `gitx` — runs `git`. `worktree.go` makes a commit of what is not committed, whose objects are in the cache directory, never in the repository; everything else sees an ordinary commit. What writes to the repository (fetch) must not see those objects
  - `moved` — where a line of an earlier commit is now, also when its function was moved to another file or renamed; from the outlines of both versions (`analyzer.Outlining`)
  - `gone` — finds protection that a change has deleted, from the syntax alone; languages read their functions for it (`syntax/protection_ts.go`, `protection_php.go`, `protection_py.go`). `hardcoded` — what secrets and addresses look like, in any language
    - markers of TypeScript: `syntax/marks_ts.go` (one file is enough), `syntax/promises_ts.go` (what callers rely on), `analyzer/linked/markers.go` and `unused.go` (the whole repository); of PHP: `syntax/marks_php.go`, `syntax/protection_php.go`, `syntax/promises_php.go`, and the same for the whole repository; of Python: `syntax/marks_py.go`, `syntax/protection_py.go`, `syntax/promises_py.go`, and the same for the whole repository; of Java: `syntax/braces.go`, `marks_braces.go`, `protection_braces.go`, `promises_braces.go` hold the rules it shares with C#, `marks_java.go`, `protection_java.go`, `promises_java.go` and the same `*_csharp.go` the words of each; of Rust: `syntax/marks_rust.go`, `protection_rust.go`, `promises_rust.go`, where tests stand next to the code (`Grammar.Parts`); `syntax/blade.go` reads Blade templates and gives the PHP in them to those rules
  - `inputs` — the same for languages known by their syntax, TypeScript, PHP, Python, Java and C#: runs the code of a handler with values of which only the origin is known. `syntax/lower*.go` brings the code into its form, one file per language; a file per language in `inputs` says what requests, checks and databases look like, and `inputs/shape.go` what a class of fields brings where types are declared; `analyzer/linked/trace.go` gives it the calls
  - `outside` — markers next to the Go code: migrations, dependencies, settings; needs no analyzer
  - `rules` — agreements of the user's team as JavaScript in the sandbox of `modrt`; their findings are markers. `shelf` keeps them, and modules, with the version before
  - `behavior` — what entry points do differently, from `Effects` of both versions (`goanalyzer/effects.go` finds them)
  - `risk` — which changed functions to read first, and why; `history` — files that usually change together
  - `entries` — how modules find entry points: interests, facts, found; one package per built-in module, with the languages it is for (`reactroutermod`, `nodehttpmod` for TypeScript, `pyhttpmod` for Python, where `analyzer/linked/pymodules.go` follows the imports, `phproutemod` for PHP, `rusthttpmod` for Rust, `javahttpmod` for Java, `csharphttpmod` for C#). Modules never see the code
  - `modules` — built-in entry point modules and those of the user (JavaScript), which are on
  - `modrt` — QuickJS sandbox for them, derived from homelander-bot
  - `workshop` — tools with which the guide writes a module or a rule; it can propose one, never turn it on
  - `live` — serves one version of the review, prepares the next one (new commits, other modules)
  - `upgrade` — offers a newer release in the page and installs it; `cmd/rabbithole/restart_unix.go` then starts the new version in place, with the same socket and token
  - `routes` — route tree; depends on the interface only
  - `guide` — `Provider` interface; `guide/claude` — Claude through the Claude Code CLI, never run inside a repository; `guide/openrouter` — OpenRouter; `guide/gemini` — the Gemini API of Google; `guide/compatible` — any API like that of OpenAI, as named connections of the user (`api-…`); `guide/grok` — Grok Build through its CLI, `guide/codex` — Codex through `codex app-server`, `guide/copilot` — GitHub Copilot through `copilot --headless`; `guide/probe` — what `rabbithole probe` needs to check with the real program that such a CLI only reads; `guide/cli` — what providers with a CLI share; `guide/chatapi` — engine for APIs like that of OpenAI: streaming, the loop of tool calls, its limit; `guide/guidetest` — tests every provider must pass, and a fake second provider. A provider is experimental until it implements `guide.Proven`. Nothing outside a provider's package (and `providers()` in `cmd/rabbithole`) may know which one it is
  - `guidance` — questions to the guide: prompts, queue, cache (raise `promptVersion` of the changed kind when prompts change)
  - `looks` — subjects the guide looks at more closely on request, built-in and of the user
  - `codetools` — read-only answers about the code for the model; `mcpserver` serves them with per-question tokens
  - `gitlab`, `github` — links to merge and pull requests and reading them and their discussions, sending confirmed comments; `forge` — what they share; tokens go to their own host only
  - `appdir`, `config` — application directory, `config.json`, `credentials.json` (secrets never leave it)
  - `store` — reviews in SQLite; released migrations never change
- `web/` — React + TypeScript (Vite) SPA, built to `web/dist`, embedded via `go:embed`
- `vscode/` — extension for VS Code: starts rabbithole with `--attached` and shows its page in a tab. Its half of the bridge is `src/page.ts`, that of the page is `web/src/editor/bridge.ts`; in a browser nothing of it is seen. No dependencies at run time

## Commands
- `make build` — builds web then Go binary into `bin/rabbithole`
- `go test ./...` — Go tests (need `git` and `go` on PATH)
- `make vscode` — tests and packs the extension into `bin/rabbithole-vscode.vsix`; try it in a real editor, the page behaves differently in its frame
- `cd web && npm test` — frontend unit tests (vitest)
- `cd web && npm run e2e` — UI in the installed Chrome (Playwright, after `make build`): behavior, and layout rules measured in `web/e2e/tidy.ts`; screenshots of all panels land in `web/e2e/out`. A new panel or state belongs into `layout.e2e.ts`.

## Conventions
- TDD: failing test first, then code. Small commits, conventional commit messages.
- Shell out to the `git` CLI (no go-git). SQLite via `modernc.org/sqlite` (no CGO).
- Errors wrapped with context (`fmt.Errorf("...: %w", err)`); no panics outside `main`.
- Docs for users in English; the design doc stays in Ukrainian.
