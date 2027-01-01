# Verifying Atlas

Test the decisions a user makes and the boundaries that could invalidate them. A screenshot cannot certify a reader and a compiler cannot certify a market.

## Current Scaffold

| Claim | Strong evidence | Failure case |
|---|---|---|
| A shared plan survives interruption | SQLite service and CLI with fresh reload, pinned cursor, historical fork, exact retry and competing commit | Reused key with different bytes, stale revision, invisible lost update |
| The interface remains usable at scale | Live browser, paged world reads and 200,000 generated placements | Search final ID, archive parent, zoom repeatedly, switch worlds while reads run |
| A connection is useful | Candidate rationale and review, independent manifest and import evidence | Incomplete scan, one provider with several responsibilities, conflicting mappings |
| A producer can change | Assessment, current readers and a joint observation | Expiry, contradictory observations, wrong environment, stale pins and absent checks |
| Money is conserved | Shared-market union, allocation, explicit zero, measured receipts and offer updates | Move a placement, replay without payment evidence, compare with holding cash |
| A proposed artifact can be recovered | Exact byte review, owner checks and receipts in an isolated filesystem | Wrong authority, changed base, interrupted install and equal bytes with unknown authorship |
| A proof still applies | Recompute from pinned inputs and audit the Lean declarations | Change one premise or introduce a planted error |

## Commands

From the scenario directory with the supported CLI and UI running, use

```sh
test-genie execute tech-tree-designer structure unit api business quality --json
make endpoints
(cd api && go test ./...)
(cd cli && go test ./...)
(cd ui && pnpm type-check && pnpm lint && pnpm test && pnpm build)
python3 -B test/test_setpoint_read.py
python3 -B test/field/replay.py --repo "$(git rev-parse --show-toplevel)"
python3 -B test/release_parity.py
set -o pipefail
python3 -B formal/verify.py | diff -u formal/receipt.json -
```

Use the Test Genie run handle to reattach if the client disconnects. Release parity requires Python Playwright and Chromium. Set the CHROME environment variable to an installed executable if needed. Replay runs real Go handlers with controlled dependencies and an isolated source overlay. The field fixture records a response mutation, both reader outcomes, the wrong-target control and an unrelated addition. Parity compares the exported browser result, HTTP result and installed command against the normalized recorded result. Run the handler test separately to detect checkout drift.

The [formal guide](../../formal/README.md) specifies the toolchain and procedure for an edited path. [Performance](PERFORMANCE.md) defines cohort-specific measurements and [world qualification](WORLD-QUALIFICATION.md) records the scope.

## Future Coverage

Repeat the decision exercise with a fresh operator. Compare graph alone with the recorded field evidence, then change a relevant premise. Check that the person identifies the affected reader, preserves uncertainty and can find the prior decision. Separately qualify authenticated multi-user operation, real owner conformance and recurring business value before relying on those claims.

## Requirement Tags

The experience directory links journeys to their original product requirements. A passing suite is evidence about the exercised behavior. Keep historical requirement and acceptance records under their respective owners. The Program Runtime command `program-runtime library run tech-tree-designer.setpoint-read` reports unavailable measurements explicitly.

## Cross-References

[Boundaries](SEAMS.md) · [Limitations](PROBLEMS.md) · [Flows](../concepts/FLOWS.md) · [Verification criteria](../../experience/README.md)
