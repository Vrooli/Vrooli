---
name: "outreach-campaign"
description: "Prepare approval-gated outreach campaigns: research real leads from public sources, qualify and score them, choose a complete branching sequence, personalize and review copy, stage proof assets and exact Vrooli Mail draft/review packets, and route replies/suppression/metrics without ever sending. Operator approval happens in Vrooli Mail/Notification Hub."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: [outreach, leads, prospecting, email, marketing, campaigns, approval, suppression, replies, proof]
  requires:
    scenarios: ["content-desk", "vrooli-mail", "prose-studio", "web-search", "search-hub"]
    commands: ["python3 scenarios/content-desk/scripts/outreach.py", "vrooli-mail drafts", "vrooli-mail review"]
  origin:
    kind: "authored"
---
## Outreach campaign

Prepare one outbound campaign from a real public need to an exact-revision approval packet. This skill produces **copy artifacts, proof assets, request templates and staged reply drafts only**. It never contacts a real person, never creates a provider-side send, never approves and never holds a send credential.

### Required reading (in order)

0. Canonical implementation docs: `scenarios/content-desk/docs/domains/outreach/README.md`, `DATA.md`, `scenarios/content-desk/outreach/INDEX.md` and `outreach/manifest.json` (start here; playbooks/evidence are canon and history, not live state).
1. `docs/marketing/playbooks/outreach-operating-system.md` — full process, rule register, store, gates and Vrooli Mail flow.
2. `docs/marketing/playbooks/conversation-trees.md` — 22-class branch library and campaign sequences.
3. `docs/marketing/playbooks/lead-generation-and-monetization.md` — lead sources, scoring, directories, reviews, lead magnets, social influence and proof assets.
4. `docs/marketing/playbooks/capability-placement.md` and `outreach-system-proposal.md` — owner map, ecosystem fit and placement decision.
5. `~/.vrooli/research/topics/outreach-and-email/MISSION.md` — shared rule register, fail-closed marketplace/jurisdiction boundaries, Vrooli Mail approval flow.
6. The line's own offer/truth canon (`offer-desk offers catalog-list`, `docs/monetization/`, SCRYR SC1 claims register for O6, `scenarios/web-console` facts for Aquila).

### Where durable data lives

Everything belongs in the scenario, not in temporary work/research folders:

```text
scenarios/content-desk/outreach/
  campaigns/<campaign>.json                 reviewable registry
  sequences/<sequence>.json                 complete branches
  sequences/scryr/<a-e>.json                SCRYR SC2-v6
  rules/register.json                       dated fail-closed rules
  proof/<campaign>/                         inspectable sample/proof assets
  operator-setup.example.json               template; real setup in ~/private/marketing/operator-setup.json (0600)
  prepared/<campaign>/<lead>/               packet.md + Vrooli Mail request templates
  responses/<campaign>/<lead>/              staged reply drafts (never sent)
  sources/registry.json                     allowed source families and blocked sources
  qualification/                            reviewable qualification snapshot (DB ledger authoritative)
  planning/                                 opportunity inputs, dated marketing schedule, generated money model
  outreach.db                               SQLite operational state
  suppressions.json                         portable suppression export
```

SCRYR privacy: repo campaign/prepared/proof/responses/DB data use **lead IDs only**; business names, URLs, public emails/phones and source captures stay in `~/private/scryr/prospects/`. Other campaigns store public business information only. Raw reply bodies are not stored in the repo store.

### Workflow

