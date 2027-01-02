# Runbook — Tunnel Manager

Inspect a host, diagnose a broken or unsafe link, and recover service without losing the saved inventory.

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
vrooli scenario wait tunnel-manager
make status
make logs
make stop
make test
```

Do not start API/UI binaries directly. The lifecycle owns process
naming, ports, health checks, and logs.

## Operator Procedures

All scenario commands support proto-typed `--json`. Domains map to the
CLI verbs in [`../concepts/DOMAINS.md`](../concepts/DOMAINS.md).

| Goal | Command | Notes |
|---|---|---|
| Check tunnel status | `tunnel-manager tunnel status` | cloudflared managed-resource state, `/ready`, HA connections, degraded-mode signal. |
| List / inspect exposure | `tunnel-manager routes list` / `tunnel-manager exposure list` | Reads the exposure manifest (SSOT) or reconciled exposure state. |
| Expose / lease a scenario | `tunnel-manager exposure expose <scenario>` | Creates a LEASED route, ensures the scenario is running, and requests ingress. Default TTL ≈ 1 week. |
| Extend a lease | `tunnel-manager exposure extend <lease_id>` | Sets a fresh deadline on a live lease. |
| Revoke a lease | `tunnel-manager exposure revoke <lease_id>` | Retracts ingress and leaves the saved leased address off. |
| Run probes | `tunnel-manager probes run` | Internal probes the local port; external probes the public URL end-to-end. |
| Run port audit | `tunnel-manager audit run` | Verifies each exposed scenario's `service.json` fixed UI port matches the manifest; reports mismatches/missing/ranged ports. |
| Manually trigger recovery | `tunnel-manager recovery run` | Forces a recovery cycle through `vrooli resource restart cloudflared`. Background recovery is **default-on** (opt out with `TUNNEL_MANAGER_RECOVERY_SCHEDULER_DISABLED=1`); use manual recovery when escalating an incident. |
| Configure Cloudflare credentials | `tunnel-manager config credentials-status` / `credentials-set` / `credentials-clear` | Reads and writes the canonical Vrooli credential authority; environment variables are not accepted as credential sources. Supply API tokens with `--api-token-stdin`, never as a flag value. |
| Switch remote/local mode | `tunnel-manager config mode --target <remote\|local>` | Remote = Cloudflare API ingress (needs complete credentials); local = generate `~/.cloudflared/config.yml`. **Pure — never writes ingress; run `config sync` after to apply.** |
| Inspect / sync config | `tunnel-manager config get` / `tunnel-manager config sync` | Additive reconcile: adds desired hostnames, preserves unmanaged/foreign ones. Add `--prune true` to remove orphaned entries. |
| Inspect ingress drift | `tunnel-manager drift list` | Classifies every live/desired/tracked hostname (managed/missing/external/orphaned/ignored/unmanaged). Read-only. |
| Adopt an unmanaged hostname | `tunnel-manager drift adopt <host> [--scenario <s> \| --target <url>]` | Brings drift under management as a scenario or external route + records ownership. |
| Acknowledge an external hostname | `tunnel-manager drift ignore <host> [--note <text>]` | Marks it IGNORED; reconcile never pushes or prunes it. |
| Remove one ingress hostname | `tunnel-manager drift prune <host>` | The only per-entry removal path; clears live ingress + ledger. |
| Add an external route | `tunnel-manager routes create --external --subdomain <s> --target <url>` | Exposes a non-scenario target through the tunnel; reconciles as `external`. |

### Auto-recovery: default-on, managed-resource and presence-gated

Background recovery is **default-on** (opt out with
`TUNNEL_MANAGER_RECOVERY_SCHEDULER_DISABLED=1`, symmetric with the probe and
exposure schedulers). Every minute the engine probes cloudflared's `/ready`
(`$TUNNEL_READY_URL`, exported from the managed cloudflared resource); after 3 consecutive failures it requests
`vrooli resource restart cloudflared` through the control plane and polls
`/ready` back to 200. The control plane owns platform-specific supervision,
privilege, start-limit handling, and process lifecycle.

- **Managed lifecycle ownership** — tunnel-manager does not invoke an OS
  service manager or privilege escalation directly. Resource registration and
  restart errors are recorded as recovery failures and flow through the same
  control-plane lifecycle used by every other managed resource.
- **Tunnel-presence self-gate** — on a host with no registered `cloudflared`
  resource, recovery stays dormant (logs `no managed cloudflared resource present; recovery
  dormant`, status stays idle, no failures counted, no restart attempted). A
  cloudflared resource enabled after start is picked up on the next tick without a
  scenario restart.
- **Precondition:** `/ready` depends on the managed cloudflared resource
  exposing metrics (`--metrics`/`TUNNEL_METRICS` on the managed resource endpoint). A token tunnel
  started without metrics makes `/ready` always-fail; the presence-gate still
  prevents flapping (resource registered but never ready → 3 fails → restart → still not
    ready → backoff → circuit), but recovery cannot confirm success. Ensure
    metrics are enabled on hosts that rely on auto-recovery.

#### When auto-recovery trips the circuit breaker

The `recovery` engine uses exponential backoff and a circuit breaker. After
5 failed recoveries the breaker opens and attempts stop for a cooldown to
avoid a restart storm:

1. `tunnel-manager tunnel status`, `tunnel-manager probes run`, and
   `tunnel-manager probes classify` — classify the failure. Current
   classes are healthy / tunnel-down / scenario-down / config-drift;
   Cloudflare outage and DNS failure require future signals.
2. If it is **config drift**, run `tunnel-manager config sync`.
3. Once root cause is addressed, `tunnel-manager recovery run --force true` resets and
   re-attempts; this clears the breaker on success.
4. Review the recovery event log (see
   [`OBSERVABILITY.md`](OBSERVABILITY.md)) before and after.

### Relationship with vrooli-autoheal (single owner)

Tunnel Manager is the **single authoritative owner of cloudflared
restart**. `vrooli-autoheal`'s cloudflared check is downgraded to
**alert-only** (defense-in-depth) so the two never duel over restarts. If
you observe autoheal restarting cloudflared, that is a misconfiguration —
confirm autoheal is alert-only before manually recovering. See
[`../internal/DECISIONS.md`](../internal/DECISIONS.md).

### Reviewing and resolving ingress drift

TM is non-destructive: it never removes ingress it does not own. After
switching to remote mode (or any time the live tunnel may have entries TM
did not author), reconcile the picture before applying:

1. `tunnel-manager drift list` — see every hostname classified. `unmanaged`
   entries are live but TM neither created nor acknowledged them.
2. For each `unmanaged` entry, decide:
   - It belongs to a scenario you want TM to manage →
     `tunnel-manager drift adopt <host> --scenario <name>` (the local port
     is read from the live target).
   - It points at a non-scenario service you want to keep →
     `tunnel-manager drift adopt <host> --target <url>` (becomes an
     external route).
   - It is legitimate but TM should never touch it →
     `tunnel-manager drift ignore <host> --note "<why>"`.
   - It is stale and should go → `tunnel-manager drift prune <host>`.
3. `tunnel-manager config sync` — additively publish the desired manifest.
   Foreign/ignored entries remain intact. Add `--prune true` only to clear
   **orphaned** entries (routes TM made that are now gone).

**Local-mode round-trip caveat:** in `local` mode, "live" is parsed from
`~/.cloudflared/config.yml`, and only the ingress shapes TM understands
(`- hostname:` / `service:` pairs) round-trip. A sync merges and preserves
those, but an entry written in a shape TM cannot parse will not survive a
rewrite. For full-fidelity drift handling on a tunnel with hand-authored
config, prefer `remote` mode (the Cloudflare API is the source of truth)
or back up `config.yml` before the first sync. The previous file is always
backed up to `config.yml.backup.<timestamp>` on write.

## Common Incidents

### Remote access is ending

Check `tunnel-manager exposure leases` and `tunnel-manager routes list`. A closing lease records unfinished work, even when the saved address is off. Assume the external link could still respond. Review provider errors and credentials, then use `tunnel-manager exposure reconcile` to retry pending withdrawals and reap expired grants. This operation covers all eligible apps. Confirm the lease reached a terminal state and check the address again from another network. Avoid creating a replacement grant while closure is unresolved.

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `tunnel-manager status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |

