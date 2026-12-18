# Outreach operating map (canonical index)

**Start with the domain docs:** [`../docs/domains/outreach/README.md`](../docs/domains/outreach/README.md) · **data/recovery:** [`../docs/domains/outreach/DATA.md`](../docs/domains/outreach/DATA.md) · **machine catalog:** [`manifest.json`](manifest.json).

Outreach is a first-class Content Desk capability: tracked JSON registry + dated rule/source registers + scenario SQLite operational store + proof assets + operator dashboard. **Approval and send belong only to Vrooli Mail / Notification Hub + operator send grant. Agents never approve or send. Current real sends: 0.**

## Where things live

| I need to... | Go here |
|---|---|
| Understand the system end-to-end | [`../docs/domains/outreach/README.md`](../docs/domains/outreach/README.md) |
| See data ownership, schema, backup/restore | [`../docs/domains/outreach/DATA.md`](../docs/domains/outreach/DATA.md) |
| Read the process/prose playbooks | [`../../../docs/marketing/playbooks/README.md`](../../../docs/marketing/playbooks/README.md) |
| Review historical receipts | [`../../../docs/marketing/evidence/outreach/README.md`](../../../docs/marketing/evidence/outreach/README.md) |
| Edit campaigns/leads/sequences | [`campaigns/`](campaigns/) · [`sequences/`](sequences/) |
| Send/approval boundary or policy | [`rules/register.json`](rules/register.json) · [`sources/registry.json`](sources/registry.json) |
| Qualification state | `outreach.py lead qualification summary` · [`qualification/`](qualification/) |
| Exact first-touch packets | [`prepared/INDEX.md`](prepared/INDEX.md) |
| Reply packets/drafts | [`responses/`](responses/) |
| Proof assets (sample/directory/free tool/previews) | [`proof/README.md`](proof/README.md) |
| Opportunity model / money sprint report | [`planning/README.md`](planning/README.md) · [`proof/money-sprint-plan/index.html`](proof/money-sprint-plan/index.html) |
| Marketing schedule / proposed posts | [`planning/schedule.json`](planning/schedule.json) · [`proof/proposed-posts/README.md`](proof/proposed-posts/README.md) |
| Discovery or review mining | [`discovery/README.md`](discovery/README.md) · [`review-mining/README.md`](review-mining/README.md) |
| Operator dashboard | [`dashboard/index.html`](dashboard/index.html) |
| Operator decisions (Notification Hub asks) | [`operator-decisions/`](operator-decisions/) · pending `outreach-mail-setup` ask |
| Schema/migrations | [`schema/README.md`](schema/README.md) · [`schema/schema-v4.sql`](schema/schema-v4.sql) |
| Native API/CLI/UI | `content-desk outreach summary|campaigns|campaign|leads|packets|proof|experiments` · `/outreach` UI · [`../../api/internal/outreach/`](../../api/internal/outreach/) |
| Operational code/tests | [`../scripts/outreach.py`](../scripts/outreach.py) · [`../scripts/test_outreach.py`](../scripts/test_outreach.py) |
| Agent skill | [`../skills/outreach-campaign/SKILL.md`](../skills/outreach-campaign/SKILL.md) |

## Current state (2026-12-15)

- 5 campaigns, 75 real public leads, 10 sequences, 60 qualified leads (Aquila 19/20 with AQ-020 failed as a closed archive, O14 Market Scan 27/27, O14 content-sample-month 8/8, O2 6/6, SCRYR 0/14).
- 17 `prepared_not_submitted` first-touch packets; 0 real reply packets; 2 observational experiments (34 assignments).
- Planning layer: 11 modeled opportunities (portfolio + new candidates), 16-item dated schedule, 6 proposed posts, content-sample-month proof and AI-receptionist outline; all modeled inputs assumed, day-7 cash $0.
- 0 submitted for review, 0 approved, 0 delivered, 0 sends. Vrooli Mail account/draft authority and operator setup are still absent. One high-urgency Notification Hub decision (`outreach-mail-setup`, pending) asks the operator to complete the owner-only Mail binding and identity confirmation.
- SCRYR registration/exclusions remain unknown (4 gates pass per lead, 2 unknown); O14 offer and O2 line remain held.

## Daily commands (pick one entry point — no stray scripts)

```bash
content-desk outreach summary
content-desk outreach campaigns
content-desk outreach campaign aquila-launch-partners
python3 scenarios/content-desk/scripts/outreach.py doctor
python3 scenarios/content-desk/scripts/outreach.py summary
python3 scenarios/content-desk/scripts/outreach.py plan show
python3 scenarios/content-desk/scripts/outreach.py plan build
python3 scenarios/content-desk/scripts/outreach.py dashboard build
python3 scenarios/content-desk/scripts/outreach.py backup create
python3 -m unittest scenarios/content-desk/scripts/test_outreach.py
```

## Related portfolio/research pointers

Stable `OUTREACH.md` pointers exist on O6/O15/O14/O2/O5 line folders and on the `outreach-and-email`, `scryr-campaigns`, `marketing-and-presence`, `tool-sites`, `medical-practice-it-modernization` and `web-console-monetization` research topics. Those pointers link here; live state lives in Content Desk, not in duplicate notes.
