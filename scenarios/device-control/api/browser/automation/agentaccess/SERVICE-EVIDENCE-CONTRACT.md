# Browser session evidence and settlement

Device Control closes a session and records its measured outcome. Agent Manager verifies the signed run, browser grant, service principal and operation grant before accepting trusted evidence. A successful close can return a warning when the proof cannot be submitted. A pending or missing receipt is not proof of billing.

## Separate the two evidence paths

| Agent Manager route | What the caller can establish |
|---|---|
| `POST /api/v1/browser/record-evidence` | A run agent can report progress. These reports cannot certify a session or authorize settlement. |
| `POST /api/v1/browser/evidence/authorize/{run_id}` | The Device Control service can check or request approval to record evidence for the exact active run. This route takes no body and records no session. |
| `POST /api/v1/browser/evidence/{run_id}` | The broker submits a bounded, opaque proof reference for an authenticated closed session. Agent Manager verifies the claim with Device Control before accepting it. |

See [Agent Manager's handlers](../../../../../agent-manager/api/internal/handlers/browser_capability.go) and [the broker recorder](evidence.go). The basic browser grant and the trusted evidence authorization serve different purposes. An ordinary agent can work in an isolated browser without a grant to attest usage.

## Authorization

The [Device Control service declaration](../../../../.vrooli/service-principals.json) identifies `device-control-agent-manager` with audience `scenario-authenticator:agent-manager` and capability `agent-manager:write`. Ingest also requires a verified active run token, the browser grant for that run and approval for `browser-evidence.record` on `agent-manager:run/<run_id>`. Agent Manager derives the target from the verified run and rejects mismatches. Its existing authorization service handles review, expiry and revocation.

The reverse callback uses `agent-manager-browser-evidence-verifier`, audience `scenario-authenticator:device-control` and scope `device-control:browser-evidence.verify`. The verification endpoints accept only that service role. The callback passes the proof reference and run binding without forwarding the agent's identity headers.

Both services use their credential owner. Declarations alone cannot authenticate requests. Inspect the current [authorization contract](../../../../../../docs/concepts/AUTHORIZATION.md) before changing service access. Never place credentials or a proof reference in chat, a script argument, a workflow input or a transcript.

## Proof lifecycle

1. The [broker](broker.go) finalizes the session under its immutable lease. Its [proof authority](evidence_proof.go) binds an opaque random reference to the run, grant, session, owner, lease, profile, backend and closed summary. The retained entry expires after five minutes. Ordinary browser actions already refuse the closed session.
2. Agent Manager checks admission and calls `POST /api/v1/browser/internal/evidence-proof/verify`. Device Control verifies the retained binding and returns the bounded closed observation. The caller cannot supply a replacement session, time, action count or byte count.
3. Agent Manager persists the accepted claim and calls `POST /api/v1/browser/internal/evidence-proof/consume`. A repeated consume of the same reference and run is safe after a lost response. An expired proof cannot establish a new claim.
4. The original session owner can request `{"operation":"receipt"}` on the browser task route. The broker checks the caller and exact grant before returning the session’s settlement status and any recorded receipt. There is no caller-selected business account or reservation lookup.

The summary counts elapsed session time and operations at the broker's evidence boundary. It includes failed actions. Byte counts measure serialized payloads for covered browser operations. They do not measure total network traffic or compute. Keep page text, cookies, field values, screenshots, credentials and raw leases out of trusted evidence. The billing owner retains responsibility for reservations, consumption and settlement.

For client behavior see [Run a browser harness](../harness/README.md). For cross-surface checks see [Browser and device control for agents](../../../../../../docs/architecture/agentic-browser-device-control.md).
