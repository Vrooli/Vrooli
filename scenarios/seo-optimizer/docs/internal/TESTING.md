# Verify each customer workflow

## Shared guidance

Use Test Genie to run the scenario phases. From the repository root run `test-genie execute seo-optimizer unit docs --wait`. Preserve the run identifier and inspect skipped checks. Run the explicit seo phase only for a release assessment.

## Scenario-specific testing

Use [workflows](../concepts/FLOWS.md) to choose a positive case and a negative control. From api run `go test -race -count=1 ./...` with the [disposable database roles](../workspace.md). From ui run `pnpm test`. For private repair, follow the [keyboard and touch example](../reference/private-execution.md).

## Acceptance evidence

Use the [product targets](../../PRD.md) to separate local checks from broader release claims.

| Target | Evidence to inspect |
|---|---|
| Visitor evidence (OT-P0-001) | Compare source, phone and desktop. Keep a broken fragment control on an otherwise complete page. |
| Private execution (OT-P0-002) | Replay a start and inspect a stop, retry and independent result. |
| Project isolation (OT-P0-003) | Use distinct owners sharing a URL and verify denied cross-project reads and stale writes. |
| Guided workflow (OT-P0-004) | Walk through first visit, reload, empty report, error recovery and phone navigation. |
| Decisions (OT-P0-005) | Change the goal and replay a rule against a counterexample. |
| Measurement (OT-P1-001) | Compare a missing day with a recorded zero and reject an unrelated property. |
| Editorial planning (OT-P1-002) | Move a prerequisite and inspect dependent dates and owner receipts. |
| Discovery (OT-P1-003) | Save a prospect twice and distinguish eligibility from a verified placement. |
| Controls (OT-P1-004) | Disable a connection and verify denial at the API. |
| Hosted isolation and funding (OT-P2-001) | Require deployed-role verification, purge rehearsal and a reconciled owner quote. |
| Outcome validation (OT-P2-002) | Compare observed customer completions against an alternative after independent release verification. |
