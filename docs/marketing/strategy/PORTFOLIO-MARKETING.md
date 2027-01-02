# Portfolio marketing plan

**Status:** operator-directed addition to the marketing plan of record, 2026-11-26. It records the operator's 2026-11-18 "one map" direction and the 2026-11-26 instruction to bring the marketing plans into line. It is directional canon. Live campaign, draft, claim, and publish state comes from the instrument; do not copy it here.

## Why this plan exists

The portfolio has fourteen income lines and a dozen scenarios that touch marketing. The failure mode is treating those scenarios as interchangeable and producing increments — a UI change, a research note, another draft — without ever producing a published artifact with a receipt. This plan names the path every line shares, the order in which the system earns the right to automate more of it, and the operator surface that keeps the whole thing manageable.

## The model

Marketing is a path through scenarios, not a scenario. Each layer has one job and hands off to the next.

| Layer | Question it answers | Surfaces | Output |
|---|---|---|---|
| Direction | Why do anything? | Objectives `T1` and `T3`; portfolio lines `O1`–`O14` | A line and a target |
| Offer | What can actually be sold? | `offer-desk`, `landing-page-business-suite`, `funnel-builder`, `money-ledger`, product scenarios | An offer, price, rights, delivery path |
| Strategy and evidence | Who, why now, and what is true? | This folder, `signal-inbox`, research topics, `research-desk`, `knowledge-observatory` | Audience, channel, campaign plan, verified claims |
| Production | How do we make the artifact? | `prose-studio`, `asset-studio`, `backdrop-studio`, `image-tools`, `browser-automation-studio`, `music-tools`, `brand-manager` | Draft, image, screenshot, film |
| Control | What may leave the building? | `content-desk` | Reviewed, approved, recorded artifact |
| Distribution and learning | Did it reach anyone, and what next? | `channel-manager`, search measurement, LPBS analytics, `notification-hub`, `command-center`, the portfolio HTML brief | Receipt, metric, next decision |

**Use the question, not the tool name.** "What should we sell?" belongs to Offer Desk. "What should we say?" belongs to this canon and Prose Studio. "May this ship?" belongs to Content Desk. "Who published it?" belongs to Channel Manager.

## The loop

Every marketing result travels the same eight steps. A step may be omitted only when it genuinely does not apply. Approval is never omitted.

| # | Step | Question | Owner surface | Output |
|---|---|---|---|---|
| 1 | Sense | Is there a real signal? | `signal-inbox`, research topics, search demand | Evidence with a source |
| 2 | Decide | What, to whom, on which channel, why now? | Line plan, this canon, `content-desk` campaign | Campaign and artifact slots |
| 3 | Draft | What does the artifact say? | `prose-studio`, `asset-studio`, `browser-automation-studio`, `image-tools` | Draft with declared claims and sources |
| 4 | Check | Is every claim true, and does the format exist? | `content-desk` claims and review | Pass, or a refusal with reasons |
| 5 | Approve | Does the operator accept this exact version? | `notification-hub` decision page | Approval bound to a revision |
| 6 | Release | Did it actually go out? | `channel-manager`, LPBS, an approved sender | Publish receipt |
| 7 | Measure | What happened? | `channel-manager` metrics, LPBS, search, `money-ledger` | Measured result; unknown stays unknown |
| 8 | Learn | What changes next week? | `content-desk` history, typed observations | Next batch, canon change, skill, or kill |

**Invariants.**

- No claim without evidence.
- No publish without exact-version operator approval.
- No invented metric; missing data is reported as missing, never zero.
- No money without a ledger entry.
- No host repair inside a marketing pass.
- No new scenario or tool unless it removes a named gate in this plan.

## Demand motions

Marketing is five motions, not one activity. A line usually needs two or three.

| Motion | Meaning | Primary instruments | Lines |
|---|---|---|---|
| Find | Be discoverable when someone searches or asks an assistant | Search measurement, service pages, launch kit, directories and communities | `O14`, `O5`, `O3` |
| Convince | Make belief: positioning, proof, page, screenshots, film | Offer Desk, LPBS, `asset-studio`, `launch-video` | All lines |
| Reach | Put it in front of people: social, community, email, video | `marketing-and-presence`, `outreach-and-email`, `channel-manager`, `ai-video-production-and-funnels` | `O5`, `O7`, `O6`, `O1`, `O8` |
| Convert | Make buying and delivery effortless, with a receipt | LPBS, `money-ledger`, `tool-sites` | `O14`, `O5`, `O3` |
| Learn | Compare, kill weak work, improve the next batch | Content Desk history, Channel Manager metrics, Money Ledger | All lines |

