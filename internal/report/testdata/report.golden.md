# Review: feature/ORD-123 → origin/main
`2222222..3333333` · 5 comments (2 blockers, 1 questions, 1 remarks, 1 notes)

## Blockers
- **a.go:1** — Panics on nil ctx.
- **svc/create.go:13** — No upper bound check on Qty.

## Questions
- **svc/create.go:20** — Why not reuse pkg/orders.Validate?

## Remarks
- **repo/save.go:7** _(outdated)_ — Retry has no backoff.
  Under load this storms the DB.

## Notes
- **repo/save.go:30** — Nice test.
