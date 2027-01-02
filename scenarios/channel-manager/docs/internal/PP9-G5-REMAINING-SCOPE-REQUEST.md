# PP9 G5 remaining Channel Manager owner scope request

Status: routed once to the Marketing and Presence topic inbox on 2026-12-11
17:08 UTC for the Channel Manager owner/manager to accept, revise, or decline
and estimate; no additional implementation scope is accepted by this request.

## Existing accepted work and boundary

D-012 records the accepted Marketing I16 / OT-P0-020/-021 source-owner slice:
Channel Manager binds a release to an exact approved draft revision, durably
records separately reported provider-held/provider-scheduled facts, keeps
manual reports distinct from verified provider receipts, and serves an
allowlisted local-ledger projection. Its current implemented slices total
8–13 engineer-hours including the filtered consumer projection. The December
2026 PP9 G5 receipts cover synthetic lifecycle, persistence, privacy, and
process-boundary evidence.

The current source contract does not implement attempt recovery, provider
reconciliation polling, provider amend/cancel controls, or external
asset/consent/cadence reservations. Those are explicit remaining OT-P0-020/-021
requirements, not assumed behavior of the present recording seam. Do not add
them to PP9 or represent the present synthetic recording seam as provider
integration.

## Request to the Channel Manager owner

Please compare the following residual with the current Channel Manager
mission and its source-owner contracts, then return an owner-approved scope,
estimate by slice, and sequencing decision before implementation:

1. **Attempt identity and uncertain outcomes:** define stable ordered-item and
   attempt identities, durable dispatch/unknown states, and a lookup/reconcile
   path by owner attempt identity. Specify retry behavior after a lost response
   so a replay cannot create a second external effect.
2. **Reconciliation and late receipts:** define how a provider-originated
   observation is matched to the admitted exact revision and attempt, how
   duplicate and late receipts replay, and how conflicting or out-of-order
   facts remain visible without overwriting newer source evidence. Preserve
   manual reports as distinct from verified receipts.
3. **Control limits:** report provider-specific amend/cancel capabilities and
   limits as explicit owner facts. Do not infer that a release can be changed
   or cancelled from the existence of an API.
4. **Admission reservations:** identify the authoritative contracts for
   eligibility, consent, cadence, and asset use at final admission, including
   which owner owns each reservation, expiry/release semantics, and failure
   recovery. Channel Manager must not invent duplicate reservation ledgers.
5. **Portfolio projection:** extend the filtered owner projection only for
   fields needed to distinguish attempt, uncertainty, actual provider state,
   verified outcome, and source freshness. Keep provider references, account
   identity, content, URLs, and credentials outside the cross-owner view unless
   an existing accepted allowlist explicitly requires a field.

For each slice, please state the existing mission/PRD target, concrete
acceptance evidence, engineer-hour estimate, overlap with already implemented
8–13h, and any upstream owner decision required. Keep PP9 within its existing
130–200h band; add no PP9/MP2 hours. Use local durable storage and synthetic
fixtures until all source-owner contracts and separate external-action gates
are accepted. No provider calls, credentials, grants, live publication or
calendar changes, outside contact, or deployment changes are authorized by
this request.

## Current bounded continuation

The provider-state recording seam now rejects observations older than the last
recorded provider observation and rejects a scheduled instant attached to a
`provider_held` fact. A fresh repeated report advances the owner observation
time and appends to history; an exact replay at the same time is idempotent.
This makes the accepted append-only local evidence contract safer under
reconciliation replay without adding a provider client, attempt model, or
cross-owner field. Focused synthetic tests cover these rules.

## Decision gate

Until the owner returns the scope/estimate and any required upstream contracts,
stop implementation of attempt recovery, provider reconciliation, provider
controls, and admission reservations. The revision-bound admission,
provider-reported state, verified/manual outcome distinction, and filtered
read projection remain within D-012 and can continue to receive source-local
correctness fixes.

## Route receipt

Delivered once through `scenarios/research-desk/skills/research-coordination/scripts/inbox.py`
to the [Marketing and Presence inbox](../../../../../.vrooli/research/topics/marketing-and-presence/INBOX.md) under
`2026-12-11T17:08:02Z · from topic:personal-planner-maturity · decision`.
The exact ask and both required operator stances are in that inbox entry. The
manager's response is pending; delivery is not acceptance or an estimate.