1. **Read the board and offer.** Confirm line, offer, audience, price/rights/delivery readiness and whether a gate is held. Do not create an outreach campaign for vaporware.
2. **Sense.** Use `search-hub query` first for prior work; `web-search` (L0 discovery, L1/L2 cited synthesis, L3 bounded investigation), `browser-automation-studio` for permitted rendered pages, and direct public business pages. Record every query/tool/date/source in `source_log`. Firecrawl provider if configured is an extraction adapter only; never bypass terms/logins. For public campaigns (not SCRYR), `outreach.py discover --campaign <id>` can run the compliant discovery runner and write a receipt; review candidates before `--apply`, and never bypass manual gates.
2b. **Research reviews/product gaps.** `outreach.py review-mining build --project <name>` validates public paraphrased observations with sources/limits and renders a gap matrix + offer hypotheses; never treat qualitative discussion as demand proof or store usernames/full quotes. `outreach.py copy-check --strict` must pass zero errors before packet generation/approval.
3. **Qualify.** Public business info only. Gates: fit, real business, geography, reachability, registration/exclusions where applicable, jurisdiction; unknown = hold. Score 0–100 with components and tier A–D; assign one strategy per lead; set `origin: public_business` and `source_family`. Re-check facts within 14 days of any send.
4a. **Qualify with evidence.** `outreach.py lead evidence add` for each campaign-required gate (`pass`/`fail`/`unknown`) with non-empty evidence ref/date; `lead qualification show` shows missing/unknown/fail; never invent pass. `lead qualification summary` reports counts. Qualification remains separate from operator approval/send.
4. **Sequence.** Reuse or author a complete branching sequence with initial + follow-ups + close + all reply classes (see `conversation-trees.md`). Every branch has an exit and suppression. No missing-token fallback. Never send two strategies to one person.
5. **Build proof.** Create one inspectable proof asset per campaign under `outreach/proof/` (sample preview, dated public-source comparison, factual launch sheet, synthetic example, public-safe directory, browser-only free tool). Separate verified facts from targets/plan; no fabricated users, revenue, reviews or results. Follow the directory/free-tool patterns (`outreach_directory.py`, `proof/developer-launch-directory`, `proof/outreach-readiness-tool`): omit emails/phones, disclose ownership/sponsorship and never claim live capture or publication without operator approval. Link it from the campaign and packet.
6. **Personalize with prose-studio.** Fill only tokens from verified public business information; use `prose-studio write --situation outreach-diagnostic|outreach-sample-first|outreach-partner-pitch|outreach-followup-branch` for voice/edit, passing only selected facts/claims. Outbound under 120 words; no attachment, image or pixel on first touch. Unresolved tokens remain explicit placeholders.
7. **Hostile review + claim check.** Ask: would I answer this? Is the observation true? Is the ask small? Is any claim unsupported? Is the channel allowed? Is the footer complete? Reject filler/flattery/false claims. SCRYR claims map to the SC1 register; Aquila claims require pinned-build verification.
8. **Sync and check rules.** 
   ```bash
   python3 scenarios/content-desk/scripts/outreach.py db init
   python3 scenarios/content-desk/scripts/outreach.py db sync
   python3 scenarios/content-desk/scripts/outreach.py rules check --campaign <id> --lead <id>
   python3 scenarios/content-desk/scripts/outreach.py setup status
   ```
   `blocked` means hard violation (jurisdiction/channel/origin/suppression/footer); `not_ready` lists pending prerequisites (qualified lead, operator setup, sequence review, tokens, approval).
9. **Generate packet.** `outreach.py packet-generate --campaign <id> --lead <id>` writes `packet.md`, `draft.request.template.json`, `review.request.template.json` and records `prepared_not_submitted` only. It refuses on blocked rules/suppression and never writes approval.
10. **Submit through Vrooli Mail only with authority.** With current draft authority: `vrooli-mail drafts create --request-file draft.request.json` (unsent), read back revision, then `vrooli-mail review request --request-file review.request.json` with a Document Manager original. If the service reports no account/draft grant or is down, leave `prepared_not_submitted` and say so. Never weaken or bypass the gate. Mirror the receipt with `outreach.py receipt apply --file <receipt.json>`.
11. **Operator decides.** Only the operator approves/edits/rejects the exact revision in Notification Hub. Agents never approve. An authorized caller may submit `vrooli-mail delivery send-approved` only after approval and with a current send grant; mirror the delivery receipt. Uncertain delivery is not permission to resend with a new command ID.
12. **Route and prepare replies.** `outreach.py reply classify --text "..."` or `reply route --campaign <id> --lead <id> --text "..."` (use `--dry-run` to preview). It stages a branch-specific draft and adds permanent suppression on opt-out/no-mail. Ambiguous/auto replies hold. For an active branch reply, `reply packet-generate --campaign <id> --lead <id>` creates the exact Vrooli Mail reply packet (refuses closed/suppressed/held branches); the same exact-revision approval/delivery receipt flow applies. No automatic reply or follow-up.
13. **Measure, experiment, rehearse and surface.** Record genuine observed outcomes with `outreach.py outcome add ... --evidence ...`; run `metrics`. Create cohorts with `experiment create/assign/report` (observational strategy cohorts or deterministic randomized sequence variants); no sends means `no_sends`, never zero performance. Run `outreach.py rehearsal run --out <file>` for a synthetic temporary-DB lifecycle proof, and `outreach.py dashboard build` for the self-contained operator dashboard. Stop rule: fewer than 2 answers in the first 30 sends stops and is reviewed. Missing data stays unknown, never invented.
14. **Model, schedule and surface.** Keep opportunity economics and the dated marketing schedule in `outreach/planning/`. Edit `opportunities.json` / `schedule.json` with explicit assumptions, evidence grade, blockers, evidence refs, kill rule and cheapest measurement; run `plan validate` and `plan build` to regenerate `planning/model.json` and `proof/money-sprint-plan/index.html`. Proposed posts live in `proof/proposed-posts/` with claims/evidence tables and gates; never mark a post published or an assumption observed without a dated observed result. Day-7 cash stays $0 until exact approval, offer release and observed closes exist. All inputs assumed/inferred stay labelled.
15. **Record evidence.** Update campaign/lead status with receipt refs; add evidence under `docs/marketing/evidence/outreach/<date>/`; weekly brief reads the packs, planning model/schedule, proposed posts and store.

