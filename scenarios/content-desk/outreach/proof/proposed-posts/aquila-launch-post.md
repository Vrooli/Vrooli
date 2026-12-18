# Proposed post — Aquila: a browser workspace for coding-agent work

**Post ID:** `post-aquila-launch`
**Line:** O15 (with O5 product readiness)
**Channel:** Aquila launch page / technical community post / newsletter companion
**Status:** drafted_for_review · not published · claims require pinned-build verification
**CTA:** Try the demo or self-host example once an approved link exists; reply with the task you use long-lived terminal sessions for.

---

## Draft

I have been building **Aquila**, a browser-based workspace for working with coding agents.

The repo describes it as a single-operator workspace with:

- a pane-based terminal for coding-agent work,
- message views alongside the terminal,
- session and transcript views for carrying context forward, and
- reconnect-safe session continuity as an explicit **target** — not a claim I am making for every browser today.

I am sharing it early because the useful question is narrow: when you run a coding agent for a long task, what actually breaks — the terminal fidelity, the context handoff, or the connection itself?

**What is in the current build vs what is a target**

This is the part I want to be precise about. The repository describes the product goals; it also says the current implementation may not match every requirement yet. Before anyone relies on a behavior, I will publish a dated shipped/not-shipped note for the pinned build and a short demo on that exact build.

Until then, the honest summary is:

| Area | Repo status | What I will show before claiming it |
|---|---|---|
| Browser terminal pane | Described in repo | Demo on pinned build |
| Message views / session context | Described in repo | Demo + exact build/version |
| Reconnect-safe input/session continuity | Target goal | Repeatable reconnect test on the pinned build |
| Durable sessions / transcript retrieval | Target goal | Shipped/not-shipped note |
| Mobile keyboard controls | Target goal | Pinned-build check |

**What it is not**

- It is not a claim that users, teams or revenue exist. None of that is claimed here.
- It is not a claim that reconnect works on every browser or replaces SSH/tmux. That comparison has not been verified.
- It is not an enterprise admin console or a hosted multi-tenant service by default; the repo describes a single-operator design with local/free paths.

If you work with coding agents and long-running terminal sessions, I would value one answer: **which failure would make a browser workspace worth trying for you?**

---

## Claims and evidence

| Claim | Status | Source / evidence | Boundary |
|---|---|---|---|
| Aquila is a workspace for coding agents with a pane-based terminal and message views | Repo description (not yet pinned-build verified) | `scenarios/web-console/README.md`, `scenarios/content-desk/outreach/proof/aquila-launch/fact-sheet.md` | Verify on pinned build before publishing as shipped |
| Reconnect-safe session continuity is a repo target | Observed in repo docs | `scenarios/web-console/README.md` (session continuity/product goals), fact sheet | Do not state as shipped behavior |
| Current implementation may not match every requirement yet | Observed in repo docs | `scenarios/web-console/README.md` note cited in fact sheet | Keep visible in copy |
| No users, revenue or funding claimed | Editorial boundary | fact sheet "must NOT say yet" | Re-check before publish |
| Demo link exists | **Not yet** | — | Publish only after recording and operator approval |

## Next gate

Verify the exact build/shipped claims and demo link with the operator; then route through Content Desk claims + exact-version approval and Channel Manager release. No publication is authorized by this draft.
