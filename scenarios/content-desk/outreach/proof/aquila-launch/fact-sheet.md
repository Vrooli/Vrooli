# Aquila launch fact sheet — proof asset

**Status:** prepared proof sheet · claims require exact-build verification before any send
**Campaign:** `aquila-launch-partners`
**Scenario:** `web-console` (brand: Aquila; technical key stays `web-console`)
**Prepared:** 2026-12-15

> **Verification boundary.** This sheet copies what the repository and campaign canon say. `scenarios/web-console/README.md` explicitly says its product goals describe a target rewrite scope and "current implementation may not match every requirement yet". Do not convert a target goal into a "shipped" promise in outreach until the operator verifies the pinned build and a real demo link exists. No user counts, revenue, funding or customer logos are claimed.

## What Aquila is (repo description)

Aquila is a workspace for working with coding agents: see which conversations need attention, read structured answers, inspect their files, and carry useful context into the next conversation. Its pane-based terminal remains available alongside message views.

Source: `scenarios/web-console/README.md` (opening paragraph) and `scenarios/web-console/PRD.md` (purpose).

## Product goals named in the repo (not a release checklist)

- Pane-based terminal workspace with multiple terminals.
- Interactive CLI fidelity in the browser (Claude Code / Codex-class flows).
- Durable sessions with default expiration set to never.
- Reconnect-safe input sequencing and session continuity after refresh/reconnect; missed output while disconnected is replayed.
- AI command input with local Ollama primary and provider fallback.
- Mobile keyboard controls; session archive with transcript retrieval; groups, roles and handoffs; sender-owned snippets.
- Single-operator personal server design; optional Vrooli subscription identity and user-owned provider keys. Local Ollama and BYOK are free paths; Vrooli-supplied inference is metered through the platform, not decided by Aquila.

Source files: `scenarios/web-console/README.md` (Product Goals, Session Continuity, Single-User Design), `scenarios/web-console/PRD.md`.

## Campaign positioning already recorded in canon

> "A truthful first-marketed look at Aquila, the browser-based terminal workspace with durable, reconnect-safe sessions — enough real evidence to prompt an operator to try it on their own instance."

Source: `docs/marketing/strategy/CAMPAIGNS.md` (Aquila launch 2026-09-17).

## What a partner pitch may say (only after operator verifies)

- Aquila is a self-hosted, single-operator workspace for working with coding agents in a browser, with a pane-based terminal and message views.
- The repo targets reconnect-safe sessions and transcript continuity; the exact behavior on the pinned release must be demonstrated, not asserted.
- There is no paid placement being requested in the partner-email sequence; if a newsletter only offers sponsorship, ask for its rate and bring it back as an option.
- Free paths exist (local Ollama / BYOK); no account is required for local terminal use per the PRD.

## What a partner pitch must NOT say yet

- "Users / teams / customers already rely on it" — no verified user count.
- "Guaranteed reconnect-safe on every browser" — target goal; verify on pinned build.
- "Replaces SSH/tmux / free alternatives" — comparison requires the O15 task comparison evidence.
- "Revenue, funding, acquisition interest" — none claimed in this asset.
- Any quote, testimonial or review not captured and approved.
- Any 90-second demo link until the video actually exists and the operator approves it.

## Naming and links

- Public product name: **Aquila**.
- Technical scenario key: `web-console`.
- Existing campaign plan: `docs/marketing/strategy/CAMPAIGNS.md`.
- Existing post/claim state comes from Content Desk; do not duplicate status here.

## Next proof needed

1. Operator verifies current shipped status on the pinned build (terminal, reconnect, session continuity, mobile) and records a dated receipt.
2. Record one short unedited demo (or exact screenshot capture) with artifacts and link.
3. Update this sheet with the verified build/version/date before any partner outreach references it.
