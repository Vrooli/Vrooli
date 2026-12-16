# Outreach domain — canonical entry point

**Owner:** Content Desk. **Approval/send boundary:** Vrooli Mail drafts + Notification Hub exact-revision operator approval + a separate send grant. Agents never approve, send, call, text, mail or publish. **Status:** prepared/held campaigns only; 0 real sends.

Start here instead of digging through dated evidence snapshots or scripts. The machine-readable catalog is [`../../../../outreach/manifest.json`](../../../../outreach/manifest.json); the schema is [`../../../../outreach/schema/schema-v4.sql`](../../../../outreach/schema/schema-v4.sql).

## What this is

Outreach is a Content Desk capability for **approval-gated, evidence-backed one-to-one and public-channel outreach** across the portfolio: lead discovery and qualification, complete branching sequences, proof assets, exact Vrooli Mail approval packets, staged reply packets, suppression, experiments/cohort reporting, qualification evidence, opportunity economics/marketing schedule, proposed posts and an operator dashboard. It is implemented as a scenario-owned Python operational control plane over tracked JSON registries and a scenario-owned SQLite operational store, with a native read surface in Content Desk's Connect proto, Go API, CLI (`content-desk outreach ...`), and `/outreach` UI page. Vrooli Mail / Notification Hub remain the only approval and delivery boundary.

Strategic canon and process remain in [`docs/marketing/playbooks/`](../../../../../docs/marketing/playbooks/README.md). This folder documents the implementation, data ownership, lifecycle, recovery and portfolio links.

## Map

| Need | Path |
|---|---|
| Human operating map / index | [`../../../../outreach/INDEX.md`](../../../../outreach/INDEX.md) |
| Machine catalog + link inventory | [`../../../../outreach/manifest.json`](../../../../outreach/manifest.json) |
| Campaign/lead registry | [`../../../../outreach/campaigns/`](../../../../outreach/campaigns/) |
| Complete branching sequences | [`../../../../outreach/sequences/`](../../../../outreach/sequences/) |
| Dated rules & source-family registers | [`../../../../outreach/rules/register.json`](../../../../outreach/rules/register.json), [`../../../../outreach/sources/registry.json`](../../../../outreach/sources/registry.json) |
| Operational state DB (schema v4) | [`../../../../outreach/outreach.db`](../../../../outreach/outreach.db) |
| Schema + migration lineage | [`../../../../outreach/schema/`](../../../../outreach/schema/README.md) |
| Qualification snapshot | [`../../../../outreach/qualification/`](../../../../outreach/qualification/README.md) |
| Prepared first-touch packets | [`../../../../outreach/prepared/`](../../../../outreach/prepared/INDEX.md) |
| Reply packets / staged drafts | [`../../../../outreach/responses/`](../../../../outreach/responses/) |
| Proof assets (sample, directory, free tool, previews, content month, proposed posts) | [`../../../../outreach/proof/`](../../../../outreach/proof/README.md) |
| Opportunity model, money-sprint report, marketing schedule | [`../../../../outreach/planning/`](../../../../outreach/planning/README.md), [`../../../../outreach/proof/money-sprint-plan/index.html`](../../../../outreach/proof/money-sprint-plan/index.html) |
| Discovery receipts and query config | [`../../../../outreach/discovery/`](../../../../outreach/discovery/README.md) |
| Review-mining datasets/reports | [`../../../../outreach/review-mining/`](../../../../outreach/review-mining/README.md) |
| Operator dashboard | [`../../../../outreach/dashboard/index.html`](../../../../outreach/dashboard/index.html) |
| Native proto contract | [`../../../../../packages/proto/schemas/content-desk/v1/outreach/outreach.proto`](../../../../../packages/proto/schemas/content-desk/v1/outreach/outreach.proto) |
| Native API/CLI/UI | [`../../../../api/internal/outreach/`](../../../../api/internal/outreach/), [`../../../../api/handlers/outreach/`](../../../../api/handlers/outreach/), [`../../../../cli/domains/outreach/`](../../../../cli/domains/outreach/), [`../../../../ui/src/pages/OutreachPage.tsx`](../../../../ui/src/pages/OutreachPage.tsx) |
| Operational scripts & regression tests | [`../../../../scripts/outreach.py`](../../../../scripts/outreach.py), [`../../../../scripts/test_outreach.py`](../../../../scripts/test_outreach.py) |
| Skill | [`../../../../skills/outreach-campaign/SKILL.md`](../../../../skills/outreach-campaign/SKILL.md) |
| Process/prose playbooks | [`../../../../../docs/marketing/playbooks/`](../../../../../docs/marketing/playbooks/README.md) |
| Evidence timeline (immutable snapshots) | [`../../../../../docs/marketing/evidence/outreach/README.md`](../../../../../docs/marketing/evidence/outreach/README.md) |
| Operator setup template (supports `solo` and `vrooli` sending identities) | [`../../../../outreach/operator-setup.example.json`](../../../../outreach/operator-setup.example.json) |
| Operator decision packs (Notification Hub asks) | [`../../../../outreach/operator-decisions/`](../../../../outreach/operator-decisions/) · [`vrooli-mail-setup/ask-result.json`](../../../../outreach/operator-decisions/vrooli-mail-setup/ask-result.json) |
| Private SCRYR store | `~/private/scryr/prospects/outreach-pack-20261215.json` (mode 0600; never repo) |
| Private operator setup | `~/private/marketing/operator-setup.json` (mode 0600; absent until operator fills) |

