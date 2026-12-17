# Runbook: Compute Manager

This document records operator procedures for running, diagnosing,
recovering, and maintaining the scenario.

> **Status: partially exercised.** The provider, instance, metering,
> reconciliation, expiry and enrollment command surfaces exist and have fake
> boundary coverage. Provider-live procedures remain pending because the
> optional Hetzner credential and a target environment are not available.


Use this document to answer:

- How do I start, stop, and inspect the scenario?
- What checks should I run during an incident?
- How do I back up or restore state?
- Where should operational issues be recorded?

Two facts shape everything here, and they are worth stating before the
procedures. First, this scenario spends real money on an hourly clock, so
an incident that would merely be untidy elsewhere is a growing bill here.
Second, the scenario deliberately reports rather than resolves: the
reconciler never deletes anything it finds, because a reconciler bug that
deletes is indistinguishable from a reconciler bug that destroys a paying
customer's node. That design choice is what makes the operator procedures
below necessary, and it is why the first one is a quarantine rather than
an automatic cleanup.

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
make status
make logs
make stop
make test
```

Do not start API/UI binaries directly. The lifecycle owns process
naming, ports, health checks, and logs.

Stopping this scenario is safe with respect to cost, by design. An
instance carries a first-boot timer that powers it off at its expiry
without contacting the control plane, so a stopped Compute Manager drains
the fleet rather than stranding it (`COMPUTEM-P0-004`). That timer is not
implemented yet, so at present a stopped Compute Manager would strand
nothing only because it can create nothing.

## Operator Procedures

These are the procedures a human operator performs. They fall into two
groups.

The first three are the manual validation for a P0 requirement and are
referenced by `requirements/01-must-ship/module.json`. All three are
currently recorded as `not_implemented`.

The remaining four are incident responses rather than manual
validations. Each one answers an alert declared in
[`OBSERVABILITY.md`](OBSERVABILITY.md#alerts--health) or a credential
obligation declared in `.vrooli/service.json`, and none of them is
referenced by the requirements registry, because a response to an alert
is not evidence that a requirement holds.

Every command shown below is a verb declared in
[`../reference/cli-commands.md`](../reference/cli-commands.md). If a
procedure here needs a verb that document does not declare, the fix is to
settle the verb there first, not to invent it here.

### Review a provider purchase

The direct rental flow uses the configured provider account. A verified local human operator reviews the price. A coding agent can prepare the requirements and compare local capacity in Vega. A managed deployment uses its own authorization and lifecycle.

1. Open Compute Manager → Providers. Complete the console checks and verify the exact offer. Keep the credential in its authority. Use the Request screen or run a read-only preview with a fresh key.

   ```sh
   key="review-$(uuidgen)"
   compute-manager instance preview --idempotency-key "$key" --provider hetzner \
     --region fsn1 --size cx23 --image ubuntu-24.04 --lifetime-seconds 3600
   ```

2. Check the selected account, image, region, requested lifetime, monthly server and IPv4 amounts, tax basis, cap and observation expiry. Provider rates apply until release. The monthly reference does not predict the final charge for this duration. Nothing is provisioned by the preview. A missing review digest means the selection cannot be purchased.
3. Only after explicit approval, choose **Confirm paid request** in the UI or use `instance request` with the exact same flags and `--review-digest` from the preview. An aborted review requires a new preview. Admission can still refuse a reviewed request.
4. If the outcome is uncertain, keep the original key and run `compute-manager instance spend-receipt "$key"`. Check inventory before considering another order. A missing receipt alone cannot prove that a provider did nothing. The receipt records spend admission. Enrollment, workload fit and provider settlement require separate evidence.
5. Review the cleanup deadline in inventory. The in-process expiry worker covers Hetzner and DigitalOcean rentals. A delete acknowledgment alone leaves billing uncertain. After an ambiguous release, reconcile the original target and inspect its release receipt.

### Release an owned instance

From Vega open Fleet → Manage rentals, then choose the instance in Compute Manager. This path works independently of Bridge inventory. The owner must be authenticated in Compute Manager. Check the instance ID, provider target and deadline. Use Check status after a lost reply or page reload. The latest receipt also includes automatic expiry and reconciliation. Only a verified writer can review a new release. Confirming the exact ID can permanently delete a rented machine. Disconnecting an adopted server leaves its provider billing in place.

For CLI use, inspect `compute-manager instance get <id>` first. Confirm its provider, instance ID and any data that needs exporting. A provider release can permanently remove the machine. Disconnecting an adopted VPS leaves the external host and its bill with the owner.

Choose a unique release key of 16–128 characters. Save it with the instance ID before dispatch. With explicit owner approval, run `compute-manager instance destroy <id> --confirm-id <id> --idempotency-key <release-key>`. For a lost reply, use `compute-manager instance release-receipt <release-key>`.

A pending or ambiguous receipt requires verification. Do not invent a second key. Check the original provider identity and reservation. Billing can continue. A failed settlement can remain outstanding after the resource is gone. For an adopted machine with a confirmed Bridge archive and incomplete local write, the same release request and key can recover the receipt without repeating the archive.

### Quarantine An Unaccounted Instance

**Owns:** `COMPUTEM-P0-003` (bidirectional reconciliation).
A provider-only observation may indicate a lost local record or someone
else’s machine. The provider can continue billing throughout this review.
Use a verified local operator session with the trusted Compute Manager endpoint.

1. Run `compute-manager reconcile run` and confirm the sweep. A provider error leaves the result uncertain.
2. Run `compute-manager reconcile list --status open --json`. Find the unaccounted provider resource and record the finding ID, provider and provider instance ID.
3. Inspect `compute-manager reconcile get <finding-id> --json`. Verify the provider identity and look for a matching acquisition receipt or another system that owns the machine.
4. Run `compute-manager reconcile quarantine <finding-id>` and confirm the mark. Check `compute-manager reconcile list --status quarantined`. The mark preserves the resource. It conveys no ownership or release authority.
5. If a local record is missing, investigate the durable intent and recover the original record before using any owner release operation. A tenant’s empty inventory cannot establish that no one owns a machine.
6. For a machine owned elsewhere, route the decision to its verified owner. Only that owner should decide whether to keep or retire it.
7. Repeat the sweep. A recorded match changes the finding to `matched`. An exact provider absence changes it to `absent`. A missing list entry alone leaves it active. Check the provider statement separately for final charges.

### Verify The Instance-Side Drain

**Owns:** `COMPUTEM-P0-004` (expiry enforced twice).

The automated expiry worker currently covers Hetzner only. A passed deadline,
power-off, accepted DELETE or missing inventory row cannot establish that
charges have ended. Check the exact provider account and server ID.

* An `unknown` machine with an `ambiguous` release can still incur charges.
  Preserve its receipt and check provider inventory and billing. Do not
  submit a second deletion under another key.
* A `destroyed` machine with a `failed` settlement receipt has verified
  provider absence but unresolved usage. Reconcile the reservation against
  the recorded destruction time and provider statement before adjusting it.
* A `released` receipt records provider absence and local usage closure.
  Provider invoice rounding and other billable resources still need review.

The tests in `api/internal/expiry` exercise these outcomes without credentials.

**Status: not implemented, never exercised.**

Expiry is enforced in two independent places: a sweeper in this scenario,
and a timer written into the instance's own first-boot configuration. The
second exists because the first cannot run when this scenario is down,
and an instance that outlives an unavailable control plane bills forever.
This procedure proves the second one works by removing the first.

Perform these steps:

1. Follow [Review a provider purchase](#review-a-provider-purchase) with a 1,200-second lifetime and an approved drill account.
2. Wait for the instance state to become `running`.
3. Record the instance identifier and the expiry timestamp.
4. Run `make stop` in this scenario directory.
5. Confirm the API no longer responds on `API_PORT`.
6. Wait until the recorded expiry timestamp has passed by five minutes.
7. Query the provider console or provider CLI directly for the instance.
8. Confirm the provider reports the instance as powered off.
9. Run `make start`.
10. Run `compute-manager reconcile run`.
11. Confirm a finding reports the instance as stopped at the provider.
12. Run `compute-manager instance destroy <instance-id> --confirm-id <instance-id> --idempotency-key <release-key>` to release the
    resource and settle its usage.

Notes on the rationale. Step 8 checks for powered off, not destroyed. The
first-boot timer can only stop the instance it runs on; it cannot delete
the instance, because deletion needs a provider credential and no
credential is ever placed on an instance. Powering off does not stop
billing on most providers, so the drain is a floor and not a fix: it
bounds the damage from an unavailable control plane, and step 12 is what
actually stops the meter. Do not run this drill with a lifetime shorter
than the provider's minimum billable unit, because Hetzner rounds a
partial hour up to a full hour and a short drill costs a full hour either
way.

### First Unattended Enrollment

**Owns:** `COMPUTEM-P0-005` (unattended enrollment).
**Status: implemented against the bridge delegation contract; live proof remains pending.**

Enrollment delegates entirely to `vrooli-bridge`. This scenario contains
no SSH implementation and never holds a node credential. The instance
boots already trusting the bridge onboarding public key, so there is no
interactive step and no secret crosses any wire.

The bridge now publishes the owner-gated onboarding public key through its
`GetOnboardingPublicKey` procedure. A live provider proof is still required
before this procedure can be called complete operationally.

Perform these steps:

1. Run `compute-manager status --json`.
2. Confirm the bridge dependency reports healthy and retrieve its onboarding
   public key through the bridge onboarding-key procedure.
3. Follow [Review a provider purchase](#review-a-provider-purchase) with a 7,200-second lifetime. Inspect the resulting enrollment record.
4. Do not open a terminal to the instance. Do not type a password.
5. Wait for the instance state to become `running`.
6. Run `compute-manager enroll status <instance-id>`.
7. Confirm the bridge Machine record exists and names the instance
   address as its locator.
8. Run `vrooli-bridge machine list --json`.
9. Confirm the machine reports the online state.
10. Search the scenario logs for the instance identifier:
    `make logs | grep <instance-id>`.
11. Confirm no key material, password or token value appears in any line.
12. Run `compute-manager instance destroy <instance-id> --confirm-id <instance-id> --idempotency-key <release-key>`.

Notes on the rationale. Step 4 is the whole test. If any operator action
is needed between request and online, the requirement has failed even
though the instance works. Step 11 is checked by hand here and by an
automated test in `api/internal/enroll/`; the manual check exists because
log redaction failures usually appear at a layer no unit test observes.

If the bridge is unavailable during steps 5 to 9, that is a degradation
and not a failure. The instance is still created, still metered and still
expiring; enrollment queues and retries, and the instance is flagged as
un-enrolled. Blocking capacity on the trust plane would make capacity
unavailable for a reason unrelated to capacity.

**`enroll adopt` is not `instance reclaim`.** The two look similar and do
opposite things to the meter, so the distinction is worth stating once.
`compute-manager enroll adopt <address>` takes a machine the operator
already owns and pays for elsewhere, and enrolls it as a node. It writes
no instance, no intent and no reservation, so it is never metered and
stays free forever (`COMPUTEM-P1-001`). `compute-manager instance
reclaim <finding-id>` takes an instance this scenario created and lost
the record of, and rebuilds that record: it links the surviving intent,
opens a usage window from the provider's reported creation time, and
gives the instance an expiry from that point. Reclaim starts the meter.
Adopt never does.

### Respond To An Expiry Sweep Failure

**Owns:** `COMPUTEM-P0-004` (expiry enforced twice).
**Answers the alert:** "Instance past expiry and still running" in
[`OBSERVABILITY.md`](OBSERVABILITY.md#alerts--health), and the
`Expiry sweeper last-success age` signal that should fire before it.
**Status: not implemented, never exercised.**

A passed deadline, a powered-off host and a healthy API can all coexist
with ongoing provider charges. Capture evidence before restarting the service.

1. In the original buyer’s verified session, run `compute-manager instance list --json`.
   Compare each rental deadline with UTC now. Save the provider, exact target ID,
   deadline and any previous release key privately.
2. Read `compute-manager instance get <instance-id> --json` and, when available,
   `compute-manager instance release-receipt <key> --json`. Check the matching
   provider account and resource. A missing permission or a timeout leaves
   billing unresolved.
3. Inspect `vrooli scenario logs compute-manager --tail 100` for expiry sweep
   errors. The CLI exposes neither an on-demand expiry sweep nor a last-success
   clock. Silence alone cannot establish that the worker ran.
4. If a release was dispatched, keep its original receipt. Never submit a new
   delete to resolve an uncertain reply. With provider access enabled, the
   server rechecks up to eight eligible operations per provider each sweep,
   oldest first, after at least one minute. It verifies the owner, fulfilled
   purchase and current held reservation. Only an exact absence response can
   close the rental. If the resource remains visible or access fails, escalate
   with the original receipt and provider evidence.
5. For a rental with no release claim, review the exact target and data-loss
   risk with the owner using [Release an owned instance](#release-an-owned-instance).
   If deletion is confirmed but settlement is still open, follow
   [settlement recovery](#provider-deletion-confirmed-with-usage-still-open).
6. Record the time between the deadline and verified absence. Compare the
   final provider invoice separately. Elapsed overrun alone cannot establish
   the billed amount.

### Respond To A Reservation Settle Failure

**Owns:** `COMPUTEM-P0-006` (credit reserved before boot).
**Answers the alert:** "Reservation heartbeat failing" in
[`OBSERVABILITY.md`](OBSERVABILITY.md#alerts--health).
**Status: not implemented, never exercised.**

An instance is running outside its reserved credit. Either a
re-reservation failed while the instance kept running, or a teardown
failed to settle measured usage against an open reservation. Both mean
this scenario is spending money it has not accounted for, and the second
also means the business suite is holding a reservation that will never
close on its own.

Perform these steps:

1. Run `compute-manager meter reservations --json` and separate open
   reservations from settled ones.
2. Cross-check against `compute-manager instance list --json`. Three
   divergences matter and they have different responses:
   - A running instance with no open reservation. It is uncovered and
     billing. Go to step 3.
   - An open reservation with no running instance. Credit is held
     against nothing. Go to step 5.
   - A running instance whose reservation covers less than its elapsed
     usage. Go to step 3.
3. Decide whether the instance should keep running. Uncovered capacity
   is a business decision, not an operational one, so an operator makes
   it and the runbook does not.
   - To keep it, verify funding and the ceiling with the owner. Check
     `compute-manager meter reservations --instance-id <instance-id> --json`
     for a current held reservation. Escalate missing coverage. Adding
     credit alone cannot establish that the rental is covered.
   - To stop it, follow [Release an owned instance](#release-an-owned-instance).
     Check existing receipts before approving a release.
4. Confirm the tenant's ceiling in `compute-manager meter ceiling`
   before adding credit. A refusal that was correct is not an incident,
   and reopening a reservation past a ceiling converts a working control
   into an outage.
5. For a reservation held against nothing, settle it against the
   measured usage this scenario actually recorded, never against the
   reservation amount. Escalate to `landing-page-business-suite` with the
   reservation identifier and the instance's transition history.
6. Check whether the business suite was unreachable during the window.
   Provisioning fails closed on an unreachable business suite, so an
   unreachable suite explains a failed settle but never explains an
   uncovered running instance.
7. Record every uncovered instance-hour in
   [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md).

Notes on the rationale. Never settle against the reservation amount.
Usage is metered from the state transitions this scenario caused, and
that meter is the only record that survives a business-suite outage; a
settle that copies the reservation figure launders a guess into an
invoice. Step 3 refuses to destroy automatically for the same reason the
reconciler refuses: a running machine may be carrying work, and a
metering defect is not evidence that the machine is unwanted.

### Respond To A Provider Outage, Rate Limit Or Timeout

**Owns:** `COMPUTEM-P0-001` (provider-agnostic instance lifecycle) and
`COMPUTEM-P0-002` (intent recorded before the provider is called).
**Answers the signal:** `Provider adapter reachability` and the
`Lost-response rate` metric in
[`OBSERVABILITY.md`](OBSERVABILITY.md#signals).
**Status: not implemented, never exercised.**

The three symptoms are one procedure because the dangerous case is the
same in all three: a provider call whose outcome is unknown. An outage
that refuses cleanly costs nothing. A timeout that created a machine
costs money nobody can see, and it is the reason intent is written before
the provider is called.

Perform these steps:

1. Establish which one it is:
   - Refused with a provider error, and nothing was created. Safe.
   - Rate limited. Requests are being shed and may be retried.
   - Timed out, or the connection dropped mid-call. Outcome unknown.
2. Run `compute-manager provider list --json` and confirm which adapters
   report unreachable. An unreachable provider blocks new capacity and
   affects no existing instance.
3. Run `compute-manager intent list --state creating --json`. Every
   intent still in `creating` past its expected transition is a possible
   lost response.
4. Run `compute-manager reconcile run`.
5. Read `compute-manager reconcile list --json` and match each
   `provider-only` finding to an intent from step 3 by its idempotency
   key. A match means the provider created the machine and this scenario
   never heard about it.
6. For each match, follow
   [Quarantine An Unaccounted Instance](#quarantine-an-unaccounted-instance)
   from step 4. That procedure's ownership branch is exactly this case,
   so reclaim is the expected outcome rather than the exception.
7. Do not retry a request whose outcome is unknown without its original
   idempotency key. A retry that carries a new key is how one lost
   response becomes two machines.
8. For a rate limit, stop issuing requests to that provider until the
   window resets. Note the limit in
   [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md); a rate limit hit
   during normal operation is a capacity-planning fact, not a transient.
9. Announce nothing about existing instances. They keep running, keep
   metering and keep expiring; a provider control-plane outage does not
   stop the instance-side expiry timer, which is the point of enforcing
   expiry twice.

Notes on the rationale. Step 7 is the whole procedure compressed into one
line. Idempotency is what makes a retry safe, and the key lives on the
intent precisely so a retry after an unknown outcome can carry the
original. Step 9 matters during an incident because the instinct is to
protect the fleet, and the fleet does not need protecting: the failure is
on the path that creates capacity, not on the path that runs it.

### Rotate A Provider Credential

**Owns:** no requirement. This procedure answers the credential
descriptor declared in `.vrooli/service.json` and the release gate in
[`DEPLOYMENT.md`](DEPLOYMENT.md), which will not pass until provider
credentials resolve through the credential authority.
**Status: not implemented, never exercised.**

Rotation is the case where this scenario's credential rule pays for
itself. The provider token is resolved by reference from the credential
authority at call time, so rotation replaces one stored value and touches
no code, no environment variable, no command argument and no row in this
scenario's database. If a rotation ever requires editing this scenario,
the rule has been broken somewhere and that is the defect to fix first.

Perform these steps:

1. Establish why. A scheduled rotation and a suspected compromise are
   the same mechanics in a different order, and the order is what
   matters. For a suspected compromise, revoke first and accept the
   outage. For a scheduled rotation, create the new credential first and
   revoke last, so there is no window with no working token.
2. Create the replacement token in the provider console with the same
   scope as the one it replaces. A rotation that quietly widens scope is
   a privilege change wearing a rotation's clothes.
3. Store it against the descriptor's logical identifier
   (`vrooli/compute-manager`, field `hetzner-api-token`) through the
   credential authority. Do not place it in `.env`, in
   `.vrooli/service.json`, in the CLI config file, or on any command
   line. `compute-manager configure` is not a credential store.
4. Run `compute-manager provider list --json` and confirm the adapter
   resolves and reports reachable.
5. Run `compute-manager provider describe <provider-id>` and confirm a
   real provider response, not a cached one.
6. Run `compute-manager reconcile run` as a read-only proof that the new
   token can enumerate provider inventory. Use the reconciler rather than
   creating a throwaway instance: it exercises the same credential, reads
   the whole account, and costs nothing.
7. Revoke the old token at the provider.
8. Run `compute-manager reconcile run` once more. A sweep that now fails
   means something was still holding the old token, and step 3 was not
   the only place it lived.
9. Search the logs for the old token value:
   `make logs | grep <last-six-characters-of-old-token>`. Expect no
   match. A match is a P0 defect in log redaction and the rotation does
   not close until it is fixed.
10. Record the rotation date. There is no automated expiry tracking for
    provider credentials in this scenario, so the record in
    [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md) is the only
    thing that will remind anyone.

Notes on the rationale. Step 6 uses a read to prove a write credential
because the alternative, provisioning a machine to check a token, costs a
full billable hour on a provider that rounds partial hours up. Step 9 is
a check on this scenario rather than on the provider: the credential rule
says the value appears in no log line at any level, including on error
paths, and rotation is the one moment an operator holds both the old
value and a reason to search for it. Step 1's ordering is the only real
decision in the procedure, and getting it backwards during a suspected
compromise leaves an attacker holding a working token while the operator
performs a tidy rotation around them.

## Common Incidents

Every row is the intended response. None has been exercised, because the
behaviour that would produce the symptom does not exist yet.

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `compute-manager status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |
| Provisioning refuses with an out-of-credit result | Business suite reachability, tenant credit balance | Add credit, then retry the request | This is a correct refusal, not an incident. Escalate only if credit is present. |
| Provisioning refuses and the business suite is unreachable | Business suite `/health`, network reachability | Restore the business suite, then retry | Fail closed is deliberate. Do not add a bypass. A machine that boots unmetered is cost that grows hourly and cannot be recovered afterwards. |
| Instances are created but stay un-enrolled | `compute-manager enroll status`, bridge `/health` | Restore the bridge; the enrollment queue drains on its own | Expected during a bridge outage; sustained failure after key retrieval is a defect. |
| Reconciler reports a `provider-only` finding | `compute-manager reconcile list` | Follow [Quarantine An Unaccounted Instance](#quarantine-an-unaccounted-instance) | Escalate if findings recur for the same provider identifier after resolution. |
| Reconciler reports a `local-only` finding | `compute-manager reconcile list`, provider console | Close the usage window on the local record rather than continuing to meter | Escalate if metered usage continued past the provider's last-seen timestamp. |
| A provider call succeeded but the response was lost | `compute-manager intent list --state creating` | Run `compute-manager reconcile run` and let the sweep match the intent to the created instance | This is the failure mode intent-before-action exists for. Escalate only if the sweep cannot match. |
| Metered cost diverges from the provider bill | `compute-manager reconcile cost --day <date>` | Investigate the divergence; do not adjust the meter to match the bill | Provider billing lags by hours to more than a day. Only a sustained divergence is real. |
| A provider is unreachable, rate limiting, or timing out | `compute-manager provider list`, `compute-manager intent list --state creating` | Follow [Respond To A Provider Outage, Rate Limit Or Timeout](#respond-to-a-provider-outage-rate-limit-or-timeout) | Existing instances are unaffected. Escalate only if a lost response cannot be matched to a finding. |
| Instances are running past their expiry | `compute-manager instance list --json`, release receipt and sweep errors | Follow [Respond To An Expiry Sweep Failure](#respond-to-an-expiry-sweep-failure) | Check the provider identity and preserve the original release key. |
| A running instance is not covered by a reservation | `compute-manager meter reservations`, `compute-manager meter ceiling` | Follow [Respond To A Reservation Settle Failure](#respond-to-a-reservation-settle-failure) | Uncovered capacity is a business decision. An operator decides whether to fund it or destroy it. |
| A provider credential is suspected compromised | `compute-manager provider list`, provider console audit log | Follow [Rotate A Provider Credential](#rotate-a-provider-credential), revoke-first ordering | The worst outcome available in this scenario. Treat as P0 and read [`../internal/SECURITY.md`](../internal/SECURITY.md). |

## Backup / Restore

The local ledger connects provider targets, owner approvals, reservation
IDs, recovery jobs and release receipts. Provider billing continues during
an outage. The subscription service owns its settlement ledger and the
credential authority owns credentials. A database backup cannot restore
either service.

### Capture a consistent checkpoint

Use the actual SQLite path resolved for this scenario instance under
`SCENARIO_DATA_DIR`. Use absolute paths. Set `SOURCE_DB` to that file and `BACKUP_ROOT` to
an existing private, encrypted backup directory. Run the following in Bash
with the SQLite CLI installed. The online backup includes committed WAL
data while the lifecycle worker continues enforcing deadlines. Keep the
files private and retain the digest independently.

```bash
(
  set -eu
  umask 077
  test -f "$SOURCE_DB"
  test -d "$BACKUP_ROOT"
  checkpoint=$(mktemp -d "$BACKUP_ROOT/compute-XXXXXXXX")
  cd "$checkpoint"
  sqlite3 -bail -readonly "$SOURCE_DB" ".timeout 5000" ".backup ledger.db"
  test "$(sqlite3 -readonly ledger.db 'PRAGMA integrity_check')" = ok
  sqlite3 -bail -readonly ledger.db 'SELECT count(*) FROM instances;
    SELECT count(*) FROM instance_intents;
    SELECT count(*) FROM reservations;
    SELECT count(*) FROM release_operations;' > counts
  sha256sum ledger.db > SHA256SUMS
  pwd
)
```

### Rehearse recovery before cutover

Set `CHECKPOINT` to the verified directory and `RECOVERY_ROOT` to an
existing private staging directory. Compare the checksum with the separately
retained digest first. Always prepare a new copy in an empty directory.

```bash
(
  set -eu
  umask 077
  test -d "$RECOVERY_ROOT"
  recovered=$(mktemp -d "$RECOVERY_ROOT/recovered-XXXXXXXX")
  cd "$CHECKPOINT"
  sha256sum -c SHA256SUMS
  cp ledger.db "$recovered/compute-manager.db"
  test "$(sqlite3 -readonly "$recovered/compute-manager.db" 'PRAGMA integrity_check')" = ok
  printf '%s\n' "$recovered"
)
```

Keep the recovered copy isolated from live credentials, Bridge and
provider effects. Check the schema and restart behavior from the scenario
API directory with
`go test ./handlers/instance -run TestBuyerDisconnectAfterCreateKeepsRentalRecoverable`.
That drill uses a synthetic rental and a fresh service. It does not attest
to the contents of an operator checkpoint.

Before any live cutover, compare the checkpoint's open intents, resource
IDs, owners, expiry times, queued enrollment and release receipts against
current provider inventory and subscription holds. Preserve the original
database and sidecars as a unit. Avoid replacing a running database or
mixing WAL files across copies. Resolve differences before enabling a
writer. A stale claim can repeat an external operation. Escalate ambiguous
purchases to the owner with the original request reference. Never create a
replacement to test recovery. Verify the restored instance in the original
buyer session and reconcile the final invoice independently.

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect logs | as needed | `make logs` |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |
| Review reconciliation findings | daily, once the reconciler exists | `compute-manager reconcile list` |
| Compare metered cost against the provider bill | daily, once cost reconciliation exists (`COMPUTEM-P1-003`) | `compute-manager reconcile cost --day <date>` |
| Rotate the provider API credential | on the provider's rotation policy, and immediately on suspicion | [Rotate A Provider Credential](#rotate-a-provider-credential) |
| Re-read the provider's reselling terms per service | on provider terms change | A general agreement can be overridden by a per-service annex. Check the annex, not only the general terms. |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

Escalate outside this scenario when the problem is not a capacity or cost
problem:

| Problem | Owner |
|---|---|
| Node identity, pairing, scopes, dispatch, onboarding | `vrooli-bridge` |
| Public hostname, DNS or ingress for an instance | `tunnel-manager` |
| A scenario failing to deploy onto an instance | `scenario-to-cloud`, `deployment-manager` |
| Wallet, entitlement, invoice or refund behaviour | `landing-page-business-suite` |
| An agent exceeding what it may spend | `treasury` |

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) - deployment tiers and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) - logs, metrics, and health signals
- [`../internal/SECURITY.md`](../internal/SECURITY.md) - credential handling and open gaps
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) - common fixes
- [`../reference/configuration.md`](../reference/configuration.md) - runtime configuration
- [`../../PRD.md`](../../PRD.md) - operational targets these procedures validate

### Provider deletion confirmed with usage still open

When the provider has confirmed deletion and the subscription session is unavailable, restore the original account session and check the release receipt again after the next expiry sweep. The worker revisits eligible records older than a minute in batches of 16 per provider. It uses the stored destruction time and checks the reservation, tenant and fulfilled intent. It never issues a second deletion for settlement. If a reservation has expired or the ownership records disagree, preserve the receipt for reconciliation. A provider invoice remains separate evidence.

### Verify settled minutes

Use `compute-manager meter usage --instance-id <instance-id> --json` with
the original buyer session. Match the owner, resource and exact interval.
New settlements record whole compute minutes after subscription confirmation.
A later sign-in preserves the verified destruction time. An empty result can
mean missing historical evidence or unresolved settlement. Check the reservation
and receipt before drawing conclusions about cost. Use the provider invoice
for currency charges.

### Compare the subscription account before ordering

On a new direct cloud review, compare the subscription account reference
with the one on a known purchase for the same owner. The reference is
specific to that owner and subscription account. It is distinct from the
provider account and the order key. Stop if the reference changes
unexpectedly. Verify the linked subscription and request a fresh review.
The reference grants no authority and cannot be used to sign in.

Use `compute-manager instance spend-receipt <original-key>` to read the
reference stored at review time, including after an account switch. Older
receipts can omit it. A review identifies the intended subscription account.
Only a confirmed settlement establishes usage.

Automatic subscription refresh checks the full original account binding,
the fulfilled purchase, the provider target and the active hold. Switching
the linked account cannot transfer an existing rental. Restore the original
binding and session, then verify the successor in
`compute-manager meter reservations --instance-id <instance-id> --json`.
A missing historical binding requires reconciliation. A failed refresh
leaves the original hold and rental deadline unchanged. The provider
may continue billing while the issue is unresolved.
