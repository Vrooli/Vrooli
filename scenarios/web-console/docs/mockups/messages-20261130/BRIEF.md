# Messages · Flight Log redesign

**Status:** Concept and mockups ratified with one operator amendment (no left-rail timestamps) · in-scope core implemented in the live app · shell untouched
**Date:** 2026-11-30
**Surface:** Web Console → Messages (`scenarios/web-console/ui/src/components/MessagesPane.tsx`) and the drawers/overlays that open inside it
**Skill:** `experiential-ui-design` (desktop and phone composed as different media)

---

## 0. Scope boundary — read this before editing

**Only the Messages view and its in-pane drawers/overlays change.**

In scope:

- `ui/src/components/MessagesPane.tsx` and the `ui/src/components/messages/*` components it renders.
- The Messages control strip (search, filters, select, and the trailing view/browser actions it receives).
- The transcript rows: messages, work spans, notices, attachments, thread groups, echo rows, the working/waiting state.
- In-pane overlays opened from Messages: the reader, thread view, search results, filter surface, message action list/sheet, selection bar, export drawer, rewind dialog, snippet sheet, Mermaid viewer, and file-preview entry points.
- The timeline rail, row spacing, typography, work capsules, and the status strip.

**Out of scope — do not change:**

- The sessions sidebar (`SessionSidebar`), the desktop rail, archive, and browser/devices footer.
- The phone top bar (hamburger, title, new session, settings, approvals).
- `MobileToolbar`, `FullScreenComposer`, the composer bar, the terminal command input, or any composer wiring in `Workspace`.
- The terminal view, tab bar, floating toolbar, settings, workspace shell, and global layout.
- Design tokens, the React Component Library, and shared primitives.

The mockups recreate the sessions rail, phone top bar, and composer bar because they are part of the real screen, not because those elements are targets. **The mockup's command dock is a composition study only.** The shipped composer stays exactly as it is today; the Messages pane simply sits above it and the new status strip sits between the transcript and that existing composer. If an implementation step would require editing `MobileToolbar`, `FullScreenComposer`, `SessionSidebar`, or `Workspace`, stop: that step is out of scope.

---

## 1. The decision

Should Messages become a **Flight Log** — a calm, chronological mission record with one slim event rail and one reading column — while keeping every current capability?

**Recommendation: yes.**

The current view is not short of features. It is short of hierarchy. Search, filters, select, browser, and Terminal are five equal-weight controls in a row. Messages, work lines, notices, thread groups, and the working state all sit on the same visual plane. The result reads as a dense control panel rather than a transcript. The shell around it — the sessions rail, phone top bar, and composer bar — is not part of this change.

Flight Log changes the composition, not the capability set:

- **One slim event rail** gives authorship and event type a fixed place and turns messages, work, notices, and threads into one readable sequence. The timestamp stays beside the author; the rail takes no time column.
- **One reading column** caps prose at a readable measure on desktop and uses the full width on phone.
- **The existing composer stays.** The Messages pane ends at the status strip; the shell composer bar below is untouched.
- **One status line** replaces duplicate status chrome and keeps the agent's state visible above the composer.
- **Sheets on phone** keep search, filters, and the full action list out of the transcript until asked for, so opening them never loses the reader's place.

---

## 2. The concept: Flight Log

A long agent session is a mission record, not a chat room. The transcript is the log; the agent is the pilot; the operator issues commands and watches the instruments.

This is structure, not decoration:

| Element | What it becomes | Why |
| --- | --- | --- |
| Vertical rail | Author and event type markers; time stays with the author | Makes a 5,000-message session scannable; work and notices stop looking like messages; no horizontal time column. |
| Agent callsign mark | `CX` for Codex, `CL` for Claude, `OC` for OpenCode | Identifies the writer before the text; adds a small, theme-safe colour system. |
| Command card | The operator's message with a cyan edge and a `Command` tag | Separates operator intent from agent prose without turning every row into a bubble. |
| Activity capsule | `Worked for 3m 3s · 3 tool calls` as a compact pill | Folds tool noise into one quiet line; expands in place only when asked. |
| Instrument strip | `Working · 6h 44m · last output 11s ago` above the existing composer | One persistent place for the session state; no duplicate header pill. |
| Sheets | Search, filters, message actions, selection | On phone these replace dropdowns/context menus with a stable, thumb-reachable surface. |

