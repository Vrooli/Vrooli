# Testing — Source repository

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

- [api/internal/source/source_test.go](../../api/internal/source/source_test.go)
  exercises closure-to-archive integrity with temporary filesystem fixtures.
  It must not initialize or mutate a Git repository; source bytes, per-file
  manifest hashes, archive digest, and deterministic output are the oracles.
- [api/handlers/source/service_test.go](../../api/handlers/source/service_test.go)
  exercises durable artifact identity and the verified export chunk contract
  with temporary files and in-memory callbacks. It must not bind a network
  socket or invoke Git; ordered offsets, terminal digest, refusal before the
  first chunk, and exact archive bytes are the oracles.
- [api/handlers/health/handler_test.go](../../api/handlers/health/handler_test.go)
- [ui/src/App.test.tsx](../../ui/src/App.test.tsx)
- [ui/src/api/health.test.ts](../../ui/src/api/health.test.ts)
- [ui/src/layout/AppShell.a11y.test.tsx](../../ui/src/layout/AppShell.a11y.test.tsx)
- [cli/app_test.go](../../cli/app_test.go)
