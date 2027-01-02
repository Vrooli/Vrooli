# Cloud reconciliation

This checked-in manifest records the declared production target for
`landing-page-business-suite` and the public hostname `vrooli.com`.

The manifest describes the configuration the deployment actually serves, so a
pinned release built from it is a code-only change: it cannot re-route the
domain, re-scope the closure, or start a resource production does not run. The
ports are the deployed `api 3001 / ui 3000`, the closure is
`[ai-gateway, landing-page-business-suite, vrooli-autoheal, vrooli-bridge]` with
the resource `[postgres]`, and `dependencies.analyzer` mirrors the recorded
dependency snapshot. `scenarios/vrooli-bridge` ships its source because the
landing-page API module replaces it locally, while it stays in
`dependencies.deselect_optional` and so out of the activation closure — the
shape production runs.

The manifest contains the production target address, but no deployment or remote
write is authorized by the hosted journey. Offline tests replace that address
with a documentation-only address and use isolated fixture archives.

LPBS requires AI Gateway and includes its code in the hosted bundle. The gateway
starts before LPBS and has private listeners. Only LPBS's UI and API are exposed
through the existing domain. The manifest explicitly deselects Ollama, Ollaya,
OpenRouter, OrcaRouter and Abliteration resources; the hosted release must not
start local inference or router resource wrappers.

```mermaid
flowchart LR
    Client -->|HTTPS, one domain| LPBS
    LPBS -->|authenticated private execution| Gateway[AI Gateway]
    LPBS --> PostgreSQL
    Gateway -->|approved supplier route| Supplier
```

## Deferred: scheduled backups through Data Backup Manager

> **Not active.** This is a deliberate next change, not part of the deployed
> configuration. The block below is **not** in `cloud-manifest.json`.

Production does not run a scheduled encrypted backup plan. The deployment
captures a recovery point before every release (the plan's `data.backup`
action), and the operator holds the recovery copy; a *scheduled* plan is a
separate capability that has not been adopted here.

Adding it is a reviewed change with three parts, all of which must land
together:

1. the `backup` plan block, exactly as it was written before this closure:

   ```json
   "backup": {
     "destination_name": "vrooli-lpbs-prod-recovery",
     "schedule": "24h",
     "keep_hourly": 0,
     "keep_daily": 7,
     "keep_weekly": 4,
     "keep_monthly": 3,
     "keep_annual": 0,
     "recovery_drill_schedule": "168h"
   }
   ```

2. `data-backup-manager` in `dependencies.scenarios` and
   `bundle.scenarios`, and `kopia` in `dependencies.resources` and
   `bundle.resources`;
3. the DBM destination created and credentialed by the operator, and the
   LPBS service manifest's `persistent_data` entries (which already name
   `data-backup-manager` as their `backup_provider`) reconciled against it.

The `backup` block alone is enough to change the deployment: it adds a
`data.schedule` action to every plan and moves the observed configuration
digest, so a pinned release carrying it re-configures production. That is why
it is documented here instead of being left in the manifest. The repository
manifest's nonsecret configuration digest is asserted against the deployed
configuration in
`scenarios/scenario-to-cloud/api/lpbs_manifest_parity_test.go`.

The composed sign-in test injects a completed optional resource startup failure,
continues through the cloud executor into a separate LPBS test process, and
submits a real HTTP magic-link request. LPBS persists its token and email outbox
entry in isolated PostgreSQL. It does not send mail or prove external delivery.

The cloud bundle includes the embedded AI Gateway catalog. The candidate test
checks that an unapproved route stays unavailable in the credit chooser. Paid
inference also needs a valid caller identity and an approved supplier decision.

The deployment still needs the tier-4-saas credential descriptors declared by
the LPBS service manifest. Unconfigured Stripe credentials remain an operator
gap. Supplying them unlocks payment processing and the revenue rollup.

Before a live release, the operator must provision and verify the declared
credential bindings and recovery copy, consumer signing key and public JWKS,
transactional email delivery, supplier decisions and trust, and prices/payment
terms. The operator then authorizes the hosted deployment and live validation.
No fixture credential-presence observation, plan digest, or passing test grants
that authority.


## Read a candidate result

[Deployment Manager](../../deployment-manager/docs/DEPLOYMENT-GUIDE.md) opens
the cloud review for an exact commit and signed artifact. Test Genie runs the
[LPBS qualification producer](../scripts/qualify-journeys.sh) with that immutable
source and a private home directory. PostgreSQL, browser checkouts, the local
object store and signed payment events use disposable fixtures.

Check `journeytest-summary.json` and `root-journeys-summary.json` in the retained
producer output. Each records missing, failed, interrupted and unexpectedly
skipped checks. The corresponding JSONL file contains the original Go events.
Either group can block the release. The second group checks browser account
selection, subscription state and delivery of the exact candidate bytes.

A pending funded operation can mean AI Gateway rejected dispatch. Inspect the
private response code and the count of provider calls in the funded restart test.
A refusal before dispatch does not establish receipt recovery. Keep the release
blocked until the supported LPBS caller contract and AI Gateway admission agree.

The isolated restart test checks separate Gateway processes, the signed caller,
durable credit accounting and recovery without another provider request. A claim
about managed service restart also requires
`TestAC3_ManagedGatewayScenarioRestartRecoversPendingReceiptThroughFundedDoor`
on a host with the complete Vrooli lifecycle. The isolated producer has no
permission to mutate that host. Installed plugin checks, dedicated replica load
and external SDK checks likewise have separate environments. Their status is
recorded independently of the cloud candidate verdict.