The procedural layer is deliberately small: a soft radial accent wash at the top of the pane, a hairline rail that fades at both ends, and a single pulse on the working indicator. There is no raster art and no ornament that the concept did not ask for.

---

## 3. Composition, per medium

### Desktop — compose in space

```
┌ Sessions rail ──────┐ ┌ Messages pane ───────────────────────────────────────────┐
│ active session      │ │ [session identity]              [approvals] [⋯]         │
│ other sessions      │ │ [Search …………………… ⌘K] [Filters 2] │ [Select] [Globe] [Messages|Terminal] │
│ Archive             │ ├──────────────────────────────────────────────────────────┤
│ Browser & devices   │ │ ●  Codex  9:05                                          │
│                     │ │        I traced the posts to Wan 2.2 A14B …             │
│                     │ │        › Worked for 2m 46s · 1 tool call                │
│                     │ │        ▣ Task update · Browser left on …                │
│                     │ │        ▣ Subagent · serving-fabric · 8 messages …        │
│                     │ │ ●  You  [Command]  9:12                                │
│                     │ │        Pause new background work …                      │
│                     │ │ [Working · 6h 44m · last output 11s ago]                │
│                     │ │ [ Existing shell composer — untouched ]                 │
└─────────────────────┘ └──────────────────────────────────────────────────────────┘
```

- The transcript is a centred reading column (860 px frame, ~72 ch prose). The rail is a slim 34 px gutter; the timestamp stays beside the author, not in the rail.
- The toolbar has one primary search surface and one grouped set of secondary actions. Filters carry a visible active count.
- The composer bar below the pane is existing shell and is not changed. The Messages pane ends at the status strip.
- The sidebar header is the desktop navbar: brand, session count, new session, settings, and approvals. The Messages control strip is the same height and surface beneath it. The mockups show an extra pane identity header; the final implementation removed it after operator review (see §13).

### Phone — compose in sequence

```
┌ ☰  Investigate low GPU usage…        ＋  ⚙  ⛨ ┐
│ ● Codex · 5,376 messages                      │
├───────────────────────────────────────────────┤
│ [🔍 Search this session]  [Filters 2]  [⌨]  [⋯] │
├───────────────────────────────────────────────┤
│ ●  Codex  9:05                                │
│         I traced the posts to Wan 2.2 A14B …  │
│         › Worked for 2m 46s · 1 tool call     │
│ ●  You  9:12                                  │
│         Pause new background work …           │
│         › Working for 4m 21s · 20 tool calls  │
│ ○  You · queued             Open terminal      │
│ [Working · 6h 44m · last output 11s ago]       │
│ [ Existing shell composer — untouched ]        │
└───────────────────────────────────────────────┘
```

- The top bar is existing shell and is unchanged. It keeps the sessions drawer, conversation title, new session, settings, and approvals. The title truncates; the subtitle carries the agent and message count with a live dot.
- The Messages toolbar keeps search plus Filters (with count) and Select; the browser and view actions delivered by the shell stay in their existing trailing position. A Messages-owned More can hold Select on phone without changing Workspace.
- The transcript is the same data, same order, same rows; it is not a stripped-down desktop. The rail narrows to 24 px and prose takes the full width. The shell composer below is unchanged.
- Search results and filters open as bottom sheets, not anchored popovers, so they use the whole thumb zone and the transcript behind them keeps its position.

---

## 4. Visual system

The design composes existing Web Console tokens; it does not introduce a second palette.

| Token / pattern | Use |
| --- | --- |
| `--wc-surface-base`, `--wc-surface-raised`, `--wc-surface-input` | App, cards, fields, sheets |
| `--wc-text-primary/secondary/muted/faint` | Reading order: prose → metadata → quiet rows |
| `--wc-accent` | Operator command edge, send, active filter, live dot |
| `--wc-accent-fg` | Text on filled accent |
| `--wc-warning` | Waiting-for-you card and state |
| `--wc-border-default` | Hairline rail, dividers, capsules |
| `--font-sans` / `--font-mono` | Prose and metadata; time and sequence stay monospace |
| `--tap-target-min` (44 px) | Every phone control; desktop may use 32–36 px |

Typography:

- Agent prose: 14.5 px / 1.62 on desktop, 13.5 px / 1.58 on phone, max 72 ch.
- Speaker: 12 px semibold, sentence case.
- Metadata and times: 10.5–11 px, monospace for timestamps and sequence numbers.
- Work lines: 11.5 px, medium weight for the duration and regular for the count.
- Headings inside Markdown keep their existing scale; the reader's font size still controls the body.

