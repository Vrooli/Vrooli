# Browser terminals and coding-agent workspaces — public evidence review

**Project:** `aquila-remote-coding-workspaces` · **Collected:** 2026-12-15 · **For:** O5, O15, web-console
**Category:** Browser-based terminals, remote shells and coding-agent workspaces

**Status:** qualitative public-evidence scan for product-gap and offer hypotheses — not demand proof or a statistical survey. No external contact occurred.

## Method

Public Hacker News discussions (via the public Hacker News Algolia API), public GitHub issues and official project/GitHub documentation, discovered with web-search and direct page/API retrieval. Each observation is a short paraphrase with theme coding and a source link; no usernames, full comment copies, login-walled pages, purchased data or private messages are stored. This is a qualitative product-gap scan, not a survey.

## Limits (read before reuse)

- Non-representative public sample; discussion participants skew technical and self-selecting.
- Some GitHub issues are old (2012/2023) and may be fixed; they show historical friction, not current bug status.
- A public complaint does not measure willingness to pay, market size or conversion.
- No task comparison or hands-on build verification was run in this scan.
- Observations are paraphrases, not verbatim quotes; check the linked source before reusing any claim.

## Gap matrix

| Theme | Observations | Distinct sources | High/Med/Low | Capability to test | Verification question |
|---|---:|---:|---|---|---|
| Reconnect shells and wrappers break scrollback, redraw or terminal fidelity (`terminal_fidelity`) | 4 | 4 | 0/2/2 | Interactive CLI fidelity, reliable resize/cursor handling and transcript access | Do tmux, Neovim, scrollback and paste behave correctly across reconnect and resize in the pinned build? |
| Mobile continuation and approval/review need purpose-built controls (`mobile_review_ux`) | 3 | 2 | 0/2/1 | Mobile keyboard controls, message views and readable review surfaces | Can a phone user review a change, approve a prompt and type a command without losing context or fighting panes? |
| Parallel agents need session visibility, approval and failure memory (`agent_visibility_and_control`) | 2 | 2 | 0/2/0 | Conversation attention list, structured answers, groups/roles, transcript archive and handoff | Can an operator see which agent needs attention, inspect what happened and steer/approve without reading raw logs? |
| Finite hosted quotas and extra API costs push toward local/BYOK paths (`cost_and_quota`) | 2 | 2 | 1/0/1 | Free local Ollama / BYOK path; optional metered Vrooli inference with explicit accounting | Is the free local path visible and working without an account, and is metered inference clearly separated from local usage? |
| Remote coding depends on tmux/Tailscale/container glue (`remote_control_glue`) | 2 | 2 | 0/2/0 | Workspace that surfaces coding-agent conversations without extra network glue | Can a developer reach a running session from a browser with fewer moving parts than tmux + overlay/VPN, without weakening security? |
| Self-hosted browser access needs real auth, exposure and least-privilege setup (`self_host_security_setup`) | 2 | 2 | 1/0/1 | Single-operator security boundary with explicit prerequisites and safe exposure guidance | Are auth, reverse-proxy/WebSocket requirements and access boundaries documented and demonstrated without implying multi-user RBAC? |
| Sessions lost or awkward across disconnect, lid close and device switch (`session_continuity`) | 2 | 2 | 0/2/0 | Durable sessions with reconnect and transcript continuity (Aquila repo target) | Does a pinned Aquila build actually preserve the session and replay missed output after a real network drop, page refresh and device switch? |
| Past session context, mistakes and decisions are hard to find or carry forward (`context_and_archive`) | 1 | 1 | 0/0/1 | Searchable archive, selected-context export and cross-session handoff | Can useful context from an earlier session be found and carried into the next one with bounded history and clear provenance? |

## Themes and observations

### Reconnect shells and wrappers break scrollback, redraw or terminal fidelity (`terminal_fidelity`)

