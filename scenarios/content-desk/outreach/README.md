# Content Desk outreach data

**Canonical entry point:** [`../docs/domains/outreach/README.md`](../docs/domains/outreach/README.md) · **Data/recovery:** [`../docs/domains/outreach/DATA.md`](../docs/domains/outreach/DATA.md) · **Machine catalog:** [`manifest.json`](manifest.json) · **Operating index:** [`INDEX.md`](INDEX.md).

Durable marketing control-plane data for approval-gated outreach. This is scenario-owned state, not a temporary work/research folder. It never sends and holds no send credential.

Every prepared packet and proposed post is registered as a reviewable `copy` deliverable owned by Prose Studio
(`scenarios/prose-studio/scripts/copy_deliverables.py`), and the operator reviews and rates them at Prose Studio's
`/review` surface. This topic owns the campaign, lead and rule data; Prose Studio owns the prose and its review.

## Layout

| Path | Purpose |
|---|---|
| `campaigns/*.json` | Reviewable campaign registry: line/project, offer, audience, status, approval gate, sequence IDs, leads, source log, proof assets, evidence refs |
| `sequences/*.json` | Complete branching sequences (outbound + follow-ups + close + every reply class with exits and send guard) |
| `sequences/scryr/*.json` | SCRYR SC2-v6 five-strategy sequences (A–E), copied as the durable canonical data copy |
| `prepared/<campaign>/<lead>/` | Exact approval packet (`packet.md`), Vrooli Mail `draft.request.template.json`, `review.request.template.json` (17 packets as of 2026-12-15) |
| `prepared/INDEX.md` | Index of staged approval packets and the operator submission path |
| `responses/` | Staged reply-branch drafts (`draft_for_operator_review`); no raw reply body and no send |
| `proof/` | Inspectable sample/proof assets linked from packets and campaigns (SCRYR preview, Aquila fact sheet, O14 sample scan, O2 outline, content sample month, AI receptionist outline, proposed posts, money-sprint report) |
| `planning/` | Reviewed opportunity inputs (`opportunities.json`), dated marketing schedule (`schedule.json`), generated money model (`model.json`) and model/report rules |
| `rules/register.json` | Dated rule register: US English B2B email + operator-executed public posts only; other jurisdictions/channels fail closed |
| `operator-setup.example.json` | Template for operator identity/footer/account setup; real file lives at `~/private/marketing/operator-setup.json` (mode 0600) |
| `operator-decisions/` | Notification Hub decision packs and sanitized ask results (currently pending `outreach-mail-setup`); decisions never approve a message or send |
| `sources/registry.json` | Dated source-family register: allowed fields, reuse conditions, exclusions (including blocked sources) |
| `qualification/` | Reviewable snapshot of qualification state; DB gate-evidence ledger is authoritative |
| `dashboard/` | Generated self-contained operator dashboard (`index.html`, `dashboard.json`); read-only, no scripts/analytics/emails |
| `outreach.db` | SQLite operational store (schema v4): conversation phases, reply classifications/response drafts, suppressions, approval/delivery receipt mirrors (kind first_touch/reply), **lead_gate_evidence qualification ledger**, experiments/assignments, events, audit, outcomes |
| `suppressions.json` | Portable export of the permanent suppression list from `outreach.db` |

## Status lifecycle

`prepared_not_approved` / `held` → `packet_prepared` → `submitted_for_review` (only with Vrooli Mail draft authority and a valid receipt) → `approved` (operator only, exact revision) → `delivered` (separate send grant + Vrooli Mail receipt) → `replied` / `closed` / `suppressed`.

The store refuses approval without a matching submitted review/revision and refuses delivery before approval or with a mismatched revision. Recorded outcomes are mirrored only from Vrooli Mail / Notification Hub receipts. Qualification is derived from explicit per-gate evidence rows (`lead_gate_evidence`) against each campaign's required gates; missing/unknown/fail stays held. Current 2026-12-15 state: 75 leads (60 qualified: Aquila 19, O14 Market Scan 27, O14 content-sample-month 8, O2 6; SCRYR 0 because registration/exclusions remain unknown; AQ-020 excluded as a closed archive), 17 `prepared_not_submitted` first-touch packets, 0 real reply packets, 2 observational experiments (34 assignments), 0 submitted for review, 0 approved, 0 delivered, 0 sends. `rehearsal run` proves first-touch and reply lifecycle only in a temporary synthetic DB. Planning/model layer covers 11 opportunities (all assumptions unobserved; modeled day-7 cash $0), a 16-item dated schedule and 6 claim-annotated proposed posts.

## Commands

Native Content Desk read surface: `content-desk outreach summary|campaigns|campaign|leads|packets|proof|experiments` and `/outreach` UI.