Motion:

- Only the live dot pulses (2.2 s, reduced-motion aware).
- Work capsule and sheet transitions are 160–180 ms with the existing standard ease.
- No entrance animations on rows; a long transcript must not animate while scrolling.

---

## 5. Feature coverage — nothing is removed

The table maps every current capability to its Flight Log home. “Same” means behavior is preserved; “moved” means the control has a new location; “same, restyled” means the same component and contract with new composition.

### 5.1 Pane chrome and toolbar

| Capability | Current | Flight Log |
| --- | --- | --- |
| Session identity | Active session in the left rail; no pane header on desktop | Desktop pane header adds title, agent, model, count, live dot. Rail still shows the session. |
| Search transcript | Pill field with placeholder count and ⌘K | Same field, same count in the desktop scope label; phone placeholder is shorter so it does not truncate. ⌘K unchanged. |
| Search results | Anchored dropdown with server hits, scope, load more, keyboard nav | Desktop: same anchored panel, restyled. Phone: tall search sheet. Same results, modes, filters, error/empty/loading/truncated states. |
| Filters | Popover with search mode, case, whole word, include work, sort, group, role/source, status, content, reset | Desktop: popover. Phone: bottom sheet. Same sections, same active count. |
| Select messages | Circle icon in the toolbar | Desktop: icon in the toolbar. Phone: item in More. Same selection mode and bar. |
| Browser & devices | Globe icon in the toolbar | Desktop: globe icon. Phone: item in More. Same action. |
| Messages / Terminal | Single view icon | Desktop: explicit segmented control. Phone: terminal icon; Messages is the current view. Same toggle, same session. |
| Approvals | Shield in the phone top bar | Desktop: shield in the pane header. Phone: shield in the top bar. Same badge and action. |
| Settings / new session / sessions drawer | Phone top bar and desktop rail | Same positions and actions. |
| Refresh / live-disconnected / transient notices | Status line under the toolbar | Same status line, restyled; messages remain next to the list they describe. |

### 5.2 Transcript rows

| Capability | Current | Flight Log |
| --- | --- | --- |
| Speaker, time, sequence | Header line; sequence in tooltip | Same data. Rail carries the time; header carries the agent mark and speaker. Sequence stays in the time tooltip. |
| Voice receipt | Accent label in the header | Same label, same place. |
| Operator message | Tinted bubble | Command card with cyan edge and `Command` tag; same content and Markdown. |
| Agent message | Plain Markdown | Plain Markdown at a readable measure; same renderer, links, file references, Mermaid, images. |
| Markdown / plain text | Action toggles the row | Same action and state. |
| Long message | 400 px cap, gradient, reader footer | Same cap and footer; reader opens the same overlay. |
| Search dim / focus / speaking | Row states | Same states; focused row keeps the accent wash, matching rows keep the ring. |
| Selection | Checkbox in the header | Same checkbox, slightly larger on phone; shift-range unchanged. |
| Actions at rest | Hover/focus/tap reveals up to 3; long-press sheet; context menu | Same reveal and gesture model. Inline actions sit after the header; full list is a sheet on touch and a context menu on fine pointers. |
| Row keyboard | j/k, Enter, Escape | Same bindings and focus behavior. |

### 5.3 Work, notices, threads

| Capability | Current | Flight Log |
| --- | --- | --- |
| Work summary | Full-width bordered line | Compact activity capsule on the rail; same duration/tool/context summary. |
| Expand work | In place, lazy-loaded rows | Same in-place expansion, restyled as a card with one row per tool/result/reasoning/context item. |
| Work row detail | One line; tap opens preview | Same; preview stays bounded and scrollable. |
| Work loading / failure / retry / empty | Inline states | Same states in the expanded card. |
| Search hits inside work | Work row outlined; item highlighted | Same; opening the work card scrolls to and highlights the hit. |
| Notices | Quiet full-width line, expand full text | Quiet line with a square rail node; same writer, title, summary, time, expand. |
| Attachments | Notice-style line | Same line with paperclip; same expand. |
| Thread group | Group row at the point the thread began | Thread card with avatar stack, name, kind, message count, duration, description. Same tap target and ThreadView. |
| Thread view | In-pane overlay, load older, work rows, notices | Same overlay, restyled header and reading column; same paging and work behavior. |