## Operator decision surfaced

A Notification Hub decision ask is open for the remaining owner-only setup: subject `outreach-mail-setup`, ask `f142cf57-3ff7-4ba7-993e-ab71c6663870`, state **pending**. Its explainer, execution packet and sanitized ask record live under [`outreach/operator-decisions/vrooli-mail-setup/`](../../../../outreach/operator-decisions/vrooli-mail-setup/README.md). No answer, draft, approval, delivery or send occurred. The weekly brief renders this pending decision. This ask unlocks Mail setup only; later message approval remains a separate exact-revision decision.

## Native read surface

`OutreachService` in `packages/proto/schemas/content-desk/v1/outreach/outreach.proto` is implemented by `api/internal/outreach` (read-only SQLite projection over `outreach/outreach.db`) and `api/handlers/outreach`, surfaced by `content-desk outreach summary|campaigns|campaign|leads|packets|proof|experiments` and the `/outreach` UI page. It never writes, approves or sends.

## Lifecycle (state machine)

1. **Registry** — reviewed campaign/lead/sequence JSON (`outreach/campaigns`, `outreach/sequences`). `db sync` mirrors it into SQLite; registry wins for campaign/lead/sequence definitions, DB owns operational state.
2. **Qualification** — explicit `lead_gate_evidence` rows (`pass`/`fail`/`unknown`) against campaign-required gates. Missing/unknown/fail never qualifies. Current: 60/75 qualified (Aquila 19/20 with AQ-020 failed as closed archive, O14 Market Scan 27/27, O14 content-sample-month 8/8, O2 6/6, SCRYR 0/14).
3. **Prepare** — `packet-generate` renders exact first-touch `packet.md` + Vrooli Mail draft/review templates under `prepared/`; records `prepared_not_submitted` only. `rules check` must be `not_ready` with visible pending gates or `blocked` for policy violations.
4. **Route replies** — `reply route` classifies into 22 classes deterministically (holds auto/ambiguous), stages a branch draft, records only hash/class (no raw reply body), suppresses on opt-out/no-mail. Active branch replies can become exact reply packets via `reply packet-generate`; closed/suppressed branches refuse packets.
5. **Approve** — only Vrooli Mail / Notification Hub operator approval of the exact draft revision. `receipt apply` mirrors `review_submitted`, `approved`/`declined`, and `delivery_result`; refuses wrong revision, premature delivery and conflicting duplicate commands.
6. **Measure / learn** — events, audit, outcomes, per-strategy metrics and stop rule; experiments/cohorts per arm; synthetic `rehearsal run` in a temporary DB; dashboard and weekly brief reads.
7. **Backup / recover** — `backup create` writes a consistent DB + file bundle with SHA-256 manifest into `data/outreach/backups/`; `backup verify`/`restore` tested; `doctor` checks integrity/links/privacy.

