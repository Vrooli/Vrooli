# Permission Policy

Notification Hub's operator-managed policy is separate from recipient delivery
preferences. The catalog lives in
[`api/internal/permissionpolicy/defaults.json`](../../api/internal/permissionpolicy/defaults.json),
and the active grants, proposals, and audit history are stored in the
`permission-policy.json` file under the scenario's `config` storage class
after the first policy change. If that file is absent, the embedded defaults
are active. Writes use the shared atomic storage helper and honor the
per-request storage route, including disposable test leases.

## Catalog

Each catalog entry has a stable ID, actor, resource, action, title, plain
description, rationale, current enabled state, approval requirement, and an
optional `disabledUntil` timestamp. The owner can inspect and edit grants at
**Settings → Permissions**. An expected revision protects every update from a
stale page. The catalog digest and policy status help distinguish a valid
active policy from a storage or catalog problem.

Each entry has a read or write access level. **Identity is attribution, not a
gate** (operator intent, 2026-12-18): agent decision permissions govern verified
runs, credential-free direct loopback callers, AND callers whose presented
credential the Hub could not resolve. Such a caller is admitted as a best-effort
local agent (marked degraded) rather than refused; who it "came from" never
narrows which decisions it may read, and the resolved identity is recorded for
attribution. The decision surface is open by default; only routes that serve the
owner's host-file bytes (attachments and answer files) stay owner/steward-only,
and a degraded identity is refused there. The gate is the configurable policy,
not the identity.

Read grants can be configured on their own, and any active write grant for an
actor and resource also grants read access to that same resource. This applies
to agent decision answers: an enabled agent answer grant also permits reading
decisions. The settings page shows when read is inherited from a write grant.
New catalog entries are appended to existing
policy documents as an audited revision, preserving grants an operator already
changed. Newly introduced write grants start disabled and need an explicit owner
change; new read grants use their declared catalog default. Decision reads,
answers, dismissals and read receipts default on for
both the owner and the agent, because the decision surface is open by default;
an operator who wants it gated turns the agent grants off at **Settings →
Permissions**. Standalone notification reads default on. The portfolio-steward
entry only allows permission proposals; it is **enabled by default** and grants
no notification or decision operation, so the steward can ask for a change that
only the owner can approve. An owner can turn it off like any other grant.
There is no steward permission to answer, dismiss, read, or manage
notifications.

These grants are an application-level authorization layer. A permission grant
does not mint credentials or replace the owner's authenticator bindings. Owner
actions continue to require the verified owner identity. Direct loopback
agent answers are recorded as `local-agent` with unknown verified identity.

## Steward approval boundary

The steward must present Notification Hub's verified sender identity and may
submit only a policy-change proposal. Each proposal is attached to a direct Hub
ask addressed to the configured owner and records the expected policy revision.
It is applied only when the same ask is visible to the steward, is answered
with the exact `approve` option by the owner, and still matches the proposal's
recipient, source, and revision. Denied, defaulted, missing, replayed, or stale
proposals do not change policy. The steward cannot propose a change to its own
proposal permission.

The owner selects **Approve change** on the steward's permission proposal.
The Hub applies the exact recorded request through its durable resolution
outbox. The confirmed human answer starts the clock. Delayed delivery and
repeated application cannot restart the clock. The resolution event reports
`permission_application` as `applied` or a refusal code. A storage failure
leaves the resolution pending for retry. A normal decision answered “yes”
has no policy effect.

## Protection suspension (testing)

For testing, the owner can suspend the catalog's actor checks for a bounded,
audited window: while `protectionsSuspendedUntil` is in the future, every
catalogued action is allowed, and each entry's stored `enabled` state is
unchanged. It is the one testing override, and it is deliberately bounded:

- It suspends only the **catalog's actor checks**. Authentication, coarse
  capability, and owner-bindings are separate and are never suspended.
- It is capped at a configurable ceiling — `NOTIFICATION_HUB_MAX_PROTECTION_SUSPENSION`,
  **30 days** by default — and always expires on its own; the effective value is
  reported as `maxSuspensionSeconds` on every policy read, so a caller can size
  a repair window. An absent, past, or malformed instant is treated as not
  suspended (fail closed to the catalog).
- Opening or clearing it advances the policy revision and writes an audit entry
  with the actor, the reason, and the window.

The owner sets it directly at **Settings → Permissions** or through the CLI. The
steward may also *propose* a suspension for the owner to approve, exactly like a
catalog change. The suspension is the reason there is no separate "disable all
protections" switch: it is one data-driven, expiring field, not a second gate.

A deployment may also open a window by configuration: with
`NOTIFICATION_HUB_PROTECTIONS_OFF_UNTIL` set to an RFC3339 instant, the catalog's
actor checks are suspended until then, so whoever owns the deployment can relax
protections without an owner API call. It is bounded by the same ceiling (`30`
days), is never persisted into the policy document, and the effective window is
the later expiry until the owner explicitly sets or resumes protections.
That decision records the deployment expiry it superseded. Restarting the Hub
with the same deployment setting preserves the decision. A different deployment
expiry is evaluated independently. Unknown actor, resource and action
combinations remain unavailable during a window.

## CLI

`notification-hub permissions` is the scriptable surface over the same catalog
and the same authority rules:

- `get` — read the catalog, its revision, the active suspension, and each
  entry's effective state.
- `update --grant <id>=true|false …` — owner-only direct change.
- `suspend --seconds <n> --reason '<why>'` / `resume` — owner-only bounded
  suspension for testing.
- `propose --grant … | --suspend-seconds <n> --reason '<why>' --request-id <uuid>`
  — portfolio-steward-only; raises the owner's approval ask. Set
  `NOTIFICATION_HUB_SEND_AS=portfolio-steward`.
- `apply --ask-id <id>` retries the exact approved change as the steward.
  A replay returns the current policy and never extends a window.

The portfolio steward can run `steward.py propose-hub-window --seconds 1209600 --reason 'permission repair' --request-id <uuid>`.
Keep the request ID on retries. The steward needs its declared sender principal.
The owner can end the window early with **Resume now**.
This setting has no effect on Research Desk launch grants, service registration
or Agent Manager orchestration settings.

The server, not the CLI, decides who may do what: each command names its actor
and the server refuses any other.

## Failure signals

Connect policy responses use canonical error codes. `Hub-Permission-Error-Reason`
distinguishes revision conflicts, disabled permissions, cooldowns, approval
requirements, proposal conflicts, and storage failures. Notification preference
writes return HTTP 403 with `permission_disabled` when the active grant blocks
the operation, or HTTP 503 with `policy_unavailable` when the policy cannot be
read. A failure never reports a policy write as successful.

## Change flow

1. Open **Settings → Permissions** and review each permission's actor, resource,
   action, access level, effective state, rationale, approval requirement, and expiry.
2. Change the grants and save. The page sends the revision it read. Reload and
   review if the server reports `revision_conflict`.
3. For a steward proposal, inspect and answer the exact permission-change ask.
   A proposal is not an applied change until the steward presents that approved
   ask and the Hub records the atomic policy update.

The full audit retains proposals and applied updates. The settings page shows
revision-advancing changes and their approval ask IDs.