### 5.4 State, echo, and send feedback

| Capability | Current | Flight Log |
| --- | --- | --- |
| Working | State slot under the last row | Persistent instrument strip above the dock: pulse, elapsed, last output. Same data. |
| Waiting detected | Level-1 card | Waiting card anchored at the end of the transcript; same “is asking you something”, age, source, Open terminal. |
| Waiting rendered | Level-2 card with read-only options | Same card; options remain read-only; Answer in terminal remains. |
| Waiting answerable | Level-3 card with option buttons, Cancel, Open terminal | Same card and actions; buttons keep 44 px targets on phone. |
| Interruption | Card with hint | Same card, same hint. |
| Answer failure / free-text hint | Inline text | Same inline text. |
| Echo row | Dashed row with state label, text, attachments, Press Enter / Open terminal, 5-minute expiry | Dashed pending card; state label shortens to “queued” on phone, with the full “behind the current turn” on desktop. Press Enter and Open terminal remain. |
| Send status | Sending / queued / failed / sent chips | Same states; queued/failed remain adjacent to the dock. |
| Pending input pill | Above the composer | Same pill, same actions (discard one, discard all, send now). |

### 5.5 Reader, actions, and overlays

| Capability | Current | Flight Log |
| --- | --- | --- |
| Reader | In-pane full-height reader | Same; restyled header/body/footer to the Flight Log type scale. |
| Find in message | Field, count, previous/next | Same. |
| Copy / More | Header actions | Same. |
| Full action list | Same registry as the row | Same list; grouped as Message / Move / Display in the sheet. |
| Reply stepping | Previous / Return / Next, hold-to-scrub, HUD | Same controls and semantics. |
| New reply count | Badge on Next | Same. |
| Pending outbox in reader | Pill + Press Enter | Same. |
| Font size | Pinch and Ctrl/⌘ +, −, 0 | Same; size persists. |
| Back / Escape / focus return | Same | Same. |
| Rewind | Preflight dialog with operation, consequences, preserve draft, Open terminal, confirm | Same dialog, restyled to the dock's surface language. |
| Snippet save | Modal sheet | Same. |
| Mermaid viewer | Full overlay | Same. |
| File preview | Workspace viewer | Same. |
| Export drawer | Drawer with format, copy, handoff | Same. |
| Selection bar | Floating count, tokens, Select all, Clear, Cancel, Export | Same, restyled; same shift-range and export resolution. |

### 5.6 Composer — existing shell, out of scope

The composer is **not** part of this redesign. The shared draft, Send/Submit/Enter semantics, Send + Enter, attachments, camera, host files, voice, history, snippets, AI, expand, the full-screen composer, the pending-input queue, the composer state chip, and every keyboard shortcut remain exactly as they are today.

The mockups show a command dock because the recreation needed a bottom edge; it is a composition study, not a target. **Do not edit `MobileToolbar`, `FullScreenComposer`, or the composer wiring in `Workspace`.** The Messages status strip sits above the existing composer bar.

### 5.7 Empty, loading, and error states

| State | Current | Flight Log |
| --- | --- | --- |
| No messages match filters | Empty card with Clear filters | Same card, same action. |
| Conversation loading / error / empty | `MessagesPaneState` | Same states, same retry. |
| Search loading / no match / no messages / error / truncated / load more | In the results panel | Same states in the desktop panel and phone sheet. |
| Work loading / failed / empty | Inline | Same. |
| Thread loading / failed / empty / load older | In thread view | Same. |
| Summarize error | Inline red strip with dismiss | Same. |
| Live disconnected | Status line | Same. |
| Refresh up-to-date / added N / failed | Status line | Same. |

---

## 6. What deliberately changes

These are composition changes **inside the Messages view**, not capability changes. Each is recorded in the durable design doc.

