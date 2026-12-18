# Approval packet — O14 sample-first content month for local studios — C14-010

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `o14-content-sample-month` · **Line:** O14 · **Project:** tool-sites
**Lead:** Powerhouse Fitness and Yoga <admin@powerhousefitnessandyoga.com>
**Strategy / sequence:** `o14-content-sample-month` — first outbound node `M1`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `prepared_awaiting_offer_release` · **score:** 100 · **tier:** A · **origin:** `public_business`
**Offer:** One month of edited ready-to-post local content: 12 social posts, 4 customer emails and 5 seasonal ideas. Sample first, no charge; paid first-month pilot only after the O14 offer is released and exact scope/price are agreed.
**Approval gate:** vrooli-mail exact draft revision + Notification Hub operator approval; separate send grant; O14 offer release required; agent never sends

## Exact first message (draft)

**To:** Powerhouse Fitness and Yoga <admin@powerhousefitnessandyoga.com>
**Subject:** A sample month of local content for Powerhouse Fitness and Yoga

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — I wrote a sample month of content for a local studio: 12 short social posts, 4 customer emails and 5 seasonal ideas, edited so it sounds like a real neighbourhood business. I can send it over, and tailor one post to Powerhouse Fitness and Yoga if you want to see the style. No charge, no catch. Would that be useful to look at?

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

- **Content sample month (fictional studio, prepared proof)** (prepared_sample_proof_not_published): `scenarios/content-desk/outreach/proof/content-sample-month/index.html`
- **Content sample month proof notes** (prepared_sample_proof_not_published): `scenarios/content-desk/outreach/proof/content-sample-month/README.md`
- **Content sample month editable copy** (prepared_sample_proof_not_published): `scenarios/content-desk/outreach/proof/content-sample-month/sample-month.md`
- **Proposed sample-month method article (drafted for review)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/content-sample-month-method.md`

## Readiness checks

- **Rule register status:** `not_ready` (register updated `2026-12-15`)
- **Pending prerequisites:**
- `campaign_release_gate`
- `operator_setup_incomplete`
- `sequence_not_finalized`
- `unresolved_personalization_tokens`
- **Required tokens:** company, first_name
- **Unresolved/operator-owned tokens:** first_name
- **Source + date:** public studio website + web-search discovery; 2026-12-15
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/o14-content-sample-month.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