### Native Content Desk read surface

Prefer the scenario CLI for read/query checks (it reads the same store through the Connect API and never writes):

```bash
content-desk outreach summary
content-desk outreach campaigns
content-desk outreach campaign <id>
content-desk outreach leads --campaign <id> --qualification held
content-desk outreach packets --state prepared_not_submitted
content-desk outreach proof --campaign <id>
content-desk outreach experiments --campaign <id>
```

Browser view: `/outreach`. Operator setup is surfaced as a Notification Hub decision pack under `outreach/operator-decisions/vrooli-mail-setup/`; the ask unlocks setup only, never message approval or sending.

### Commands

```bash
python3 scenarios/content-desk/scripts/outreach.py summary [--json]
python3 scenarios/content-desk/scripts/outreach.py validate
python3 scenarios/content-desk/scripts/outreach.py privacy-scan
python3 scenarios/content-desk/scripts/outreach.py db init && python3 scenarios/content-desk/scripts/outreach.py db sync
python3 scenarios/content-desk/scripts/outreach.py db status [--json]
python3 scenarios/content-desk/scripts/outreach.py setup status
python3 scenarios/content-desk/scripts/outreach.py rules list
python3 scenarios/content-desk/scripts/outreach.py rules check --campaign <id> --lead <id> [--channel email] [--jurisdiction US] [--stage prepare|send]
python3 scenarios/content-desk/scripts/outreach.py suppress add --email|--domain|--lead-id|--campaign <value> --reason "..."
python3 scenarios/content-desk/scripts/outreach.py suppress check --email <value>
python3 scenarios/content-desk/scripts/outreach.py reply classify --text "..."
python3 scenarios/content-desk/scripts/outreach.py reply route --campaign <id> --lead <id> --text "..." [--dry-run]
python3 scenarios/content-desk/scripts/outreach.py state show --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py events list --campaign <id>
python3 scenarios/content-desk/scripts/outreach.py outcome add --campaign <id> --lead <id> --kind meeting --value 1 --evidence "..."
python3 scenarios/content-desk/scripts/outreach.py metrics
python3 scenarios/content-desk/scripts/outreach.py receipt apply --file <receipt.json>
python3 scenarios/content-desk/scripts/outreach.py packet --campaign <id> --lead <id>
python3 scenarios/content-desk/scripts/outreach.py packet-generate --campaign <id> --lead <id> [--dry-run]
python3 scenarios/content-desk/scripts/outreach.py discover --campaign <id> [--apply]
python3 scenarios/content-desk/scripts/outreach.py directory build --campaign <id> --out <dir>
python3 scenarios/content-desk/scripts/outreach.py review-mining build --project <name>
python3 scenarios/content-desk/scripts/outreach.py copy-check [--campaign <id>] [--strict]
python3 scenarios/content-desk/scripts/outreach.py lead evidence add --campaign <id> --lead <id> --gate <gate> --status pass|fail|unknown --evidence-ref <ref> --evidence-date <YYYY-MM-DD>
python3 scenarios/content-desk/scripts/outreach.py lead qualification show|summary ...
python3 scenarios/content-desk/scripts/outreach.py approval-preview --campaign <id> --lead <id> --out <file.html>
python3 scenarios/content-desk/scripts/outreach.py sources list [--json]
python3 scenarios/content-desk/scripts/outreach.py reply packet-generate --campaign <id> --lead <id> [--draft-id N] [--dry-run]
python3 scenarios/content-desk/scripts/outreach.py experiment create|assign|report|list ...
python3 scenarios/content-desk/scripts/outreach.py rehearsal run [--out <file>]
python3 scenarios/content-desk/scripts/outreach.py dashboard build [--out <dir>]
python3 scenarios/content-desk/scripts/outreach.py plan show [--json]
python3 scenarios/content-desk/scripts/outreach.py plan validate
python3 scenarios/content-desk/scripts/outreach.py plan build [--out <dir>] [--json]
python3 scenarios/content-desk/scripts/outreach.py doctor [--json]
python3 scenarios/content-desk/scripts/outreach.py backup create [--out <zip>]
python3 scenarios/content-desk/scripts/outreach.py backup verify --in <zip>
python3 scenarios/content-desk/scripts/outreach.py backup restore --in <zip> --to <staging-dir>
```