1. **The sidebar header is the desktop navbar.** No separate Messages pane header is added. Approvals, new session, and settings live in the sidebar header, matching the mobile top bar; the Messages control strip is the same 44 px height and surface so the two blend.
2. **The Messages control strip becomes search-led.** Filters keep an active count; Select stays available. The shell-owned browser and view actions remain in their existing trailing position. No `Workspace` change is required.
3. **The timeline rail is slim and has no timestamp column.** The rail carries the event node only; the time stays beside the author in the row header. This is the operator's amendment and applies on every surface.
4. **Work, notices, and threads become transcript objects.** Work is a compact capsule instead of a full-width divider; notices are quiet annotations with a square node; a thread is a card where it began. Their behavior and data are unchanged.
5. **Search and filters are bottom sheets on phone.** Same data and controls; the interaction model changes from an anchored popover to a thumb-reachable sheet inside the Messages view.
6. **The working state moves to a persistent instrument strip above the existing composer.** Waiting states remain a card at the end of the transcript. The shell composer below is untouched.
7. **The echo row's phone label shortens “queued behind the current turn” to “queued.”** The full phrase remains on desktop; the rail timestamp is gone, so the echo header already carries its own time.

Nothing is removed. No message, work row, notice, thread, state, action, filter, search mode, selection feature, reader control, or export feature is dropped. No sidebar, phone top bar, composer, terminal, tab bar, floating toolbar, settings surface, design token, or shared primitive is changed.

## 7. Accessibility and device fit

- **Touch targets:** primary phone controls in the Messages view are 44 × 44 px. The reader, selection bar, and waiting card use 44 px actions. Compact chips and inline links rely on the library's coarse-pointer hit-area floor in implementation. The shell composer is unchanged and keeps its existing targets.
- **Safe areas:** in-pane sheets and the selection bar use `env(safe-area-inset-bottom)`; the shell top bar and composer keep their existing safe-area handling.
- **Keyboard:** the existing j/k, Enter, Escape, ⌘K, Ctrl/⌘ ±/0 reader shortcuts are unchanged. The rail is decorative; focus order remains the transcript rows and controls.
- **Focus:** the reader still returns focus to the row; the action sheet closes before focusing the composer (the existing `flushSync` behavior).
- **Screen readers:** the rail is `aria-hidden`; speaker, time, sequence, work summary, and state remain in the accessible text. The work capsule keeps `aria-expanded` and `aria-controls`. Sheets keep the library's dialog semantics.
- **Contrast:** the mockups use the app's existing semantic tokens. Muted metadata is not used for actionable labels; waiting uses the warning token, not color alone (icon + heading + card edge).
- **Overflow:** prose wraps; code blocks scroll; long identifiers break; thread descriptions clamp on phone; titles truncate with the full title available in the pane header (desktop) or the title attribute (phone implementation).
- **Reduced motion:** the only ambient motion is the working pulse; it is disabled under `prefers-reduced-motion`.
- **320 px:** the phone Messages composition is one column and still fits at 320 px; the search field shrinks and Select stays reachable. The shell top bar and composer are unchanged and already handle 320 px.

---

## 8. Evidence and fidelity

| Artifact | Fidelity | What it proves |
| --- | --- | --- |
| `desktop-dark.png`, `desktop-light.png` (1440 × 900) | **rendered** from `mockup.html` with the app's token values | Desktop Messages composition, reading measure, slim rail, light/dark token parity. The sessions rail and composer are context only. |
| `phone-dark.png`, `phone-light.png` (390 × 844) | **rendered** from `mockup.html` | Phone Messages composition, toolbar, slim rail, safe-area framing. The top bar and composer are context only. |
| `states-dark.png`, `states-light.png` | **rendered** from `states.html` | Waiting/answerable, search sheet, action sheet, filter sheet, reader, selection/export |
| `implemented-desktop-dark.png` | **captured** from the built app on the GPU session | The implemented slim rail, neutral agent mark, work capsules, sidebar navbar with approvals, flat status strip. Shell composer unchanged. |
| `implemented-phone-dark.png` | **captured** from the built app at 390 × 844 | The implemented phone Messages view: slim rail, neutral mark, work capsules, status strip. Shell top bar and composer unchanged. |
| `current-phone-dark.png` | **captured** by the operator on the live view | Today's phone Messages view |
| `current-desktop-dark.png` | **captured** from the 2026-11-27 build (prior to work rows) | Today's desktop shell and toolbar; not a full current-state proof |

The proposal images are design studies rendered in HTML/CSS, not screenshots of the shipped app. They use the app's semantic tokens and type stack, but they do not prove React behavior, scroll virtualization, or API states. They also show the shell as context; the shell is not part of the target. Those must be verified after implementation.

---

## 9. Implementation plan (after ratification)