## Backup / Restore

Tunnel Manager keeps local SQLite state at the path `api-core/storage` resolves for it. Back up the
database before major host maintenance or before replacing the local
stack data directory.

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| SQLite database | Stop the scenario, copy the database file under `${SCENARIO_DATA_DIR}/tunnel-manager.db`, then restart. | Stop the scenario, restore the copied DB file to the configured path, ensure ownership/permissions match the runtime user, then `make start`. | active |
| Blob files | n/a | n/a | No blob domains today. |

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect logs | as needed | `make logs` |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |
| Validate auto-recovery (induced-failure soak) | after recovery/cloudflared changes; operator-attended | see below |

### Induced-failure soak (verify the recovery loop end-to-end)

Proves detection → actuation → readiness end to end. Run it only on a host
where the `cloudflared` managed resource is registered and its control-plane
lifecycle is authorized.

1. `vrooli scenario restart tunnel-manager`; confirm the recovery scheduler
   started (API log; no `recovery dormant` line — the cloudflared resource is
   registered).
2. Stop the managed resource through the control plane:
   `vrooli resource stop cloudflared`. This keeps the induced failure inside
   the normal resource lifecycle and avoids a second supervisor.
3. Within ~3 evaluation ticks (~3 min) expect: detection → managed-resource
   `restart` → `/ready` back to 200 → a new `recovery_events` row with
   `outcome=success` (`tunnel-manager recovery events` or the SQLite
   `recovery_events` table).
