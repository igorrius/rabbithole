# Languages, stage 3: TypeScript in depth — Implementation Plan

> **For agentic workers:** implement task by task, tick the checkboxes.

**Goal:** A change of a React frontend can be followed from the screen to the line, as in Go.

**Architecture:** `internal/tools` finds and installs the programs of languages, `internal/lsp` talks to a language server, and `analyzer/linked` builds a complete `codeindex.Index` from syntax (where names and calls are) and a `Resolver` (what they stand for). Entry points, effects and markers of TypeScript come on top as data and rules of that language.

**Tech stack:** the native `tsc --lsp --stdio` of TypeScript 7.1, `internal/syntax`, `internal/codeindex`.

**Spec:** `docs/superpowers/specs/2026-12-16-languages-design.md`, §5.4–§5.6, §7, §9 stage 3, §12.

## Global constraints

- Never take a tool from the reviewed repository, such as `node_modules/.bin`.
- Install only on a click that shows name, source and size: pinned version, checksum, the directory of rabbithole only.
- The tool works on the exported commit, without secrets in its environment, with limits of time and memory.
- `tsc` must not run `npm install types-registry`: turn it off in `initializationOptions` and leave `npm` out of `PATH`.
- An answer that leads to an import line is a library, not a declaration.
- Without the tool TypeScript stays at level 1 and the page says what is missing.
- "Unused" and "untested" stay silent while calls of the language are unresolved.
- Nothing in `lsp`, `tools` and `codeindex` may ask which language it is.
- First run on 1,200 files within 30 s, a repeated one within 1 s.

## Review focus

- The tool hangs, crashes or is stopped half way: the diff, Go and level 1 of TypeScript go on.
- A repository with workspaces: links lead to the exported copy, never to the working tree.
- No `node_modules`, or those of another lock file.
- JavaScript without types, and `any`: no answer, and not a wrong one.
- Positions after non-ASCII text: LSP counts UTF-16 units, the index counts bytes.

## Releases

Each of them is useful by itself.

### Task 1: tools and the language server (with Task 2 one release)

- [ ] `internal/tools`: description of a tool as data; search in the settings, `PATH`, own directory; version; installation with checksum.
- [ ] `internal/lsp`: start, initialize, many definitions and implementations at once, positions, timeouts, stop.
- [ ] A fake server for tests that hangs, crashes and answers nonsense.
- [ ] `rabbithole probe typescript`: no network, no process of its own, no code of the project runs.

### Task 2: navigation and calls (level 2)

- [ ] `syntax`: places of names, calls and JSX elements, with the conditions around a call.
- [ ] `analyzer/linked`: `Resolver`, edges, implementations, number of unresolved calls, saved index with the version of the tool in its key.
- [ ] Linked workspaces and `node_modules` of the working copy if the lock file is the same.
- [ ] Settings › Programming languages: the tool, its place, **Install**.
- [ ] `langtest`: the same small service in Go and TypeScript gives the same routes.
- [ ] Read the routes of real frontends, release.

### Task 3: the rabbit hole (level 3), second release

- [ ] `entries`: a field for languages; without it a module is for Go, so modules of users go on working.
- [ ] React Router, then Express and Fastify; Vitest and Jest tests by their names.
- [ ] Effects: `fetch` and axios with method and path, storage of the browser.
- [ ] First markers, checked for noise on two real services: promises nobody waits for, effects without a clean-up.
- [ ] Rules of the user: `language` of a function.
- [ ] README, CLAUDE.md, spec, release.
