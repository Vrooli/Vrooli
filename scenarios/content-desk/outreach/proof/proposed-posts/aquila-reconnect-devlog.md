# Proposed post — What "reconnect-safe" should mean in a browser terminal

**Post ID:** `post-aquila-reconnect-devlog`
**Line:** O15 / O5
**Channel:** Aquila dev log / engineering community post
**Status:** drafted_for_review · not published · conceptual draft, not a shipped-behavior claim
**CTA:** Share the exact failure you see after a network drop or tab refresh.

---

## Draft

"Reconnect-safe" is easy to put on a landing page and hard to mean.

For a browser workspace that runs a long-lived terminal session, there are at least four different promises people collapse into that phrase:

1. **The connection comes back.** The browser reconnects and the page is usable again.
2. **The process is still there.** The shell or agent did not exit because the socket dropped.
3. **No keystrokes are silently reordered or lost.** Input sequencing survives a reconnect instead of double-sending or dropping a command.
4. **The screen matches what happened.** Output produced while disconnected is replayed or reconciled, not silently skipped.

Those are different engineering problems with different failure modes. A product can satisfy (1) and still fail (3). It can keep the process alive and still lose the last 40 lines of output.

Aquila's repository lists reconnect-safe input sequencing and session continuity as a target. I am writing this as a framing note for how I intend to verify it, not as a claim that every case already passes.

**The test I want to run on a pinned build**

- Start a long-running command in a browser terminal session.
- Drop the network on purpose while the command continues.
- Send no input during the drop; then reconnect and check the full output.
- Repeat with input queued at the boundary: refresh the tab during a command and verify whether any keystroke is lost, duplicated or reordered.
- Open the same session from a second browser context and check what is shared vs per-client.
- Record the exact build, browser, steps and result — including failures.

Why this matters: developers already have `tmux` and SSH for durable sessions. A browser workspace has to be clear about what it adds and where it is weaker. Hiding a failure behind "reconnect-safe" in marketing copy makes the tool harder to trust, not easier.

If you use coding agents for long tasks, what breaks first for you: the process, the input, or the visible output? That answer is more useful than a generic "looks cool".

---

## Claims and evidence

| Claim | Status | Source / evidence | Boundary |
|---|---|---|---|
| Aquila repo lists reconnect-safe input sequencing / continuity as a target | Observed in repo docs | `scenarios/web-console/README.md`, `scenarios/content-desk/outreach/proof/aquila-launch/fact-sheet.md` | Not a shipped-behavior claim |
| The listed failure modes are distinct | Engineering framing | This draft | Do not claim Aquila currently passes/fails any case until tested |
| Test plan | Proposed | This draft | Run on pinned build before publishing results; report failures |

## Next gate

Run a real pinned-build verification and attach a dated receipt before publishing; no result may be implied in advance. Route through Content Desk claim verification and exact-version approval. No publication authorized.