4. Confirm a tunnel hostname is reachable end-to-end through Cloudflare again.

If the breaker is open from prior testing, `tunnel-manager recovery run
--force true` resets it. Restore the resource to its intended enabled state
with `vrooli resource enable cloudflared` after the soak.

## Rotating a compromised Cloudflare connector token

Cloudflare's [tunnel token guidance](https://developers.cloudflare.com/tunnel/reference/tunnel-tokens/) requires rotation and disconnection of existing connections after compromise. Confirm an independent access path and a recovery plan first: four HA connections can belong to one connector, and disconnecting them can interrupt every exposed service.

Credential mutations require a verified, unexpired `tunnel-manager:write` principal; the legacy optional static operator token alone is insufficient. Run `tunnel-manager config bootstrap --use-stored-api-token --rotate-connector-token --dry-run` to check tunnel visibility and the connector-token fetch path. This cannot prove Cloudflare write permission or future availability. Once recovery is ready, omit `--dry-run` to rotate the secret on Cloudflare and fetch and store the replacement in the credential authority; this does not disconnect or restart connectors. Cloudflare requires Tunnel Write or an equivalent connector write permission.

If a rotation call fails or its outcome is uncertain, do **not** request a new rotation. Run `tunnel-manager config bootstrap --use-stored-api-token` to reconcile the durable rotation intent: it reapplies the same encrypted, previously chosen secret if the old connector remains current, and stores the matching replacement. If Cloudflare returns an independently changed connector, reconciliation stops for investigation. Startup also attempts recovery. Leave the existing connector running until recovery is ready; its old token cannot establish new connections after a successful rotation. A failed fetch does not overwrite the stored token. Coordinate out-of-band Cloudflare changes while an intent is pending.

If both tunnel-manager and cloudflared are stopped while an intent is pending, normal startup cannot launch its required connector until reconciliation. From an independent local access path, run `vrooli scenario start tunnel-manager --best-effort` to start the API with the failed dependency reported. This also permits other dependency failures, so inspect the startup result and do not treat it as tunnel readiness. Startup retries failed reconciliation once per minute; inspect credential status and use the authenticated bootstrap command above to retry immediately. Then run `vrooli resource start cloudflared` through the control plane. Its launch guard rejects startup until the intent is cleared. Neither the best-effort start nor reconciliation automatically starts the connector afterward.

The managed cloudflared resource materializes the authority-backed token at launch. Coordinate the documented Cloudflare connection cleanup and a controlled managed-resource restart, then verify `tunnel-manager tunnel status`, a fresh `tunnel-manager tunnel scrape`, and an external route. Connection cleanup may cause an outage even with a healthy current connector; it also terminates any unauthorized connector. Avoid putting either credential in shell history, process arguments, logs, or tickets.

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment tiers and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — logs, metrics, and health signals
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
