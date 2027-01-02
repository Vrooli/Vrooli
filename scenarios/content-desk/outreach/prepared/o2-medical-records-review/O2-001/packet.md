# Approval packet — O2 — Prepared outreach pack for a replacement medical-practice records review — O2-001

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `o2-medical-records-review` · **Line:** O2 · **Project:** medical-practice-it-modernization
**Lead:** Haddonfield Dental <patientrelations@haddonfielddental.com>
**Strategy / sequence:** `o2-medical-records-review` — first outbound node `H1`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `prepared_held` · **score:** 84 · **tier:** A · **origin:** `public_business`
**Offer:** A fixed-fee written review or modernization judgment for a small practice; scope and price require operator approval and line reactivation.
**Approval gate:** O2 line is held; operator reactivation plus vrooli-mail exact approval required before any draft or contact

## Exact first message (draft)

**To:** Haddonfield Dental <patientrelations@haddonfielddental.com>
**Subject:** How does your office track records across systems?

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — I help small medical practices review how records move between intake, scheduling, notes and billing. I am not selling software; I am checking whether a short fixed-fee records-system review would be useful. When a chart or form needs to be found across systems at Haddonfield Dental, how often does someone have to re-enter it?

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

- **O2 records review outline and synthetic example** (prepared_proof): `scenarios/content-desk/outreach/proof/o2-records-review/outline.md`
- **Proposed records-review questions article (drafted for review)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/o2-records-review-questions.md`

## Readiness checks

- **Rule register status:** `not_ready` (register updated `2026-12-15`)
- **Pending prerequisites:**
- `campaign_release_gate`
- `operator_setup_incomplete`
- `sequence_not_finalized`
- `unresolved_personalization_tokens`
- **Required tokens:** company, first_name
- **Unresolved/operator-owned tokens:** first_name
- **Source + date:** dental; 2026-12-15
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/o2-medical-records-review.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
