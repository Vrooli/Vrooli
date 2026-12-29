# Testing — Tunnel Manager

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

Run `vrooli scenario test tunnel-manager` for the scenario suite and follow the wait command it prints. For a focused change, follow the [state transitions](../concepts/FLOWS.md) and test the owning domain and the caller that interprets its result.

| Behavior | Evidence to check |
|---|---|
| Publication | In `api/internal/exposure`, advance the clock during startup and fail ingress after the grant is stored. Ensure no expired grant is handed off. |
| Withdrawal | Fail remote cleanup after the local route switches off. Retry from persisted state. Confirm that the address remains saved and no second grant can race the cleanup. |
| Identity | Compare the Access setup with an anonymous outside request. Check that an inconclusive result cannot authorize a new handoff. |
| UI | Use tests beside `ui/src/remote` for inventory filters, deadlines, confirmation, post-publication checks and partial failure. Exercise direct links from the [experience index](../../experience/index.json) on desktop and phone. |
| Host integration | Check the Web Console route against the same saved lease before and after a duration change. A pending close must remain visible to the host. |
| CLI | Compare human output and typed JSON for an ordinary deadline, an indefinite grant and a pending closure. |

Use a fake ingress client, a controlled clock and the managed-resource test seam for restart paths. Never restart the host tunnel or publish a real address from a test. A recording made against fixtures demonstrates the interaction. A successful remote connection needs separate evidence from an authorized installation.

Tag the assertions that exercise each requirement with `[REQ:ID]`. Verify references with `vrooli scenario requirements validate tunnel-manager --json`.

## Page evidence and response states

Run `test-genie execute tunnel-manager experience-contract workflow` for the live page matrix. Each page declares one named region and its route. The same route cannot deterministically produce loading, successful and failed responses. Keep those states in the page vocabulary. Only add a state setup if navigation actually creates that state. `Experience.test.tsx` guards against duplicate route setups.

For a request failure, hold the inventory response in the browser, assert the loading state, then respond with an unavailable error. Verify that a missing inventory never becomes a count of zero, an inactive badge or an invitation to publish. Restore the response and retry. Exercise partial failures separately by returning a valid inventory alongside a failed activity request. The tests in `Home.test.tsx` and `Operations.test.tsx` cover these distinctions.

Drift and exposure tables search all results before displaying ten rows at a time. Test both the last page and a filter change. After pruning, verify that the next visible page has valid rows and the action still names the intended host.

## Verify an eight-hour grant locally

From the API directory, run `go test -race ./handlers/access -run '^TestGrantJourney$' -count=3`.
The test sends Connect requests through the production handlers and checks the lease,
route ownership and history in a fresh SQLite database. A local TLS endpoint and
fixtures for DNS, Cloudflare and the desktop runtime keep public routes untouched.
The test distinguishes the configured sign-in policy from current outside evidence.

For video evidence in a development checkout, start Tunnel Manager and run
`python3 lifecycle.py` in `.vrooli/work/tunnel-manager` with Playwright, Chrome
and FFmpeg installed. Each viewport gets a separate test server. The recording
script checks the revoked lease ID against SQLite. Physical phone sign-in and
public withdrawal still require a dedicated test domain and authorized accounts.
