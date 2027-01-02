# Flows — Tool Sites

Canonical workflow and state-transition map for Tool Sites.

## Flow Inventory

`health` is stateless. The `releases` domain owns these stateful flows:

| Flow | Domain | Trigger | Outcome | Statefulness | Validation |
|---|---|---|---|---|---|
| Build and immutable release | releases | Owner/CLI supplies ordinary offer input, original site source/proof and requested release version. | Immutable manifest + artifact hashes and built release. | Hash/identity checks, build failure, duplicate version refusal. | Unit/API/CLI integration tests; manifest/hash invariants. |
| Preview, deploy, fail and rollback | releases | Operator/CLI requests preview/deploy or a deliberate failure drill. | Durable deploy/rollback receipts, last-good target and served-hash readback. | Ordered states, failed-release handling, exact rollback, revised deploy. | State-machine tests plus one private vertical-slice rehearsal. |
| Buyer-action join | releases | Buyer-facing primary action on an exact release. | Exact LPBS PS2 call/outcome reference or typed refusal/unavailable. | Offer/version mismatch refusal, unavailable dependency, duplicate callback idempotency. | Contract/integration tests with synthetic LPBS/disposable provider; no real charge. |
| Recipient bundle replay | releases | Recipient receives only the client bundle and runs build/edit/deploy/fail/restore. | Independent recipient evidence and exact final release readback. | Rebuild, named-tool edit, failed release, restore, replay. | Recipient replay evidence; no host-only rescue. |

## Flow Details

### Build and immutable release

- Owner domain: `releases`.
- Trigger: CLI/API/UI import/build request with ordinary Offer Desk offer id/version reference, original site structure/source and proof/evidence digests.
- Steps: validate inputs → resolve exact offer/version reference (or typed unavailable) → build immutable artifact + manifest → compute hashes → persist release and evidence references → return exact release identity/status.
- Failure modes: invalid/missing offer reference, malformed source, hash mismatch, storage failure; failed build never becomes a deployed release.
- Retry/cancel: identical retry is idempotent where release identity matches; partial failed builds leave no deployable state.

### Preview, deploy, fail and rollback

- Owner domain: `releases`.
- States: `draft` → `built` → `previewed` → `deployed`; explicit `failed` and `rolled_back` paths; `retired` terminal.
- Illegal transitions: deploy without a valid built/previewed manifest; rollback without a recorded last-good target; marking deployed before served-hash readback; stale version overwriting newer release state.
- Steps: private preview → private deploy → served-hash readback receipt → deliberate failed release drill → exact rollback to last-good target → revised deploy → readback receipt.
- Failure modes: unavailable storage/serving target, failed hash/readback, rollback target missing; old good release remains serving and failure is recorded.
- Retry/cancel: failed deploy/rollback is retry-safe and records receipts; no silent state change.

### Buyer-action join

- Owner domain: `releases` binding; LPBS owns outcome.
- Trigger: visible primary action on an exact deployed release.
- Contract: pass only supported Offer Desk offer id/version and LPBS site/visit attribution to the existing LPRS PS2 operation; no local checkout/order/receipt/entitlement state.
- Refusals: wrong offer, stale release version, missing/unsupported attribution, unavailable Offer Desk/LPBS; these produce no durable effects.
- Duplicate/idempotency: duplicate callbacks/retries do not duplicate an accepted outcome; replay returns the same exact outcome reference.
- Validation: synthetic LPBS/disposable-provider joins; refusal/idempotency tests; no real buyer or charge.

### Recipient bundle replay

- Owner domain: `releases`.
- Trigger: recipient receives only the client bundle.
- Steps: independent rebuild → named-tool edit → deploy → deliberate failure → exact restore → hash readback on a new session/phone.
- Failure modes: missing bundle source/hash/instructions, host-only dependency; evidence records failed arms truthfully.

## State Machines

| Domain/Flow | States | Illegal Transitions | Enforcement |
|---|---|---|---|
| releases / release lifecycle | draft, built, previewed, deployed, failed, rolled_back, retired | deploy before built; rollback without last-good target; deploy without served-hash readback; stale version update | Release domain state machine and persistence invariants; tests |
| releases / buyer-action join | requested, refused_unavailable, refused_wrong_offer, refused_stale, accepted_replayed, completed_reference | local charge/order write; duplicate accepted outcome; stale/wrong offer accepted | Release binding contract, synthetic LPBS integration tests, idempotency key |

## Maturity Ladder

Follow the template's Level 0–5 progression for the release and buyer-action flows: keep the inventory current, implement state/transition logic beside the domain, add matrix/trace tests, then use declarative/formal models where the workflow risk warrants. Do not create standalone prose in place of executable checks.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — domain map
- [`DATA.md`](DATA.md) — storage ownership
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — boundaries
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — LPBS/Offer Desk contracts