**Implications:** Reconnect alone is not enough; scrollback and transcript fidelity determine whether the tool is trusted. Durable transcript/archive behavior is part of the reconnect value proposition, not a secondary feature. Interactive CLI fidelity under reconnect is a verification risk; test tmux/Neovim behavior before claiming parity. A browser workspace should preserve a real terminal escape hatch rather than hiding the shell completely.

- **OBS-006** (medium confidence, public_discussion, source [S11](https://news.ycombinator.com/item?id=45054147) 2025-08-28): A user reports Mosh scrollback was wrong or truncated and fell back to tmux scrollback, which felt clunkier than local terminal scrollback; they concluded tmux alone covered reconnect recovery. *Workaround:* tmux session for scrollback and reconnect *Implication:* Reconnect alone is not enough; scrollback and transcript fidelity determine whether the tool is trusted.
- **OBS-007** (medium confidence, issue_tracker, source [S3](https://github.com/mobile-shell/mosh/issues/122) 2012-04-10): An open Mosh issue reports that scrollback buffer does not retain overflow output after a connection, so long command output can be lost from history. *Workaround:* local terminal scrollback or tmux capture *Implication:* Durable transcript/archive behavior is part of the reconnect value proposition, not a secondary feature.
- **OBS-008** (low confidence, issue_tracker, source [S4](https://github.com/mobile-shell/mosh/issues/1281) 2023-07-18): A Mosh issue reports rendering/redraw problems when switching tmux windows with Neovim over Mosh but not over SSH; the issue is closed. *Workaround:* use SSH or refresh terminal *Implication:* Interactive CLI fidelity under reconnect is a verification risk; test tmux/Neovim behavior before claiming parity.
- **OBS-017** (low confidence, public_discussion, source [S8](https://news.ycombinator.com/item?id=50609231) 2026-11-23): The same developer keeps a configured shell with tmux/zellij as an escape hatch when an agent's session goes wrong, calling it a key troubleshooting path. *Workaround:* traditional terminal shell with tmux/zellij *Implication:* A browser workspace should preserve a real terminal escape hatch rather than hiding the shell completely.

### Mobile continuation and approval/review need purpose-built controls (`mobile_review_ux`)

**Implications:** Approval/review views and a reliable terminal escape hatch should coexist; one should not replace the other. Phone/tablet pane constraints and missing terminal keys are real; session/window organization matters. Mobile review needs more than a terminal emulator: files and browser context help complete the review loop.

- **OBS-004** (medium confidence, public_discussion, source [S8](https://news.ycombinator.com/item?id=50609231) 2026-11-23): A developer says mobile remote sessions are useful when the agent can show designs before approval, while still keeping a shell/tmux escape hatch when an agent goes wrong. *Workaround:* mobile agent app plus shell/tmux fallback *Implication:* Approval/review views and a reliable terminal escape hatch should coexist; one should not replace the other.
- **OBS-005** (medium confidence, public_discussion, source [S9](https://news.ycombinator.com/item?id=49284717) 2026-08-13): A builder wanted first-class tmux integration on mobile with every session as its own window instead of panes trapped in one frame, and added an agent key bar, file viewer and browser for coding-agent review. *Workaround:* native mobile terminal app with custom windowing and input bar *Implication:* Phone/tablet pane constraints and missing terminal keys are real; session/window organization matters.
- **OBS-018** (low confidence, public_discussion, source [S9](https://news.ycombinator.com/item?id=49284717) 2026-08-13): The Multiplex builder found existing mobile terminal framing insufficient for multiple sessions and added file viewer/browser basics needed for Claude Code, Codex and code review. *Workaround:* custom native app with file viewer and browser *Implication:* Mobile review needs more than a terminal emulator: files and browser context help complete the review loop.

### Parallel agents need session visibility, approval and failure memory (`agent_visibility_and_control`)

**Implications:** Session visibility and progress/attention surfacing is a concrete need; records should be inspectable. Message/attention views should stay compact and let the operator reach sessions and context quickly.

- **OBS-013** (medium confidence, public_discussion, source [S12](https://news.ycombinator.com/item?id=50671377) 2026-11-27): A builder created a monitoring tool that watches instruction, terminal logs and file changes across coding-agent sessions because they feared agents going off-track. *Workaround:* separate monitor plus LLM trace review *Implication:* Session visibility and progress/attention surfacing is a concrete need; records should be inspectable.
- **OBS-015** (medium confidence, public_discussion, source [S14](https://news.ycombinator.com/item?id=48926009) 2026-07-15): A developer prefers minimal session views with pure session contents and as little chrome as possible, and wants to find old running sessions; reusable skills matter more than GUI bloat. *Workaround:* minimal overlay plus session list and personal skills *Implication:* Message/attention views should stay compact and let the operator reach sessions and context quickly.

### Finite hosted quotas and extra API costs push toward local/BYOK paths (`cost_and_quota`)

**Implications:** Hosted free tiers are finite; a clear free local/BYOK path matters for value comparison. Local/free or BYOK paths reduce adoption friction; optional paid inference must have explicit value.

- **OBS-011** (high confidence, official_docs, source [S2](https://docs.github.com/en/billing/concepts/product-billing/github-codespaces) accessed 2026-12-15): GitHub documents monthly included Codespaces usage (120 compute hours and 15 GB-month storage for GitHub Free; 180 hours and 20 GB-month for Pro) and says usage is blocked after quota without a payment method. *Workaround:* use included quota carefully or pay overage *Implication:* Hosted free tiers are finite; a clear free local/BYOK path matters for value comparison.
- **OBS-012** (low confidence, public_discussion, source [S6](https://news.ycombinator.com/item?id=47474174) 2026-03-22): The builder wanted remote interaction with coding-agent sessions without extra API costs beyond their existing subscription. *Workaround:* custom bridge using existing subscription and home server *Implication:* Local/free or BYOK paths reduce adoption friction; optional paid inference must have explicit value.

### Remote coding depends on tmux/Tailscale/container glue (`remote_control_glue`)

**Implications:** A no-extra-network-glue browser route is meaningful if security prerequisites stay explicit. Multi-agent work needs session organization and light wrapping, not a replacement chat interface.

- **OBS-001** (medium confidence, public_discussion, source [S5](https://news.ycombinator.com/item?id=47146212) 2026-02-25): A commenter reacting to a native remote-control feature asks whether separate tmux/Tailscale-style setup is still needed, implying the glue is a visible pain point. *Workaround:* tmux + Tailscale/overlay network to reach a terminal session *Implication:* A no-extra-network-glue browser route is meaningful if security prerequisites stay explicit.
- **OBS-014** (medium confidence, public_discussion, source [S13](https://news.ycombinator.com/item?id=45518861) 2025-10-08): A developer running multiple CLI coding agents struggled with git stashing/branch juggling and existing UIs, then built a light wrapper around terminal sessions with separate worktrees. *Workaround:* git worktrees plus custom multi-agent terminal UI *Implication:* Multi-agent work needs session organization and light wrapping, not a replacement chat interface.

### Self-hosted browser access needs real auth, exposure and least-privilege setup (`self_host_security_setup`)

**Implications:** Self-hosted browser IDEs need clear auth/exposure prerequisites; do not imply multi-user isolation. Least-privilege setup and explicit security boundaries are purchase/trust prerequisites in this audience.

- **OBS-009** (high confidence, official_docs, source [S1](https://github.com/coder/code-server/blob/main/docs/FAQ.md) accessed 2026-12-15): code-server's FAQ states it supports a single password and limits login attempts (two per minute and twelve per hour), and separately documents how to expose it safely to the internet. *Workaround:* single password, rate limits and documented exposure guidance/reverse proxy *Implication:* Self-hosted browser IDEs need clear auth/exposure prerequisites; do not imply multi-user isolation.
- **OBS-010** (low confidence, public_discussion, source [S10](https://news.ycombinator.com/item?id=47616866) 2026-04-02): A developer describes self-hosted browser dev containers as workable from a browser but says giving a tool full control of the Docker daemon is too risky for them. *Workaround:* avoid desktop container GUIs; limit daemon permissions *Implication:* Least-privilege setup and explicit security boundaries are purchase/trust prerequisites in this audience.

### Sessions lost or awkward across disconnect, lid close and device switch (`session_continuity`)

**Implications:** Persistent sessions and approvals away from the raw terminal are valued; cost sensitivity favors free/local paths. Device-switch continuity is a concrete job; mobile input beyond a tiny terminal is an open design space.

- **OBS-002** (medium confidence, public_discussion, source [S6](https://news.ycombinator.com/item?id=47474174) 2026-03-22): A builder keeps coding-agent sessions alive in tmux on a Raspberry Pi and bridges them to a chat channel so they can interact without opening a terminal or paying extra API costs. *Workaround:* tmux persistence plus a custom chat bridge and permission prompts forwarded out of band *Implication:* Persistent sessions and approvals away from the raw terminal are valued; cost sensitivity favors free/local paths.
- **OBS-003** (medium confidence, public_discussion, source [S7](https://news.ycombinator.com/item?id=48889953) 2026-07-13): A developer starts a remote tmux session on a laptop, closes the lid, and continues the same sessions from a phone while away; they are building a voice interface for that workflow. *Workaround:* remote tmux plus custom voice interface *Implication:* Device-switch continuity is a concrete job; mobile input beyond a tiny terminal is an open design space.

### Past session context, mistakes and decisions are hard to find or carry forward (`context_and_archive`)

**Implications:** Searchable archive and context carry-forward can be a practical differentiator if provenance is clear.

- **OBS-016** (low confidence, public_discussion, source [S15](https://news.ycombinator.com/item?id=46354185) 2025-12-22): A commenter observes that coding-agent value depends on remembering failed paths and prior mistakes, and wants a durable way to record/link agent sessions. *Workaround:* manually save/link session records *Implication:* Searchable archive and context carry-forward can be a practical differentiator if provenance is clear.

## Offer hypotheses

| ID | Project | Hypothesis | Evidence | Sources | Status |
|---|---|---|---|---:|---|
| H1 | O5/O15 | Lead with a same-task reconnect proof (network drop, page refresh, second device) rather than generic 'AI workspace' positioning; show exact transcript/replay behavior on a pinned build. | OBS-002, OBS-003, OBS-006, OBS-007 | 4 | `hypothesis_needs_task_comparison` |
| H2 | O5/O15 | Offer a mobile review surface paired with a real terminal escape hatch (attention list, structured answers, file viewer, approval) for users who already continue tmux/agent sessions away from the desk. | OBS-004, OBS-005, OBS-017, OBS-018 | 2 | `hypothesis_needs_pinned_build_demo` |
| H3 | O5/O15 | Make the free local/BYOK path explicit in onboarding and launch copy; do not bury it under metered inference. Separate local/free from optional paid usage. | OBS-011, OBS-012 | 2 | `hypothesis_needs_offer_desk_review` |
| H4 | O5/O15 | Provide a concise security/exposure setup checklist for single-operator self-hosting (auth, reverse proxy/WebSockets, least privilege) and never imply multi-user RBAC. | OBS-009, OBS-010 | 2 | `hypothesis_needs_exposure_checklist` |
| H5 | O5/O15 | Make session visibility and failure memory concrete: attention/needs-review state, transcript archive search, and selected-context handoff; measure whether operators can find and resume a past session faster. | OBS-013, OBS-014, OBS-015, OBS-016 | 4 | `hypothesis_needs_usability_probe` |

## What to test next

### E1 — Same-task reconnect comparison

- **Question:** Does the pinned Aquila build preserve a running terminal session and replayed output better than SSH/tmux and a free browser alternative on the same task?
- **Method:** Run one pinned task (e.g., interact with a long-running CLI) across a network drop, refresh and second device; record success, output completeness, elapsed time, prerequisites and failures.
- **Evidence needed:** screen capture or transcript, exact build hash, environment/security prerequisites
- **Status:** `proposed`

### E2 — Mobile review loop probe

- **Question:** Can a phone user review an agent change, approve a prompt and send a follow-up without losing context?
- **Method:** Five scripted review tasks on a phone with the pinned build; note missing keys, pane/scroll problems and terminal fallback needs.
- **Evidence needed:** task script, pass/fail notes, screenshots without personal data
- **Status:** `proposed`

### E3 — Security prerequisite checklist test

- **Question:** Can a single operator safely expose a self-hosted instance by following a short checklist (auth, HTTPS/reverse proxy, WebSockets, least privilege)?
- **Method:** Have an operator follow the checklist on a clean instance and record missing steps/confusions without exposing secrets.
- **Evidence needed:** checklist, fresh setup attempt receipt, removed secrets
- **Status:** `proposed`

## Source table

| ID | Platform | Date | Title | Observations |
|---|---|---|---|---:|
| S6 | Hacker News | 2026-03-22 | [Show HN: Connect a Discord channel with Claude Code agents running in tmux](https://news.ycombinator.com/item?id=47474174) | 2 |
| S8 | Hacker News | 2026-11-23 | [Discussion: coding-agent TUIs and mobile remote sessions](https://news.ycombinator.com/item?id=50609231) | 2 |
| S9 | Hacker News | 2026-08-13 | [Show HN: Multiplex — SSH/tmux terminal for Vision Pro and iPad](https://news.ycombinator.com/item?id=49284717) | 2 |
| S1 | GitHub documentation | accessed 2026-12-15 | [code-server FAQ (self-hosted VS Code in the browser)](https://github.com/coder/code-server/blob/main/docs/FAQ.md) | 1 |
| S10 | Hacker News | 2026-04-02 | [Discussion: self-hosted browser dev environments and daemon access](https://news.ycombinator.com/item?id=47616866) | 1 |
| S11 | Hacker News | 2025-08-28 | [Discussion on Mosh: scrollback and tmux workarounds](https://news.ycombinator.com/item?id=45054147) | 1 |
| S12 | Hacker News | 2026-11-27 | [Show HN: Sentinel — live monitoring for coding-agent sessions](https://news.ycombinator.com/item?id=50671377) | 1 |
| S13 | Hacker News | 2025-10-08 | [Show HN: FleetCode — UI for running multiple coding agents](https://news.ycombinator.com/item?id=45518861) | 1 |
| S14 | Hacker News | 2026-07-15 | [Discussion: minimal coding-agent session views vs bloat](https://news.ycombinator.com/item?id=48926009) | 1 |
| S15 | Hacker News | 2025-12-22 | [Discussion: remembering failed paths in coding-agent sessions](https://news.ycombinator.com/item?id=46354185) | 1 |
| S2 | GitHub Docs | accessed 2026-12-15 | [GitHub Codespaces billing — included usage and overage](https://docs.github.com/en/billing/concepts/product-billing/github-codespaces) | 1 |
| S3 | GitHub issue | 2012-04-10 | [Mosh issue #122 — mosh prevents the use of scrollback](https://github.com/mobile-shell/mosh/issues/122) | 1 |
| S4 | GitHub issue | 2023-07-18 | [Mosh issue #1281 — Mosh, tmux, nvim rendering/redrawing issues](https://github.com/mobile-shell/mosh/issues/1281) | 1 |
| S5 | Hacker News | 2026-02-25 | [Discussion: New Claude Code Feature 'Remote Control'](https://news.ycombinator.com/item?id=47146212) | 1 |
| S7 | Hacker News | 2026-07-13 | [Ask HN discussion: remote tmux sessions continued away from the laptop](https://news.ycombinator.com/item?id=48889953) | 1 |

## Boundaries

- No usernames, full comment copies, emails, login-walled pages or private messages are included.
- A public complaint is a hypothesis source, not demand, conversion or market size.
- Before using a claim publicly, re-check the linked source and the pinned product build.
- Product work and launch decisions remain with the owning line and operator; this report does not authorize outreach, spending or publication.
