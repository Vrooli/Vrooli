# Testing — Book Studio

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

From the scenario directory, run the focused repository checks with
`PYTHONPATH=api/src python3 -m unittest discover -s api/tests`. The
[edition review tests](../../api/tests/test_edition_review.py) generate editable
and fixed-layout packages in a temporary directory. They exercise invalid imports,
proof corruption, anchored note isolation, and interrupted writes. The test
requires only Python 3.11 or later. Authenticated transport and lifecycle restart
still need scenario-level evidence.

From `api/`, set `BOOK_STUDIO_FIXTURES` to the private run directory containing
`studio-intake-fixtures.json` and run `GOWORK=off go test ./...`. The
[HTTP fixture replay](../../api/review_integration_test.go) uses the real Go
handler, shared local-session provider, Python worker, and exact planner and
picture-book proofs. It restarts the isolated HTTP server and checks both
histories and all four downloads. Provider configuration in the managed
scenario and browser interaction still need separate evidence.

## Binary startup

`api/main_e2e_test.go` uses `api-core/boottest` to build this API, verify its
health identity in isolated storage, and check shutdown. Keep the expected
service name in the scenario test. Shared process machinery and failure
regressions live in `packages/api-core/boottest`; see its package README section
for configuration and evidence limits. The existing E2E gate runs this test.