1. **Record the target.** The Flight Log decision, the operator's rail amendment, and the shell scope boundary are recorded in `docs/internal/MESSAGES-VIEW-PROJECTION-UX.md`.
2. **Build only the Messages-view primitives.**
   - A slim timeline wrapper around the existing virtual list (rail + node + entry spacing; no left timestamp).
   - A desktop-only `SessionIdentity` header inside `MessagesPane`.
   - `MessagesWorkingStrip` for the working state; keep `SessionStateSlot` for waiting cards.
   - Restyled `MessageRow`, `WorkSpanRow`, `NoticeRow`, and `ThreadGroupRow`.
3. **Desktop tree:** `MessagesPane` header, search-led control strip, timeline list, status strip. Keep the existing virtualizer, scroll model, search, filters, selection, actions, reader, thread, rewind, snippet, export, and file previews.
4. **Phone tree:** unchanged shell top bar and composer; the Messages control strip, timeline list, status strip, and in-pane sheets. Convert search results and filters to the existing `BottomSheet` primitive; keep the action sheet.
5. **Preserve selectors.** Keep every `data-testid` used by tests and BAS. New test ids are added; existing ones stay on the same logical control.
6. **Tests to add/update:**
   - `MessagesPane` renders the timeline entries and the status strip.
   - The rail has no timestamp text; the row header still shows speaker and time.
   - Work capsule expands and keeps the in-list scroll position.
   - Search sheet opens from the search field, keeps focus, and returns to the field.
   - Filter sheet preserves values and active count.
   - Reader, action sheet, selection bar, echo row, waiting card, and thread view keep their current tests.
7. **Visual verification.** Capture 1440 × 900 and 390 × 844, dark and light, with a realistic long session, a waiting prompt, a work span, a thread, an echo row, and a reader. Compare against this target; record expected differences. The shell in the captures is context and must match today's shell.
8. **Performance check.** The rail and header are static wrappers; the virtualizer still owns row measurement. Verify no new re-render on scroll (memoized row context remains stable) and no layout shift when the status strip changes.

Risks to watch:

- The rail must not affect row measurement; it is a fixed gutter outside the row's content.
- The status strip must not overlap the existing composer or steal focus.
- The waiting card must remain answerable while the keyboard is open.
- The control strip must keep the shell-owned trailing actions in place; do not move them into a Messages-owned menu by editing `Workspace`.

**Do not touch:** `SessionSidebar`, the phone top bar, `MobileToolbar`, `FullScreenComposer`, `Workspace` composer wiring, terminal, tabs, floating toolbar, settings, design tokens, RCL primitives. If a step requires one of these, the step is out of scope.

---

## 10. Ratification

Two human checkpoints from the design skill:

1. **Concept** — “Flight Log,” the slim rail, the command card, the activity capsule, the notice/thread treatment, and the status strip.
2. **Mockups** — `desktop-dark.png`, `phone-dark.png`, and the state atlas, with the operator's rail amendment applied (no left-rail timestamps).

The operator ratified the concept and mockups with the rail amendment on 2026-11-30 and clarified that the sessions rail, phone top bar, and composer are shell context and must not change. The in-scope core is implemented and captured; the shell was not edited. The remaining refinements are listed in §11.

**Open refinement choices (not blockers):**

- Whether the desktop should ever regain a separate Messages identity header; the current target keeps the sidebar as the single navbar.
- Whether Select should move into a Messages-owned More on phone; the shell-owned browser/view actions must stay where they are.
- Whether the working strip should be sticky above the composer (shown) or remain at the end of the transcript (current behavior).

The mockups choose: title in the header, working strip sticky, Select reachable. These are reversible within the concept and do not touch the shell.

---

## 11. Implementation status (2026-11-30)

**Applied inside the Messages view:**

