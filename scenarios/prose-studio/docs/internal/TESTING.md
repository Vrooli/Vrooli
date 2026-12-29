# Testing — Prose Studio

## Shared guidance

- [Test authoring standard](/docs/testing/UNIT-TEST-AUTHORING.md): boundaries,
  fixtures, and independently justified expectations.
- [Execution and validation scope](/docs/TESTING.md): focused checks and Test Genie.
- [Shared harness recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md): API, UI, CLI,
  cancellation, workflow replay, and coverage configuration.

The recipes describe template mechanics. This guide owns local behavior, test
prerequisites, fixtures, and exceptions; local test sources and configuration
identify the helpers and gates this scenario currently uses.

## Scenario-specific testing

Existing local entry points (choose the domain test for the behavior you change):

- [api/handlers/health/handler_test.go](../../api/handlers/health/handler_test.go)
- [ui/src/App.test.tsx](../../ui/src/App.test.tsx)
- [ui/src/api/health.test.ts](../../ui/src/api/health.test.ts)
- [ui/src/layout/AppShell.a11y.test.tsx](../../ui/src/layout/AppShell.a11y.test.tsx)
- [cli/app_test.go](../../cli/app_test.go)
- Local audience acceptance: run `go test -count=1 -run '^TestAudienceAcceptance' ./internal/prose` offline; the opt-in Gateway invocation, timeout and case list are in [writing-desk](../guides/writing-desk.md#audience-acceptance-checks).

## Library and training checks

Exercise the [state transitions](../concepts/FLOWS.md) against an isolated store. See [desk recovery](../operations/DESK.md) for the migration, rollback and restore rehearsal. In `ui`, run `pnpm exec vitest run src/v5` to cover navigation, recovery and selection handling. In `api`, run `go test ./internal/prose ./internal/models ./handlers/studio` to check write preconditions, diff application, export and training rights. A test double cannot establish GPU readiness, train a production adapter or authorize remote access.

## Cross-references

- [Seams and dependencies](SEAMS.md)
- [UI architecture](../concepts/UI-ARCHITECTURE.md)
- [Workflow ownership](../concepts/FLOWS.md)
