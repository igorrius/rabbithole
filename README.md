# rabbithole

**An IDE-like local code review tool for AI-generated Go code.**

AI writes code faster than humans can understand it. A merge request shows changed lines torn out of context — no beginning, no end, no *why*. rabbithole opens a change in your repo and guides you through it like a rabbit hole: from real entry points (HTTP handlers, commands, consumers) down through the call chain, loading context in logical blocks, with an AI guide explaining what each piece does, what it depends on, why it lives there, whether something similar already exists, and what looks wrong.

The goal is not an AI verdict. The goal is that **you understand and control the code**.

```
$ rabbithole origin/main..origin/feature/ORD-123
→ http://127.0.0.1:52714   (opens in your browser)
```

## Status

M0 (IDE shell) is implemented: diff review with comments, reviewed marks and a Markdown report. No code analysis or AI yet — those are M1/M2.
Design doc (Ukrainian): [`docs/superpowers/specs/2026-12-15-rabbithole-design.md`](docs/superpowers/specs/2026-12-15-rabbithole-design.md).

![M0 screenshot](docs/screenshot-m0.png)

## Build

Requires Go 1.27+, Node 20+ and `git`.

```
make build          # builds web/dist and bin/rabbithole (single binary, UI embedded)
make test           # Go + frontend tests
go test -tags e2e ./cmd/...   # end-to-end: builds the binary and drives it over HTTP
```

## Usage

```
rabbithole                          # HEAD vs the default remote branch (origin/HEAD)
rabbithole main..feature/x          # MR semantics: changes on feature/x since the merge-base
rabbithole origin/main..origin/x    # remote branches; fetched first
rabbithole 1a2b3c4                  # a single commit
```

Flags: `--no-open`, `--no-fetch`, `--port N`, `--repo PATH`, `--version`.

Keys: `Ctrl/Cmd+P` go to file · `F7` / `Shift+F7` next/previous change · `C` comment on the current line (or click `+` in the gutter) · `Ctrl/Cmd+Enter` save · `Esc` cancel · `R` mark hunk reviewed.

Comments and reviewed marks are stored locally in `$XDG_CACHE_HOME/rabbithole/<repo-id>/review.json`. rabbithole never modifies your repository.

## Planned features

- Local, single Go binary; runs in any repo, UI in the browser
- Review local or remote branches, commit ranges, single commits
- VS Code–like layout: route tree from entry points, inline diff editor with greyed-out context and jump links, AI guide panel
- Breadcrumb "dive stack", go-to-definition / back, reviewed-coverage marks
- AI guide via `claude -p` with a built-in MCP server for precise, context-cheap repo queries (call graph, references, similar code)
- Pluggable models and review strategies, one calibrated default
- Comments → report (Markdown), explanation and report language selectable
- Go-only analysis to start (`go/packages` + SSA/VTA), modular analyzer interface

## License

MIT — see [LICENSE](LICENSE).
