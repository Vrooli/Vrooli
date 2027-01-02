# Flows — Tunnel Manager

Follow one publication through startup, sign-in verification, withdrawal and retry. Separate probes and recovery can change what is reachable while a grant exists.

## Flow Inventory

The health endpoint reports state without changing it. The following operations change or inspect access.

The scheduler runs exposure reconciliation, probes and recovery at boot and on their own intervals. See [configuration](../reference/configuration.md) for overrides.

| Flow | Domain | Trigger | Outcome | Statefulness | Validation |
|---|---|---|---|---|---|
| Expose-on-demand (lease) | `exposure` | API/CLI/operator/another scenario chooses a duration. | Scenario reachable at a public URL; LEASED route + lease persisted. | Resolve target → persist grant → enable route → apply ingress. Failure enters withdrawal. | Target Level 4–5 (ordered, externally-effecting). |
| Lease expiry / reap | `exposure` | Scheduler finds elapsed or closing leases, or manual `Reconcile`. | The address of an expired lease is switched off and kept; lease marked expired. CORE routes are never touched, and nothing is published. | Time-driven; safe re-run. | Implemented with service tests + scheduler tests; target Level 3 model remains. |
| Probe cycle | `probes` | Boot + periodic tick + manual RPC. | Internal/external reachability results are persisted for each enabled route. | Concurrent bounded HTTP probes; best-effort per-result persistence; safe re-run. | Implemented with service tests + scheduler tests; target Level 3 model remains. |
| Auto-recovery evaluation | `recovery` | Boot, periodic evaluation or a manual request. | cloudflared restarted after thresholded `/ready` failures; recovery event logged. | Backoff + circuit breaker; states open/closed (half-open planned); single-owner restart. | Implemented with policy tests + scheduler tests; target Level 5 model remains. |
| app-monitor exposure-query | `exposure` | app-monitor "open in new tab" calls `IsExposed` / `Expose`. | Tunnel URL returned (creating a short lease if needed). | Read-or-create; reuses Expose-on-demand when not yet exposed. | Target Level 3 (consumer change is a separate task). |

## Flow Details

Document each real flow here with its owner domain, trigger, inputs,
ordered steps, outputs, failure modes, retry/cancel behavior, tests, and
generated subpackages. The worked example below shows the expected shape.

### Expose-on-demand (lease)

1. `ExposureService.Expose` validates the duration and serializes changes for one app. An unfinished withdrawal blocks another grant. An ambiguous destination or a CORE route requires a separate decision.
2. For a scenario, resolve its fixed UI port and delegate startup to Vrooli. For a saved local web app, verify that the loopback listener still belongs to the process observed by `CheckLocalApp`. A status code alone cannot establish ownership.
3. Recheck the deadline after startup. Save a new grant or update the active one before enabling the route. Apply ingress for that address through the config domain. Follow the [sign-in guard](../reference/gated-ui-authentication.md) before handing off the URL.
4. On failure after saving the grant, begin withdrawal. Check the saved result before retrying. On success the caller receives the lease and address. Probe history is a separate observation.

`ExtendLease` replaces the deadline on a live lease. A duration starts from the current time. An explicit date must still be in the future. Choosing `until_stopped` removes the automatic deadline while preserving the revocable lease.

### Lease expiry / reap

Explicit revocation, failed publication and automatic expiry use the same withdrawal path. Save `closing` first. Switch off the leased route, retract managed ingress, release any port assignment owned by the broker and record `expired` or `revoked`. Keep the disabled address for reuse.

If withdrawal fails, the next reconciliation retries closing leases even when the route is already disabled. A disabled route alone cannot prove that the remote address has closed. Reconciliation leaves CORE addresses alone. A local web app must still pass its process check regardless of the deadline. If the listener changes or ownership evidence is lost, reconciliation starts withdrawal.

### Probe cycle

- Owner domain: `probes` (reads `routes`, writes probe history).
- Trigger: API boot, periodic scheduler tick, or manual
  `ProbesService.RunProbes`.
- Inputs: enabled routes from the exposure manifest.

```
load enabled routes
  │
  ▼
for each route:
    GET http://localhost:<port><health_path>
    GET https://<subdomain>.<domain><health_path>
  │
  ▼
persist internal + external results
  │
  ▼
classify latest internal/external pairs
```

- Outputs: probe history rows and route classifications.
- Failure modes: route manifest read failure aborts the cycle; individual
  probe transport/status failures persist as probe results; individual
  persistence failures are best-effort and do not fail the full cycle.
- Retry/cancel: scheduler retries on the next tick; HTTP requests receive
  context cancellation from API shutdown.

### Auto-recovery evaluation

- Owner domain: `recovery` (reads `tunnel`/`probes`; single authoritative
  owner of cloudflared restart).
- Trigger: manual `Recover`, or background `Evaluate` unless
  `TUNNEL_MANAGER_RECOVERY_SCHEDULER_DISABLED=1`. The current
  automatic signal is `/ready`; HA-connection driven evaluation is
  deferred until the tunnel metrics scheduler feeds that state.