## Portfolio lines and end states

Status is owned by `~/.vrooli/portfolio/LINES.md`; this table is intent only.

| Line | Motions | End state |
|---|---|---|
| `O14` Small paid services | Find, Convince, Convert, Learn | Three services live, each with a page a stranger finds, a sample that proves it, self-serve checkout, verified delivery, and a reconciled receipt. One service gets three no-help orders in thirty days. |
| `O5` Vrooli release | Find, Convince, Reach, Convert | Aquila is released, explained, and marketed: landing page, launch film, channel cuts, weekly posts, search discovery, and a working checkout. First subscription payment is measured from impression to purchase. |
| `O3` Books on Amazon | Find, Convince, Convert | Two niches with evidence of buyers, print-ready books, covers at the operator's bar, a listing, and approved advertising only where it earns it. First verified royalty, then repeatable sales. |
| `O1` Freelance work | Convince, Reach (personal) | Fast, specific, truthful proposals to funded jobs, backed by visible public work. Five replies prepared in ten minutes, sent by the operator, with a measured response rate. |
| `O8` Job fallback | Convince, Reach (personal) | A reviewed résumé and letter that beat the baseline on named measures, with months of genuine public activity behind the application. |
| `O7` Video channels | Reach, Convince | A repeatable production pipeline for launch films and niche channels, with packaging, thumbnails, sound, and a buyer path. Films funnel measured traffic to an offer. |
| `O6` SCRYR campaigns | Reach (direct, approval-gated) | Five contractor conversations that start where contact is invited, each exact contact approved first, with no off-platform contact with marketplace leads. |
| `O4` Workbook and Magazine | Convince, Convert | One narrow print or ChatGPT use case a stranger would use, reusing the book engine and a storefront. A stranger uses a working prototype; the first print order is placed. |

## System end state

- Every sellable thing is an Offer Desk record with a price, rights, delivery path, and readiness state.
- Every push is a Content Desk campaign with a slot budget, one audience, named channels, and a hypothesis.
- Every artifact is drafted from verified claims and an active post type.
- Every release has an exact-version approval and a Channel Manager receipt.
- Every metric is measured or explicitly missing; no generated number stands in for a measurement.
- Every active line has a named demand motion, a funnel, and a sensor that shows when data is absent.
- Every week the operator receives one HTML brief and a short batch of HTML decision pages.
- The marketing loop costs the operator no more than 45 minutes a week.

**Operator contract.** Direction, taste, rights, money, and exact-version approval stay with the operator. Everything else is prepared. A recurring step that requires the operator to perform a task rather than approve a prepared artifact is a defect.

**Agent contract.** Sense, draft, check, package, release, measure, and propose the next batch. An agent may not invent a claim, skip the gate, or treat an increment as a landing.

## Phases and gates

Sequence by proof, not by scenario count. A later phase does not start until the earlier showcase exists.

| Phase | Scope | Showcase | Gate |
|---|---|---|---|
| 0 | Board hygiene: only real campaigns in the index; one real campaign per active line; a supported campaign close/archive action | One honest board | No test, fixture, or eval campaign remains active |
| 1 | Prove one loop end to end with `marketing-and-presence` (`MP1` + `MP3`) | One artifact through draft, claim check, review, operator approval, one channel release, receipt, and a measured result, in 45 operator minutes or less | A publish record exists and cites a verified claim |
| 2 | Make demand findable with `search-and-web-presence` (`SP1` + `SP2`) | One `O14` service page live with real query data and a keyword decision checked against results | Search Console, Bing, or IndexNow reads return real data for the page |
| 3 | Add reach and conversion with `outreach-and-email` (`OE1` + `OE2`), `launch-video` (`LV1` + `LV6`), and LPBS plus Money Ledger | One approved outreach reply and one measured purchase path, each with a receipt | An external contact and a payment both reconcile to records |
| 4 | Portfolio rhythm: every active line has a funnel, a weekly card, and a batched decision set; the brief is generated from the board | One week where the operator only reads, taps, and judges | No manual status gathering remains |

**One loop before breadth.** Do not add a second channel, format, or campaign until Phase 1 has a publish record and a measured result. `MP2` UI work, `MP6` site previews, and `SP2` demand sheets are inputs to that proof, not substitutes for it.