## Commands (single entry point)

Native read surface through the Content Desk API/CLI/UI:

```bash
content-desk outreach summary
content-desk outreach campaigns
content-desk outreach campaign <campaign-id>
content-desk outreach leads --campaign <campaign-id> --qualification held
content-desk outreach packets --state prepared_not_submitted
content-desk outreach proof --campaign <campaign-id>
content-desk outreach experiments --campaign <campaign-id>
# Browser: /outreach (Content Desk UI)
```

Operational control plane (qualification evidence, packet generation, reply routing, planning and recovery):

```bash
cd /home/matthalloran8/Vrooli
python3 scenarios/content-desk/scripts/outreach.py summary
python3 scenarios/content-desk/scripts/outreach.py validate
python3 scenarios/content-desk/scripts/outreach.py doctor
python3 scenarios/content-desk/scripts/outreach.py privacy-scan
python3 scenarios/content-desk/scripts/outreach.py copy-check --strict
python3 scenarios/content-desk/scripts/outreach.py db init && python3 scenarios/content-desk/scripts/outreach.py db sync
python3 scenarios/content-desk/scripts/outreach.py lead qualification summary
python3 scenarios/content-desk/scripts/outreach.py rules check --campaign aquila-launch-partners --lead AQ-001
python3 scenarios/content-desk/scripts/outreach.py packet-generate --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py reply route --campaign <id> --lead <id> --text "..." --dry-run
python3 scenarios/content-desk/scripts/outreach.py reply packet-generate --campaign <id> --lead <id> --dry-run
python3 scenarios/content-desk/scripts/outreach.py experiment report --experiment aquila-channel-cohorts
python3 scenarios/content-desk/scripts/outreach.py rehearsal run --out /tmp/outreach-rehearsal.json
python3 scenarios/content-desk/scripts/outreach.py dashboard build
python3 scenarios/content-desk/scripts/outreach.py plan validate
python3 scenarios/content-desk/scripts/outreach.py plan build
python3 scenarios/content-desk/scripts/outreach.py backup create
python3 scenarios/content-desk/scripts/outreach.py backup verify --in <zip>
python3 scenarios/content-desk/scripts/outreach.py backup restore --in <zip> --to <staging-dir>
python3 -m unittest scenarios/content-desk/scripts/test_outreach.py
```

Makefile wrappers: `make -C scenarios/content-desk outreach-doctor`, `make -C scenarios/content-desk outreach-test`, `make -C scenarios/content-desk outreach-dashboard`, `make -C scenarios/content-desk outreach-backup`.

## Hard boundaries (never relax)

- Agents never approve, never send, never hold a send credential. Real approval is only Vrooli Mail / Notification Hub; delivery needs a separate send grant.
- US English B2B email plus operator-executed public posts only until the dated rule register clears another jurisdiction/channel.
- Public-business sources only; marketplace-originated leads stay on-platform; no purchased lists, brokers, guessed emails, login-walled scraping, LinkedIn automation or personal data. Source-family register is dated and requires terms review.
- Missing/unknown/fail qualification gate or missing personalization token blocks send; qualification is not approval.
- SCRYR repository rows/proof/responses/DB use lead IDs only; identity/contact/source captures live in the private store. Raw inbound replies are never stored in the repo.
- No published directory/free tool/offer/spend without operator approval and owning-surface gates (LPBS, funnel-builder, Offer Desk).
- Backup bundles must exclude private stores; restore never overwrites live data without explicit operator action.
