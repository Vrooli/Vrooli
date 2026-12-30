# Deployment — Nutrition Planner

Nooch is a single-person local install with one local dataset (D-046). Local use on the machine keeps the anonymous single-person experience, including local agents and Test Genie test mode. A caller forwarded from elsewhere, including through the UI proxy or tunnel, must be the verified installation owner; there is no per-user or shared-write kitchen, and a remote owner uses the same single dataset. Do not expose the API beyond the supported local and Tunnel Manager boundary.

## Local runtime

| Requirement | Detail |
|---|---|
| Lifecycle | Use `vrooli scenario` or the scenario Make targets; lifecycle owns ports, process management, and health checks. |
| API | Go service; port and health endpoint are declared by `.vrooli/service.json`. |
| UI | Vite/React bundle served by `ui/server.js`; proxies API and Connect RPC requests. |
| Storage | One SQLite database resolved by scenario ID through `api-core/storage`; generated artwork uses the scenario DataDir. |
| Access | Local use on this computer is anonymous and single-person. Forwarded/remote access requires the verified installation owner; Cloudflare Access also needs an explicit owner binding with `nutrition-planner:write` (read-only/watcher scope is insufficient). Local session proof and dev/test routing are local-only. `/health` stays public. |
| External services | None required for core use. Image Tools, assisted capture providers, USDA lookup, and Personal Planner links are optional integrations. |
| Network | Local UI/API communication is required. Outbound network is needed only for explicitly used URL/provider integrations. |
| Provider credentials | Owned by the provider scenario/platform; never store them in Nooch config, database, exports, logs, or client bundle. |
| Time | Store event instants in UTC and planning dates in the user's local timezone. Keep the host clock correct for scheduled work. |

The core local flows must continue to work without optional providers, image generation, or network access. Missing optional capabilities must be reported honestly and leave manual workflows available.

## Packaging and data

| Surface | Current form |
|---|---|
| API and UI | Built and run by the scenario lifecycle. |
| CLI | Typed interface to the same local API; not a separate planner or access-control layer. |
| Proto | Sources live under `packages/proto/schemas/nutrition-planner/`; generated clients are shared artifacts. |
| Transfer | `daily.recipes` and `daily.workspace` are versioned compatibility formats. The latter represents the one local dataset, not user-selectable workspaces. Its manifest must state omissions. |
| Complete backup | Current full backup is a manual, coordinated copy of SQLite, scenario DataDir, and ConfigDir. There is no automated backup target. See [RUNBOOK.md](RUNBOOK.md#backup-and-restore). |
| Curated artwork | Public, optimized UI assets ship with the application and have a manifest. Historical provenance gaps are recorded in [MEDIA.md](../concepts/MEDIA.md). |
| Address from outside | Tunnel Manager may publish the app. The address asks for Cloudflare's sign-in on every path except `/public`, and the API additionally requires the verified installation owner for forwarded kitchen requests ([D-048](../internal/DECISIONS.md#d-048--the-published-address-asks-for-a-sign-in)). `tunnel-manager access audit` shows the tunnel policy. |
| Example plan | None. The local install has no demo mode or demo seed command. Test fixtures are seeded only into isolated Test Genie databases. |

## Release checks

- [ ] Scenario setup and relevant release checks pass.
- [ ] A fresh install has one implicit local dataset, no sign-in or dataset chooser, and no demo plan, intake, stock, or target fixtures.
- [ ] A request from the local UI and CLI reaches the same preserved dataset on the release build.
- [ ] A forwarded anonymous request and a read-only Cloudflare binding are refused with a typed authorization error, while a verified owner reaches the same single kitchen and `/health` stays available.
- [ ] Dev/test routing is refused on forwarded/remote requests and remains available on the local machine.
- [ ] Core flows remain usable with optional providers and network unavailable.
- [ ] Database upgrades have been exercised against populated data and preserve existing records.
- [ ] Structured export reports included data and omissions. Full backup and restore of SQLite, DataDir, and ConfigDir has been verified for one local install; invalid restore preserves the prior usable data.
- [ ] PDFs and CSV have been inspected for real content, Unicode, and formula-like user text.
- [ ] No provider secret or credential appears in client assets, exports, logs, or generated documents.
- [ ] Deployment and security docs describe the local trust boundary accurately; business material is clearly marked as non-operative for this product.

## Recovery and rollback

Stop writes before copying or replacing the database. Keep a verified recovery copy before schema changes or restore. Never roll back to a schema that drops immutable recipe revisions, historical occurrences, intake, batches, or idempotency records. Restore through the staged, checkpointed path; do not combine a database snapshot with artwork or prompt files from another snapshot.

## References

- [RUNBOOK.md](RUNBOOK.md) — local operation and recovery.
- [SECURITY.md](../internal/SECURITY.md) — local trust boundary and sensitive data.
- [INTEGRATIONS.md](../concepts/INTEGRATIONS.md) — optional dependencies.
- [configuration.md](../reference/configuration.md) — runtime settings.