## Control plane and reporting

The operator does not read every scenario. The operator reads one brief and answers a short list of decisions.

1. **Sources of truth** — Offer Desk for what is sellable; Content Desk for campaigns, slots, drafts, claims, approvals, and publish history; Channel Manager for releases and metrics; LPBS and Money Ledger for orders and revenue; search and research for demand and capability.
2. **One board read** — `content-desk.board-read` returns current campaign and draft work, the deterministic next action per draft, capability readiness gaps, offer release readiness, and a diff against a baseline. `offer-desk.attention-triage` shortlists offers that need attention.
3. **Two outputs** — a weekly HTML brief and a batch of HTML decision pages.
4. **Operator** — reads, taps, judges, and sets direction. No gathering, no chasing, no manual status.
5. **Decisions become work** — approved decisions become backlog items or research commissions; rejections record a reason; unanswered decisions stay visible.
6. **Receipts close the loop** — releases, metrics, orders, and outcomes return to the board, and the next brief is generated from them.

**Weekly brief sections.** What shipped; what it earned; what is blocked; what is next; the decisions waiting; the risks that fired; promises kept or missed. Every figure names its source and date. A missing figure says so.

**Decision page contract.** Phone-first; no network dependencies; the question, the big picture, why now, what happens if unanswered, the recommendation and its reason, and the options with what executes on each. It presents the exact artifact version and its evidence. It is never a restatement of the cover text. This is the F168 standard.

**Cadence.** One weekly brief. Decisions batched weekly; a fired risk may interrupt. Daily interruptions are reserved for safety, money, or a blocked loop.

## Structural gaps

These are durable gaps, not live counts.

1. **Campaign lifecycle is declared but not exposed.** The Content Desk state model declares `proposed → active → closed`, but the supported commands only create, activate, and list. The board therefore carries test, fixture, and evaluation campaigns as active. The board cannot become honest until the owning scenario implements a supported close action.
2. **The marketing team is disabled.** `marketing-crew` has no heartbeat, so no standing owner keeps the loop moving between commissions.
3. **The approval and publish path has not completed once.** No artifact has gone from a verified claim to operator approval to a release receipt. The learning loop has no data until the first artifact ships.
4. **Channel Manager has no connected identity.** Without an attributable account there is no release queue, receipt, or metric.
5. **Search measurement is absent.** There is no Search Console, Bing, or IndexNow path, and `seo-optimizer` invents keyword volumes. Treat its numbers as suspect until replaced.
6. **Most post types are v0.** Image and video formats lack paired skills, so Content Desk refuses to approve them and the launch campaign cannot fill those slots.
7. **The outreach path is not built.** There is no approval-gated email or public-reply route, and marketplace non-circumvention rules must gate any contact.
8. **The weekly brief is portfolio-level.** It is not generated from the marketing board, so marketing status is reconstructed by hand.
9. **No line has a demand sensor.** There is no per-line view that separates "no traffic" from "no measurement".
10. **Video capacity is gated.** Host disk and memory admission block render-heavy work; the pipeline cannot be proven until admission is routine.

## Rules for future work

- Every marketing work item names its line, demand motion, loop step, evidence path, and landing test.
- A draft is not a landing. A UI increment is not a landing. A research note is not a landing. A publish receipt or a measured result is a landing.
- Prefer one real campaign over many drafts. Prefer one published artifact over ten approved-in-principle plans.
- Do not copy live status, counts, or next actions into canon. Read the instrument.
- Decisions are packets, not tasks. Write them for a phone, with the consequence of silence stated.
- Keep the operator's recurring cost at or below 45 minutes a week. Cut batch size before cadence.
- A phase gate is hard. If a showcase is missing, stop and fix it rather than starting the next phase.

## Cross-references

- [`../README.md`](../README.md) — plan-of-record entrypoint and module map.
- [`../operating/OPERATING_MODEL.md`](../operating/OPERATING_MODEL.md) — team operating model and instrument contract.
- [`CAMPAIGNS.md`](CAMPAIGNS.md) — campaign index and sequencing rule.
- [`CHANNELS.md`](CHANNELS.md) — per-platform publishing rules.
- [`../../monetization/README.md`](../../monetization/README.md) — positioning, pricing, and catalog ground truth.
- `~/.vrooli/portfolio/LINES.md` — live line status and milestones.
- `~/.vrooli/research/topics/` — research programmes and their work plans.
