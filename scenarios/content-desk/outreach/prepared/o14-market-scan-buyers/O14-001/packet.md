# Approval packet — O14 — Sample-first outreach to small agencies for the Company Market Scan reserve — O14-001

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `o14-market-scan-buyers` · **Line:** O14 · **Project:** tool-sites
**Lead:** Milk Street Marketing <info@milkstreetmarketing.com>
**Strategy / sequence:** `o14-market-scan-buyer` — first outbound node `M1`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `prepared_awaiting_offer_release` · **score:** 86 · **tier:** A · **origin:** `public_business`
**Offer:** A bounded public-source comparison for one vendor or market decision; sample first, paid $49 scan only if the operator releases the offer and a named buyer has a funded scope.
**Approval gate:** vrooli-mail exact draft revision + Notification Hub operator approval; offer release and payment route also gated

## Exact first message (draft)

**To:** Milk Street Marketing <info@milkstreetmarketing.com>
**Subject:** A sample public-source comparison for a client decision

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — I work on short public-source market comparisons for small agencies. I picked Milk Street Marketing because you make vendor and positioning calls for clients. I can send a one-page sample comparing two options in your client category, with every claim linked to a public source. Would that be useful to inspect?

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

- **O14 sample public-source Market Scan** (prepared_sample_proof): `scenarios/content-desk/outreach/proof/o14-market-scan-sample/index.html`
- **O14 sample sources receipt** (prepared_sample_proof): `scenarios/content-desk/outreach/proof/o14-market-scan-sample/sources.json`
- **Outreach Readiness Check free browser-only tool (prepared, not published)** (prepared_free_tool_lead_magnet_not_published): `scenarios/content-desk/outreach/proof/outreach-readiness-tool/index.html`
- **Philadelphia & South Jersey Web and Marketing Agencies directory (prepared, not published)** (prepared_directory_proof_not_published): `scenarios/content-desk/outreach/proof/local-agency-directory/index.html`
- **Proposed public-source comparison article (drafted for review)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/o14-public-source-comparison.md`

## Readiness checks

- **Rule register status:** `not_ready` (register updated `2026-12-15`)
- **Pending prerequisites:**
- `campaign_release_gate`
- `operator_setup_incomplete`
- `sequence_not_finalized`
- `unresolved_personalization_tokens`
- **Required tokens:** company, first_name
- **Unresolved/operator-owned tokens:** first_name
- **Source + date:** agency; 2026-12-15
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/o14-market-scan-buyers.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