```
detect (recovery: /ready; future: tunnel HA connections + probes)
  │
  ▼
classify (probes): healthy | tunnel-down | scenario-down | config-drift
  │
  ▼
if circuit breaker OPEN → alert only, do not act
else select action by class:
    tunnel-down / HA=0   → restart cloudflared (Vrooli resource lifecycle)
    config-drift         → re-push ingress (config Sync)
    scenario-down        → defer to exposure/lifecycle, not a tunnel restart
  │
  ▼
apply with exponential backoff; record recovery_events row (trigger, action, outcome)
  │
  ▼
re-probe → success closes breaker; repeated failure opens breaker (alert-only)
```

- Outputs: restored tunnel/ingress + a `recovery_events` audit row.
- Failure modes: repeated failures trip the circuit breaker into alert-only
  to avoid restart storms on foundational infra (explicit operator
  decision, see [`../internal/DECISIONS.md`](../internal/DECISIONS.md)).
- Retry/cancel: backoff between attempts; breaker bounds total attempts.
  `vrooli-autoheal` must be alert-only so the two never duel.
- The runtime recovery snapshot uses one four-state status lifecycle:
  `idle → monitoring → recovering → idle|monitoring|circuit_open`. An open
  circuit can return to `idle`, `monitoring`, or `recovering` only after the
  cooldown expires or a forced manual attempt bypasses the guard. The domain
  owner is `RecoveryState.TransitionStatus`; the in-flight and circuit-open
  conditions are derived from status, and the wire-level `circuit_open` field
  remains a derived projection for existing consumers.

### app-monitor exposure-query

- Owner domain: `exposure` (the app-monitor-side consumer change is a
  separate task, not this scenario).
- Trigger: app-monitor "open in new tab" calls `IsExposed(scenario)` or
  `Expose(scenario)`.

```
IsExposed(scenario)?
  ├─ yes → return existing public_url
  └─ no  → Expose: run Expose-on-demand (short lease) → return new public_url
```

- Outputs: a tunnel URL the new tab opens.
- Failure modes: same as Expose-on-demand when a new lease is needed.
- Retry/cancel: caller may retry; reuses the existing route if already
  exposed (no duplicate route).

## State Machines

List each modeled flow's states, illegal transitions, and how they are
enforced. Plain CRUD with no ordering constraints does not appear here.

> No `*.flow.json` contracts or Quint models exist yet. The exposure
> service currently enforces the rules in Go with unit tests; formal flow
> contracts remain a maturity follow-up.

The recovery status edge table and invalid-state matrix live in
`api/internal/recovery/lifecycle_test.go`; service tests continue to verify
the managed restart and event-persistence paths. `RecoveryState` itself is an
in-memory snapshot, while recovery events remain the persisted audit log.

| Domain/Flow | States | Illegal Transitions | Enforcement |
|---|---|---|---|
| `exposure` / Expose-on-demand | requested, target checked, lease saved, ingress applied, closing | ingress before grant, new grant while closing, extension after the deadline | Implemented in `api/internal/exposure` with service, module, and scheduler tests; formal flow contract remains a maturity follow-up. |
| `exposure` / lease lifecycle | active, closing, expired, revoked | extend after expired/revoked, reap a CORE-backed scenario's route, resurrect a revoked lease | Implemented in `api/internal/exposure` service/repository tests; formal flow contract remains a maturity follow-up. |
| `recovery` / circuit breaker | closed, open | act while open unless forced; restart before threshold; restart during backoff window | Implemented in `api/internal/recovery` with service + scheduler tests; formal flow contract remains planned. |

## Maturity Ladder

Service tests verify transition rules. SQLite tests check persistence. Scheduler tests exercise boot and periodic retries. Use the [testing guide](../internal/TESTING.md) to select evidence for the change.

## Production Shape

The API shares each scheduled service with its Connect handlers. An operator action and a timer can reach the same app. Serialize changes per app and re-read a pending lease before acting on it. A process restart loses in-memory locks, so the stored closing state must be enough to finish the job.

## Deferred / Unmodeled Flows

| Flow | Risk | Next Step |
|---|---|---|
| Exposure/recovery formal models | Runtime code and unit tests enforce the rules, but no executable `flow/` contracts or Quint models exist yet. | Scaffold `flow/` contracts for Expose-on-demand, lease lifecycle, and the recovery circuit breaker if those workflows gain additional ordering risk or regressions. |
| Mode switch (remote↔local) | Implemented and covered by service/API tests, but not yet promoted to a formal temporal model. | Model only if mode migration grows additional ordering risk beyond the current sync/switch service tests. |

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — owning domain map
- [`DATA.md`](DATA.md) — persisted state and retention
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — side-effect boundaries
- [Shared harness recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md#temporal-workflow-tests) — matrix and trace testing


## Desktop sessions

The embedded manager lists UI bundles from the application manifest. The authenticated desktop runtime selects a compatible running UI for each candidate. An unavailable peer drops out of the picker independently. Repository overrides, development port assignment and scenario startup are outside this path.

Before opening access, save the exact address and UI port. The manager checks that port and listener before and after publication, on extension and during reconciliation. If the runtime moves the UI, the old session closes. In Web Console, review both ports and choose **Update saved port** before starting again. The adapter sends the reviewed route revision in `UpdateRoute.expected_updated_at`. Tunnel Manager rejects a stale revision before merging the change and checks the revision again at the database write. Manual sync excludes stale scenario targets. Withdrawal works even when runtime discovery is down.

The desktop tests under `api/internal/exposure` run with a temporary bundle, an authenticated runtime fixture and a real loopback listener. They exercise port changes and loss without publishing a public address.