```bash
python3 scenarios/content-desk/scripts/outreach.py summary [--json]
python3 scenarios/content-desk/scripts/outreach.py validate
python3 scenarios/content-desk/scripts/outreach.py privacy-scan
python3 scenarios/content-desk/scripts/outreach.py db init
python3 scenarios/content-desk/scripts/outreach.py db sync
python3 scenarios/content-desk/scripts/outreach.py db status [--json]
python3 scenarios/content-desk/scripts/outreach.py setup status
python3 scenarios/content-desk/scripts/outreach.py sources list
python3 scenarios/content-desk/scripts/outreach.py lead evidence add --campaign <id> --lead <id> --gate <gate> --status pass|fail|unknown --evidence-ref <ref> --evidence-date <YYYY-MM-DD>
python3 scenarios/content-desk/scripts/outreach.py lead qualification show --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py lead qualification summary [--json]
python3 scenarios/content-desk/scripts/outreach.py approval-preview --campaign <id> --lead <id> --out <file.html>
python3 scenarios/content-desk/scripts/outreach.py rules list
python3 scenarios/content-desk/scripts/outreach.py rules check --campaign <id> --lead <id> [--channel email] [--jurisdiction US] [--stage prepare|send] [--json]
python3 scenarios/content-desk/scripts/outreach.py suppress add --lead-id <id> --reason "..."   # or --email/--domain/--campaign
python3 scenarios/content-desk/scripts/outreach.py suppress check --email <email> [--json]
python3 scenarios/content-desk/scripts/outreach.py reply classify --text "..."
python3 scenarios/content-desk/scripts/outreach.py reply route --campaign <id> --lead <id> --text "..." [--dry-run] [--json]
python3 scenarios/content-desk/scripts/outreach.py state show --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py events list --campaign <id> [--json]
python3 scenarios/content-desk/scripts/outreach.py outcome add --campaign <id> --lead <id> --kind meeting --value 1 --evidence "..."
python3 scenarios/content-desk/scripts/outreach.py metrics [--json]
python3 scenarios/content-desk/scripts/outreach.py receipt apply --file <vrooli-mail-receipt.json>
python3 scenarios/content-desk/scripts/outreach.py packet --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py packet-generate --campaign <id> --lead <id> [--force] [--dry-run]
python3 scenarios/content-desk/scripts/outreach.py reply packet-generate --campaign <id> --lead <id> [--draft-id N] [--dry-run]
python3 scenarios/content-desk/scripts/outreach.py experiment create --id <id> --campaign <id> --name "<name>" --mode observational_strategy|randomized_sequence --arm <name:value[:weight]> ...
python3 scenarios/content-desk/scripts/outreach.py experiment assign --experiment <id>
python3 scenarios/content-desk/scripts/outreach.py experiment report --experiment <id> [--json]
python3 scenarios/content-desk/scripts/outreach.py dashboard build [--out <dir>] [--json]
python3 scenarios/content-desk/scripts/outreach.py plan show [--json]
python3 scenarios/content-desk/scripts/outreach.py plan validate
python3 scenarios/content-desk/scripts/outreach.py plan build [--out <dir>] [--json]
python3 scenarios/content-desk/scripts/outreach.py rehearsal run [--out <file>] [--json]
python3 scenarios/content-desk/scripts/outreach.py doctor [--json]
python3 scenarios/content-desk/scripts/outreach.py backup create [--out <zip>]
python3 scenarios/content-desk/scripts/outreach.py backup verify --in <zip>
python3 scenarios/content-desk/scripts/outreach.py backup restore --in <zip> --to <staging-dir>
```

## Privacy

- SCRYR (O6): repo campaign, prepared packets, proof, responses and `outreach.db` contain **lead IDs only**; business names, URLs, public emails/phones, source captures and suppression emails live in `~/private/scryr/prospects/` or the private operator setup. `privacy-scan` enforces this across files and the DB.
- Other campaigns: public business information only; no personal data, no purchased lists, no marketplace-originated contacts.
- Raw inbound reply bodies are not stored in `outreach.db` or response draft files; events store a SHA-256 hash, length and classification only. Vrooli Mail owns message content.
- Vrooli Mail request templates contain placeholders for account, recipient, sender/footer and document refs; an authorized operator/caller completes them from verified sources.

## Approval

See `docs/marketing/playbooks/outreach-operating-system.md`, `docs/marketing/playbooks/outreach-system-proposal.md` and `skills/outreach-campaign/SKILL.md`. Vrooli Mail owns drafts/review/delivery; Notification Hub owns the operator's exact-revision approval; the operator owns send grants. Agents never approve or send.
