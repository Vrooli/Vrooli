# Approval packet — SCRYR — South Jersey fence contractor outreach pack — SJ-GLO-002

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `scryr-fence-south-jersey` · **Line:** O6 · **Project:** scryr-campaigns
**Lead:** lead SJ-GLO-002 (public business identity retained in private store)
**Strategy / sequence:** `d-bounded-pilot` — first outbound node `D1`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `prepared_unqualified` · **score:** 84 · **tier:** D · **origin:** `public_business`
**Offer:** One service, one small area, a postcard, a tracked page and an inquiry handoff; testing and no promised leads.
**Approval gate:** vrooli-mail exact draft revision + Notification Hub operator approval; separate send grant; agent never sends

## Exact first message (draft)

**To:** lead SJ-GLO-002 (public business identity retained in private store)
**Subject:** A proposed fence pilot for __COMPANY_FROM_PRIVATE_STORE__?

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — Would it be useful to review a proposed bounded test for __COMPANY_FROM_PRIVATE_STORE__: one service, one area, one defined print batch, a proposed response page and inquiry handoff? Price and payment terms are not set. If a pilot is later approved, the contractor would pay the printer directly; quantity, format, route and estimate remain unresolved. The proposed scope is not approved or built. I do not promise leads or revenue. I can share the one-page draft scope if useful.

__OPERATOR_SENDER_NAME__

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

- **SCRYR sample neighbourhood campaign preview (fictional)** (prepared_sample_proof): `scenarios/content-desk/outreach/proof/scryr-campaign-preview/index.html`
- **SCRYR proof notes** (prepared_sample_proof): `scenarios/content-desk/outreach/proof/scryr-campaign-preview/README.md`
- **SCRYR operator decision preview SJ-CAM-004 (lead-ID-only)** (prepared_operator_decision_preview_not_live): `scenarios/content-desk/outreach/proof/approval-preview-examples/SJ-CAM-004.html`
- **Proposed one-street pilot explainer (fictional preview, not published)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/scryr-one-street-pilot.md`

## Readiness checks

- **Rule register status:** `not_ready` (register updated `2026-12-15`)
- **Pending prerequisites:**
- `lead_not_qualified`
- `operator_setup_incomplete`
- `sequence_not_finalized`
- `unresolved_personalization_tokens`
- **Required tokens:** company, first_name, sender_name
- **Unresolved/operator-owned tokens:** company, first_name, sender_name
- **Source + date:** company website + web-search; 2026-12-15
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/scryr-fence-south-jersey.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
