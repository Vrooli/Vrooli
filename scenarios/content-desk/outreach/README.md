# Content Desk outreach data

Durable marketing control-plane data for approval-gated outreach. This is scenario-owned state, not a temporary work/research folder. It never sends and holds no send credential.

## Layout

| Path | Purpose |
|---|---|
| `campaigns/*.json` | Reviewable campaign registry: line/project, offer, audience, status, approval gate, sequence IDs, leads, source log, proof assets, evidence refs |
| `sequences/*.json` | Complete branching sequences (outbound + follow-ups + close + every reply class with exits and send guard) |
| `sequences/scryr/*.json` | SCRYR SC2-v6 five-strategy sequences (A–E), copied as the durable canonical data copy |
| `prepared/<campaign>/<lead>/` | Exact approval packet (`packet.md`), Vrooli Mail `draft.request.template.json`, `review.request.template.json` (9 packets as of 2026-12-15) |
| `prepared/INDEX.md` | Index of staged approval packets and the operator submission path |
| `responses/` | Staged reply-branch drafts (`draft_for_operator_review`); no raw reply body and no send |
| `proof/` | Inspectable sample/proof assets linked from packets and campaigns (SCRYR preview, Aquila fact sheet, O14 sample scan, O2 outline) |
| `rules/register.json` | Dated rule register: US English B2B email + operator-executed public posts only; other jurisdictions/channels fail closed |
| `operator-setup.example.json` | Template for operator identity/footer/account setup; real file lives at `~/private/marketing/operator-setup.json` (mode 0600) |
| `outreach.db` | SQLite operational store: conversation phases, reply classifications, response drafts, suppressions, approval/delivery receipt mirrors, events, audit, outcomes |
| `suppressions.json` | Portable export of the permanent suppression list from `outreach.db` |

## Status lifecycle

`prepared_not_approved` / `held` → `packet_prepared` → `submitted_for_review` (only with Vrooli Mail draft authority and a valid receipt) → `approved` (operator only, exact revision) → `delivered` (separate send grant + Vrooli Mail receipt) → `replied` / `closed` / `suppressed`.

The store refuses approval without a matching submitted review/revision and refuses delivery before approval or with a mismatched revision. Recorded outcomes are mirrored only from Vrooli Mail / Notification Hub receipts. Current 2026-12-15 state: 9 `prepared_not_submitted` packets, 0 submitted for review, 0 approved, 0 delivered, 0 sends.

## Commands

```bash
python3 scenarios/content-desk/scripts/outreach.py summary [--json]
python3 scenarios/content-desk/scripts/outreach.py validate
python3 scenarios/content-desk/scripts/outreach.py privacy-scan
python3 scenarios/content-desk/scripts/outreach.py db init
python3 scenarios/content-desk/scripts/outreach.py db sync
python3 scenarios/content-desk/scripts/outreach.py db status [--json]
python3 scenarios/content-desk/scripts/outreach.py setup status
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
```

## Privacy

- SCRYR (O6): repo campaign, prepared packets, proof, responses and `outreach.db` contain **lead IDs only**; business names, URLs, public emails/phones, source captures and suppression emails live in `~/private/scryr/prospects/` or the private operator setup. `privacy-scan` enforces this across files and the DB.
- Other campaigns: public business information only; no personal data, no purchased lists, no marketplace-originated contacts.
- Raw inbound reply bodies are not stored in `outreach.db` or response draft files; events store a SHA-256 hash, length and classification only. Vrooli Mail owns message content.
- Vrooli Mail request templates contain placeholders for account, recipient, sender/footer and document refs; an authorized operator/caller completes them from verified sources.

## Approval

See `docs/marketing/playbooks/outreach-operating-system.md`, `docs/marketing/playbooks/outreach-system-proposal.md` and `skills/outreach-campaign/SKILL.md`. Vrooli Mail owns drafts/review/delivery; Notification Hub owns the operator's exact-revision approval; the operator owns send grants. Agents never approve or send.
