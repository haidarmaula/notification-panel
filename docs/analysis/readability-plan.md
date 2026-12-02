# Readability refactor plan

Status: agreed 2026-11-30 (grilling session, all decisions confirmed).
Execution: B0–B4 code work complete on `refactor/readability`; B1/B2/B3/B4a
landed on main, B4b pending the integration-suite gate. Final gate: the real
opt-in integration suite (`scripts/integration.sh`) plus the B3 script smoke
wrappers, run with the stack up.
Goal: every hand-written Go file reads top-down for a newcomer without a
second read. This is a behavior-preserving readability phase, distinct from
the completed chi-style lint sweep (main, 19 commits).

## The bar (per file)

Apply the newcomer test: "Write code as if you're a newcomer to the codebase.
If you have to read it twice to understand what it does, ask yourself whether
it could be clearer." Operational checklist:

1. Flow traceable top-down; no state held across scopes (no named-return
   mutation from nested closures; closure capture over parameter threading).
2. Every deliberate surprise answered by a one-line WHY comment at that spot
   (cancellation as clean exit, failure-path cleanup ownership, nil signals).
   Comment claims verified against the implementation before writing.
3. Implicit contracts made explicit at the call site (no nil-nil sentinels).
4. Magic numbers named by role.
5. One function, one job; extract only when it reduces reading load.
6. Dense composite literals broken into named fields; long call sites
   shortened by factoring locals, not splitting before indentation.
7. golangci-lint stays at zero (default + integration tags).

Reference: `google-go-style` skill (Google Go style guide distillation) and
`docs/go-standards.md`. Frozen contracts, sanitized error strings, wire/SQL/
audit values and the feature layout stay verbatim; generated code untouched.

## Scope and touch thresholds

All hand-written Go (internal, cmd, pkg, devtools, scripts, tests). A file is
touched only when it crosses a defect threshold: function >80 lines, nesting
>3, code line >140 chars, >5 parameters, implicit contract, or comment essay
>8 lines inside a body. Clean files are not churned.

Behavior guarantee: zero behavior change. Bad design revealed during the
refactor is recorded in `code-review.md` (new ID, status open, separate
proposal) — never smuggled into a readability batch.

## Batch order and inventory

Hotspot inventory (2026-11-30, 418 files scanned; score = longest func +
10×funcs>60 + lines>140):

- **B0 — plan + standards** (this document, go-standards checklist).
- **B1 — `internal/features/applications/onboarding_service.go`**: largest
  production hotspot (222-line function, 5 functions >60, 58 long lines).
  Unit tests exist (`onboarding_service_test.go`).
- **B2 — remaining production, by flag**: dispatch, daemon, fcm, installation,
  provisioning, onboarding, staff tests (`service_test.go`, 108-line function,
  4 >60). All below the top-25 threshold; touch only what the newcomer test
  flags when read.
- **B3 — devtools scripts**: `scripts/fixture-onboarding-mobile.go` (254-line
  function, 4 >60) and `scripts/delivery-load.go` (142). No sibling tests.
  Extract `main→run`, unit-test pure helpers, smoke via the shell wrappers
  (`application-onboarding-preflight-fixture.sh`, `delivery-load.sh`) with the
  local stack up.
- **B4+ — tests/integration** (~20 files, scenario functions 140–368 lines):
  split into `t.Run` subtests with shared fixtures and section signpost
  comments; NOT forced table-driven for sequential state-machine scenarios.
  Assertions never weakened. Grouped 2–3 files per batch by theme:
  application services/registry/scope-migration; durable acceptance/
  preparation/send-outbox; scoped segment writes/user reads; kafka admission/
  checkpoint; staff administration/mutation/sessions; installation bindings/
  mobile consumers/lifecycle; runtime composition/dispatch pilot; request
  limits/requeue/subject erasure/delivery contract.

## Mechanics

- Branch `refactor/readability`; scoped Conventional Commits per batch.
- Batch size 1–3 coherent files so a human can review the diff.
- Review gate: user reviews every batch diff for the first 3 batches; then
  spot-check + report once the standard proves consistent.
- Landing: fast-forward to main after review (explicit confirmation when the
  permission classifier asks), rebase routinely, full CI green before landing.
- Verification per batch: `go build ./...`, `go test -race ./...`, lint
  (default + integration). Integration batches additionally run the real
  opt-in suite with the local stack up; if the stack is down, ask the user to
  start it — never skip silently. Scripts smoke via wrappers.

## Enforcement

- `docs/go-standards.md` carries the readability checklist; the
  `google-go-style` skill is the reference for Go changes.
- Lint cannot measure readability; the newcomer test and review gates do.
- The newcomer rule is stored in user memory (feedback-newcomer-code-test).

## Estimates

B1: one large file, expect 2–3 review iterations. B2: small, flag-driven.
B3: two files plus helper tests. B4+: ~7 batches of 2–3 test files. Total
roughly 12–15 batches across sessions; each batch independently landable.