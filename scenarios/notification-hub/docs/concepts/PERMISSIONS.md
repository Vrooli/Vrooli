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

Each entry has a read or write access level. Agent decision permissions govern
both verified agent runs and credential-free direct loopback requests. A local
CLI caller uses the same `agent` grants as a verified run; it does not need a
run identity for these operations. A supplied invalid credential is refused
and never falls back to local-agent access, and remote unauthenticated callers
do not receive that access.

Read grants can be configured on their own, and any active write grant for an
actor and resource also grants read access to that same resource. This applies
to agent decision answers: an enabled agent answer grant also permits reading
decisions. The settings page shows when read is inherited from a write grant.
New catalog entries are appended to existing
policy documents as an audited revision, preserving grants an operator already
changed. Newly introduced write grants start disabled and need an explicit owner
change; new read grants use their declared catalog default. Decision read grants default off because the corresponding owner and
agent write grants already imply reads. Standalone notification reads default
on. The portfolio-steward entry only allows permission proposals. It defaults
off and remains disabled until
`2026-12-17T14:50:15Z`; elapsed time never enables it. After that timestamp,
the owner must enable it explicitly. There is no steward permission to answer,
dismiss, read, or manage notifications.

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