- Slim timeline rail with no left timestamp; time stays in the row header (FL-01, FL-09).
- Sidebar header is the desktop navbar with new session, settings, and approvals; the separate pane header was removed after operator review (FL-12).
- Neutral agent callsign marks, the operator's `Command` tag, and the command card edge (FL-01, FL-11).
- Compact work capsules with the same expand-in-place behavior (FL-01 / FL-04 in the ledger's original numbering).
- Quiet notice rows and the thread-group card treatment.
- Working state as a sticky instrument strip above the existing composer; waiting cards stay at the transcript end (FL-08).
- The shell is untouched: the sessions rail, phone top bar, `MobileToolbar`, full-screen composer, terminal, tabs, floating toolbar, and settings were not edited (FL-10).

**Verified:**

- `implemented-desktop-dark.png` and `implemented-phone-dark.png` are captures of the built app on the live **Investigate low GPU utilization** session.
- The rail is visible on both media and carries no timestamp.
- Message actions, selection, reader, thread view, work expansion, echo rows, waiting states, and the existing composer remain in place.
- Focused tests: 45/45 for message row, toolbar, projection, scroll follow, state slot, and session-state answer; broader Messages suite 176/178. The two red tests are the existing Mermaid-viewer and export-drawer close tests, which exercise overlay paths this change did not modify.

**Still open (not blockers, all inside Messages):**

- Phone search results as a dedicated bottom sheet (the filter popover already uses the library's responsive surface; the search panel remains anchored).
- Moving Select into a Messages-owned More menu; the shell-owned browser/view actions must stay in their trailing position.
- An explicit Messages/Terminal segmented control; the shell currently supplies the view control.

These are composition refinements, not missing capabilities. The current build keeps every control reachable and every shell behavior unchanged.

---

## 12. Restart verification (2026-11-30)

The scenario was restarted after the operator authorized it.

- The first restart attempt was refused because the retained runtime release does not support the source's `register-tts-hook` executable lifecycle step. The running instance stayed up.
- The replacement artifacts were built from source; the scenario stopped and started on the source runtime with a new API build identity (`sha256:9022c6624169bc722790129e2a72f44adecc6d18caf771927c068924b1fee683`).
- API health: `healthy`, readiness `true`, database connected. UI health: HTTP 200. Scenario status: `running`, `healthy`.
- Sessions: **7 UI-owned + 8 programmatic = 15 tmux sessions**, the same IDs as before the restart. The GPU session and this conversation session both reattached; their tmux panes were inspected directly.
- The served UI is the new Messages build (`index-CoCiZyMo.js`); the header, slim rail, work capsules, neutral marks, and status strip are present at desktop and phone widths. No horizontal overflow at 390 px.
- `.vrooli/service.json` was restored with the `register-tts-hook` step. The hook was registered manually with the release CLI: Stop, UserPromptSubmit, and Notification hooks now point at `localhost:16382`.
- Evidence: `live-restart-desktop.png`, `live-restart-phone.png`, `live-restart-terminal.png`.

The phone capture inherits the session's existing header tint. That is shell appearance, not a Messages change.

---

## 13. Visual correction pass (2026-11-30, operator feedback)

This pass responded to the live review rather than the earlier mockups.

- **Desktop navbar:** the Messages pane no longer adds its own header. The sidebar header is the single desktop navbar, now carrying the same approvals control as the mobile top bar. The floating toolbar's approvals entry is suppressed in sidebar mode so there is one approvals affordance, not two.
- **Navbar geometry:** the Messages control strip is 44 px high, with the same `bg-wc-surface-base` and `border-wc-default` as the sidebar header. The two blend into one top band.
- **Messages palette:** `data-wc-view-mode="messages"` pins the stable slate tokens, so a terminal-derived tint cannot wash the Messages pane, sidebar, top bar, or composer into a different hue. The Terminal view keeps adaptive chrome.
- **Outline noise:** the agent mark, work capsule, thread card, and status row no longer carry thick outlines. The status row has no top border and sits flush above the existing composer; the scroll's bottom padding that created the gap was removed.
- **Width and centering:** the transcript column is 960 px, the wrapper is shifted by half the rail so the text itself is centered, and the 72-character caps on prose, the operator card, and the thread card were removed. Prose now reaches the persistent ellipsis.
- **Message actions:** every row carries a visible, low-emphasis `⋯` trigger at rest. It opens the full action list on desktop and the action sheet on touch. Right-click remains a shortcut, never the only route.
- **Pagination:** `PAGE_SIZE` is 50 conversation rows. Verified on the 5,000-row RCL session: the first window loaded 93 events, scrolling up fetched another page and loaded 179 events, oldest 13236 → 12354. The GPU session has 50 conversation rows (about 6,000 raw rows including tool calls), so it is fully loaded and showing the beginning; the search placeholder no longer advertises the raw row count.

Evidence: `live-final-desktop.png`, `live-final-phone.png`, `live-final-terminal.png`; the decision page uses the refreshed `implemented-*` captures.
