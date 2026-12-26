# Approval packet — Aquila / Vrooli launch partner and developer-channel outreach pack — AQ-002

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `aquila-launch-partners` · **Line:** O15 · **Project:** vrooli-marketing
**Lead:** Cooperpress (JavaScript Weekly / Node Weekly) <editor@cooperpress.com>
**Strategy / sequence:** `aquila-launch-partner-email` — first outbound node `P1`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `prepared_not_approved` · **score:** 92 · **tier:** A · **origin:** `public_business`
**Offer:** A truthful first look at Aquila (web-console scenario): a browser-based workspace for working with coding agents, with a pane-based terminal and message views. Reconnect-safe session continuity is a target in the repo and must be verified on the pinned build; no claim of users or revenue.
**Approval gate:** vrooli-mail exact draft revision + Notification Hub operator approval for any email; public community posts/submissions are operator-executed only

## Exact first message (draft)

**To:** Cooperpress (JavaScript Weekly / Node Weekly) <editor@cooperpress.com>
**Subject:** Aquila: a browser workspace for coding-agent work

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — I am building Aquila, a browser-based workspace for working with coding agents, with a pane-based terminal. I am looking for one honest first look from a developer audience, not a paid placement. The current repo targets reconnect-safe sessions; before you decide anything, I can send a 90-second demo and a short note on what is actually shipped in the build. Would that fit Cooperpress (JavaScript Weekly / Node Weekly)?

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

- **Aquila launch fact sheet** (prepared_proof_claims_require_build_verification): `scenarios/content-desk/outreach/proof/aquila-launch/fact-sheet.md`
- **Developer Launch Channels directory (prepared, not published)** (prepared_directory_proof_not_published): `scenarios/content-desk/outreach/proof/developer-launch-directory/index.html`
- **Aquila remote-coding workspaces review-mining report** (prepared_review_mining_public_evidence): `scenarios/content-desk/outreach/review-mining/aquila-remote-coding-workspaces/report.md`
- **Aquila operator decision preview AQ-001 (static)** (prepared_operator_decision_preview_not_live): `scenarios/content-desk/outreach/proof/approval-preview-examples/AQ-001.html`
- **Proposed Aquila launch post (drafted for review)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/aquila-launch-post.md`
- **Proposed reconnect-safe dev log (drafted for review)** (drafted_for_review_not_published): `scenarios/content-desk/outreach/proof/proposed-posts/aquila-reconnect-devlog.md`

## Readiness checks

- **Rule register status:** `not_ready` (register updated `2026-12-15`)
- **Pending prerequisites:**
- `operator_setup_incomplete`
- `sequence_not_finalized`
- `unresolved_personalization_tokens`
- **Required tokens:** company, first_name
- **Unresolved/operator-owned tokens:** first_name
- **Source + date:** newsletter editor / email pitch; 2026-12-15
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/aquila-launch-partners.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