Vrooli Mail approval shape:

```bash
vrooli-mail drafts create --request-file draft.request.json
vrooli-mail drafts get --account <ACCOUNT_ID> --id <DRAFT_ID> --json
vrooli-mail review request --request-file review.request.json
# operator approves exact revision in Notification Hub
vrooli-mail delivery send-approved --account <ACCOUNT_ID> --proposal <PROPOSAL_ID> --command <STABLE_ID>
```

### Non-negotiables

- **Never** call `delivery send-approved` yourself, invent an approval, hold a send credential, or write to a provider outside Vrooli Mail.
- **Never** let an agent approve or mark `approved`/`delivered`; only exact structured Vrooli Mail / Notification Hub receipts advance those states.
- **Never** contact marketplace-originated leads off-platform; uncertain origin stays out.
- **Never** use purchased lists, data brokers, guessed emails, mailbox probing, login-walled scraping, automated LinkedIn, or personal profile data.
- **Never** claim results, clients, users, revenue, lead counts, case studies or shipped features without dated, registered evidence; mark targets and unknowns plainly.
- **Never** send raw AI copy or unverified personalization tokens; missing token blocks send.
- **Never** store raw reply bodies or SCRYR business identity in the repository; hash/classification only, lead IDs only. Suppression is permanent and takes precedence.
- **US English B2B only** for email plus operator-executed public posts until the dated rule register clears another jurisdiction/channel; footer/sender identity/postal address come from the private operator setup.

### Examples

- SCRYR fence contractor pack: `campaigns/scryr-fence-south-jersey.json`, sequences `sequences/scryr/`, proof `proof/scryr-campaign-preview/index.html`, prepared `prepared/scryr-fence-south-jersey/SJ-CAM-004/packet.md`; campaign `prepared_not_approved`, leads `prepared_unqualified`, no send.
- Aquila launch partners: `campaigns/aquila-launch-partners.json`, proof `proof/aquila-launch/fact-sheet.md`, prepared `AQ-001`, `AQ-002`, `AQ-006`; public community path separate from email pitch; claims require pinned-build verification.
- O14 Market Scan reserve: `campaigns/o14-market-scan-buyers.json`, proof `proof/o14-market-scan-sample/index.html`; status `prepared_awaiting_offer_release`, no checkout/send.
- O14 content sample month: `campaigns/o14-content-sample-month.json`, proof `proof/content-sample-month/index.html`, 8 public studio leads qualified for route/fit and 8 packets staged; status `prepared_awaiting_offer_release`, no offer release/checkout/send. Planning model: `planning/opportunities.json`, `planning/schedule.json`, report `proof/money-sprint-plan/index.html`; proposed posts under `proof/proposed-posts/`.
- O2 medical records: `campaigns/o2-medical-records-review.json`, proof `proof/o2-records-review/outline.md`; status `prepared_held`, no reactivation.
