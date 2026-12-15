# M4, stage 1 — Foundation for Several Providers

> Status: **approved** with the design (15.12.2026), inline execution.

**Goal:** Nothing outside `internal/guide/claude` knows about Claude, so the next provider is one package and one line in `providers()`.

**Spec:** `docs/superpowers/specs/2026-12-15-more-providers-design.md`, section 6, stage 1. Issue: #124.

## Decisions on top of the design

- **`Models(ctx, Access) ([]Model, error)`**, kept for an hour by `guide.ModelCache`, in memory and shared by all versions of a review. Errors are not kept; after an error the last known list stays in use.
- **An address belongs to its key.** A provider that needs an address says so with `URLExample`. The key is saved under the provider *and* the address, so a changed address finds no key and `init` asks again. Plain HTTP is for this computer only, checked when entering and again when reading.
- **`AuthMethod.Terminal`** says that a login asks the person; `init` no longer compares with a method of Claude.
- **A provider and its models go together.** The default model is never used with another provider: not in a review that chose one, not after `init` switched the default. A review that chose a model keeps the provider it was chosen for; a migration does this for reviews saved so far, all of them Claude.
- **`Status.Program`** names what is behind a provider, such as Claude Code; texts about installing come from the provider.
- **With one provider `init` does not ask which.** With several, the one in use comes first, so Enter never switches by accident.

## Review focus

1. A key is never sent to another address than the one it was entered for.
2. The model of one provider never reaches another one.
3. A failed list of models does not block the settings: a name can still be typed.
4. Claude behaves as before, including the isolation test with the real CLI.

## Tasks

- [ ] `internal/guide`: `ParseURL`, `ValidModel` (with `~`), `ModelCache`, the new interface.
- [ ] `internal/guide/guidetest`: the tests every provider has to pass, and `Fake`, a second provider for tests; Claude and `Fake` pass them.
- [ ] `internal/config`: `Provider.URL`, `SecretName`.
- [ ] `internal/server`, `internal/store`: models with errors, address, provider and models together.
- [ ] `cmd/rabbithole`: `init` with provider, way to sign in, address, and progress.
- [ ] `web`: texts without Claude, an error of the list of models, a browser test with two providers.
- [ ] README, CLAUDE.md.
