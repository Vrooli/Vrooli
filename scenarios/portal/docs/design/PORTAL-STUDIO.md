# Portal Studio — selected design and implementation handoff

**Status:** Selected 2026-11-21. The repaired Studio Home/Chat/Apps frontend has a served responsive matrix, keyboard path and reduced-motion receipt. Vite preview evidence covers frontend behavior only; API/lifecycle and full owner-control acceptance are tracked separately. See [the latest Studio shell evidence](../evidence/completion/2026-11-22-studio-shell-repair-4/README.md), [prior route/search receipt](../evidence/completion/2026-11-21-studio-shell-repair-2/README.md), and [owner checkpoint](owners/studio-shell.md).
**Prototype:** [portal-redesign.html](../mockups/portal-redesign.html) (self-contained HTML; selected direction)
**Alternate:** [portal-redesign-editorial.html](../mockups/portal-redesign-editorial.html) (retained, not selected)
**Operator evidence:** `/home/matthalloran8/.vrooli/research/topics/experience-engineering/operator-experiments/portal-redesign-20261121/`

![Studio home](../mockups/assets/studio/studio-home.png)

This document is the implementation handoff for the selected **Studio** direction. It records the visual system, the screen and interaction model, and the parts of the prototype that must become real product behavior. The prototype is a design source, not a production implementation.

## Intent

Portal is a chat-first front door to every Vrooli scenario. In Studio:

- Home sells the premise — **“Every app. One conversation.”** — and makes starting a chat the primary action.
- Chat is a calm working thread where an app can live inline as a live preview.
- Apps is a visual library of scenarios, each with a live preview.
- Opening an app gives it the whole stage: its own UI in an isolated iframe, with Portal’s controls around it. Fullscreen strips Portal away and leaves a floating developer toolbar.
- Apps can be pinned as tabs and added to a conversation. Live and shadow instances are a first-class switch where a shadow exists.

The redesign is operator-selected. The editorial direction remains available at the alternate path; do not merge the two visual systems.

## Screen map

| Surface | Purpose | Prototype anchor |
|---|---|---|
| **Home** | Statement, composer, prompt starters, recent conversations, three featured apps with live previews, floating app-window collage | `#view` route `home` |
| **Chat** | Thread, streaming reply, inline live app preview, composer, mode/model menus, new-chat empty state | `#view` route `chat` |
| **Apps** | Full-width featured app, five live-preview cards, search, pin state | `#view` route `apps` |
| **App viewer** | Isolated app stage, app bar, Live/Shadow, URL/direct, inspect, logs, report, more, maximize | `#view` route `app` |
| **Fullscreen viewer** | App edge-to-edge with a draggable floating control bar; Escape exits | `body.app-full` |
| **Settings** | Appearance, accents, connections and reduced motion. The selected prototype's reset button is not carried into production because conversation history and app pins are owned by their respective Portal services and require an explicit owner-scoped deletion flow. | `#panel` |
| **Report** | Severity, title, description, screenshot, console logs, element capture, environment | `#panel` |
| **Inspector** | Selected element tag, size, font, colors, selector, add-to-report | `#inspector` |
| **Logs** | Dark in-stage log drawer for the selected app and variant | `#logdrawer` |

## Visual system

### Type

- **Manrope** for the product (400/500/600/700/800), embedded for the prototype.
- **Geist Mono** only for URLs, logs and tightly technical metadata.
- Home display: `clamp(46px, 4.8vw, 68px)`, weight 800, tracking `-0.06em`, line-height ~0.99.
- Mobile display: `clamp(38px, 10.2vw, 44px)`; allow the gradient line to wrap on very narrow screens.
- Body: 15.5px / 1.6; chat 15.2px / 1.7; labels 9–10px uppercase, weight 800, tracking `.13em`.

### Color

| Token | Light | Dark |
|---|---|---|
| Canvas | `#F6F1EA` | `#141110` |
| Surface | `#FFFFFF` | `#1D1815` |
| Surface 2 | `#F1EAE1` | `#272019` |
| Ink | `#1A1714` | `#F8F1E8` |
| Ink 2 | `#5E564E` | `#B5A99D` |
| Muted | `#8A8177` | `#8F8378` |
| Line | `rgba(26,23,20,.08)` | `rgba(255,255,255,.08)` |
| Line 2 | `rgba(26,23,20,.14)` | `rgba(255,255,255,.14)` |
| Accent (default) | `#EF5B3F` (coral) | `#FF8A6B` |
| Success | `#2F8B65` | `#59C795` |

Accent options: **coral** `#EF5B3F`, **lilac** `#7B68D9`, **mint** `#1F7A58`, **ink** `#1A1714`. The accent drives send/focus/selection/pin/live actions; the brand gradient and app covers do not change with it.

The light canvas carries a fixed ambient wash:

```css
radial-gradient(70% 52% at 10% -8%, rgba(255,177,153,.52), transparent 64%),
radial-gradient(52% 44% at 94% 0%, rgba(199,181,255,.42), transparent 68%),
radial-gradient(50% 45% at 62% 46%, rgba(189,232,206,.24), transparent 72%)
```

Dark uses the same geometry at low-alpha ember/plum/forest values. Keep the wash subtle enough that text contrast is unaffected.

### App covers

| App | Cover | App accent |
|---|---|---|
| Notification Hub | `#FFC3AE` | `#B65B3A` |
| Agent Manager | `#BFE8CF` | `#2E7D5B` |
| Research | `#D4C8FF` | `#5B55C9` |
| Web Console | `#BFD9F2` | `#2E6F81` |
| Search Hub | `#F3DFA4` | `#A66A2E` |
| Calendar | `#F2C0CB` | `#5B6472` |

### Shape, depth, layout

- Cards: 26–28px radius. Inner preview windows: 18–20px. Pills/buttons: 999px. App viewer stage: 24px.
- Shadows: soft and warm; `0 18px 50px -28px rgba(26,23,20,.28)` for cards, `0 40px 90px -40px rgba(26,23,20,.38)` for floating surfaces.
- Sidebar: 264px column; floating card inset 12px with 26px radius, 68% surface opacity, 24px backdrop blur.
- Page content: max 1240px, 40px side padding.
- Home hero: 1.13fr / .87fr grid above 1180px; collage hidden below.
- Mobile: 18px page padding, translucent glass header buttons, dark 22px pill dock, safe-area top/bottom.

## Components and suggested UI slots

| Component | Suggested location | Notes |
|---|---|---|
| Studio shell | `ui/src/layout/AppShell` / `Sidebar` / `TopBar` | Floating sidebar, transparent top bar, page background wash |
| Mobile dock | `ui/src/layout/BottomNav` | Dark pill; active item coral; includes pinned app shortcut |
| Home | `ui/src/pages/HomePage` | Hero statement, composer, prompt chips, chat cards, app tiles, window collage |
| Chat | `ui/src/features/chat` | Thread, live widget, composer, history/settings entry points |
| Apps gallery | `ui/src/features/surfaces/ApplicationLibrary` | Featured card + live-preview cards, search, categories |
| App viewer | `ui/src/features/surfaces/AppViewer` | Isolated iframe stage, app bar, fullscreen toolbar |
| Inline widget | `ui/src/features/chat/AppWidget` | Live preview, Expand, Open, Pin |
| Panels | `ui/src/features/settings`, `features/report`, `features/inspector` | Right sheet on desktop, bottom sheet on mobile |
| Tokens | `ui/src/theme` | Port the Studio tokens; do not mix with the editorial tokens |

The existing slot taxonomy in [UI-ARCHITECTURE.md](../concepts/UI-ARCHITECTURE.md) still applies. Studio changes the navigation and adds a full app-viewer surface, so reconcile the route table, experience pages and architecture before landing.

## App viewer contract

This is the core new behavior. It must not become another collection of bespoke per-app panels.

- **Real app surface.** Load the owner scenario’s UI in an iframe. Do not recreate its content in Portal.
- **Isolation.** Follow the existing Portal interactive-surface obligation (PRD `OT-P0-007`) and App Monitor’s bridge contract: authenticated origin and session binding, bounded messages, navigation policy, no native privileges, and conversation state retained on failure. The prototype’s same-origin `srcdoc` simulation is not the production security model.
- **Identity and URLs.** Resolve live and `@shadow` targets through scenario discovery. Do not hardcode the prototype’s sample ports. Show the resolved URL and variant.
- **Live / Shadow.** Render the switch only when a shadow instance is available. Changing it must update the URL, app content, badges and any report context. Persist the selected variant per app only if that matches Portal’s route/state contract; otherwise make the route explicit.
- **Maximize.** Fullscreen removes the Portal shell. The floating bar is draggable, can be moved off the app header, and must remain keyboard reachable. `Esc` exits after closing open menus/logs/inspector.
- **Developer controls.** Inspect, logs, report, open direct, viewport. Keep the visible set small; the More menu carries the rest.
- **Inspect.** Use the iframe bridge to select elements; do not reach into a cross-origin document. Show selector, computed size/font/colors, and allow add-to-report.
- **Logs.** Use the owner log stream; label app and variant. The prototype drawer is a visual target, not a fake production source.
- **Report.** File to Notification Hub with app, URL/variant, screenshot, console context and the selected element. Severity, title and description are explicit.
- **Direct open.** Open the resolved scenario URL in a new tab. The prototype’s `?direct=` mode exists only to demonstrate the action.
- **Pinned tabs and chat.** Pinning adds an app shortcut to the sidebar/dock and a tab in the product’s tab model. “Add to chat” inserts the app into the current conversation. The in-chat form is a scaled, non-interactive live preview with **Expand** and **Open**; expanding enters the viewer.
- **Viewport modes.** Desktop/tablet/phone are useful in the viewer; the prototype uses 100%, 820px and 390px stage widths. Decide whether these are developer-only.
- **Performance.** A live preview per card, collage window and chat widget is expensive. Lazy-load previews, pause offscreen frames, and consider a screenshot-first widget that upgrades to live on expand. Do not ship an unbounded number of live iframes.

## State and persistence

The prototype keeps state in browser storage under `portal.studio.*` as a design convenience. Production uses Portal-owned contracts where available: theme/accent/language/reduced-motion are device-local display preferences; integration readiness and Search Hub overrides use Portal's live Connect API; deployment-profile endpoint text is configuration only and does not provide authority or capability. Chat records and pins stay with their owning Portal services. The selected prototype's broad local-data reset action is omitted until an explicit, scoped deletion contract exists.

- Chat list and active chat.
- App pins; prototype caps at two tabs for mobile dock width.
- Theme and accent.
- Shadow selection per app.
- Inline widget attachment and pin state.
- Inspector/log/report ephemeral state; no persistence.
- Viewport and fullscreen are session state.
- Draft messages, model/mode selection and staged app attachment.

## Responsive behavior

| Width | Behavior |
|---|---|
| >1280 | Full floating sidebar, two-column hero with live app-window collage, three-up sections |
| 1181–1280 | Hero keeps the collage; app gallery moves to three columns |
| ≤1180 | Hero becomes one column; collage hidden; gallery three columns; app showcase two |
| ≤960 | Portal mobile shell: glass header, no sidebar, dark floating dock; one-column cards |
| ≤680 | Compact app bar, hidden inspect/report buttons (available in More), mobile safe areas |
| 320 | Display text reduces; gradient line may wrap; no horizontal overflow |

- Respect `env(safe-area-inset-top)` and bottom insets in the header, chat composer, dock, app viewer and floating toolbar.
- The mobile dock sits above the composer on chat and is hidden inside the app viewer.
- The narrow Chat layout keeps all context-brief metadata visible in a compact grid (two columns at 320px, three at 360px) so message actions remain above the fixed dock.
- The fullscreen floating bar moves to the bottom on mobile and to the top on desktop.
- Touch targets should be at least 44×44 CSS px even where the prototype is visually tighter.

## Accessibility

The prototype is not an accessibility audit. The implementation must provide:

- Keyboard access to every control, visible focus rings, and logical focus order.
- Labels/names for icon-only buttons; `aria-pressed` for pins, variants and inspect.
- Escape/back behavior for panels, menus, fullscreen and the inspector.
- Live-region announcements for streaming state, errors and reports.
- Reduced-motion support; the collage float and transitions must stop.
- Contrast review for muted labels and accent-on-surface combinations.
- Screen-reader treatment for preview iframes (decorative vs. meaningful; direct open/expand alternatives).

The Home collage retains layered live-preview cards, while its iframe is passive
for pointer input so the featured and card actions stay reachable. Use the Apps
viewer for direct interaction with the resolved owner surface.

## Implementation order

1. Port Studio tokens, fonts and shell. Do not start from the editorial CSS.
2. Build Home, including the composer, prompt chips, recent chat cards and app tiles.
3. Build Apps as the featured gallery; wire search and app previews.
4. Build the app viewer and isolation/bridge boundary. Resolve live/shadow URLs from discovery.
5. Add inspect, logs and report against real owner data.
6. Add pinning and the in-chat live widget.
7. Add settings, accents, reduced motion and persistence.
8. Finish the mobile shell, dock, safe areas and fullscreen toolbar.
9. Reconcile the UI architecture and experience specs.
10. Run Portal’s experience/test suites and capture served evidence. Static prototype screenshots do not satisfy release evidence.

## Acceptance checks

- Home, Chat, Apps and app viewer match the selected visual language at 1440, 1280, 1024 and 390, in light and dark.
- No horizontal overflow at 320–1728.
- App viewer loads a real scenario surface with correct origin/session isolation.
- Live/shadow switch is available only when a shadow exists and updates URL/content/context.
- Inspect, logs and report use real owner data; report is filed once with explicit context.
- Direct open reaches the resolved scenario URL.
- Pin, add-to-chat, Expand and the live preview behave without leaking iframe interaction into chat.
- Fullscreen floating bar drags, stays reachable and exits with Escape.
- Mobile safe areas, dock, composer and fullscreen toolbar are correct on a notched phone.
- Keyboard-only and reduced-motion passes are recorded, not assumed.

## Open decisions

- Pin limit (prototype: two) and where pinned tabs appear on desktop vs mobile.
- Widget preview strategy: live iframe vs. screenshot-first upgrade.
- Whether Home recent conversations stay as cards or return to a denser list on desktop.
- Whether viewport emulation is exposed to operators or kept as a developer control.
- Exact accent set and persistence ownership.
- How the app viewer’s URL/history behaves when navigating inside an embedded scenario.
- Reconciliation with Portal's current chat, pin, theme and route persistence contracts in [UI-ARCHITECTURE.md](../concepts/UI-ARCHITECTURE.md).

## Limits

The prototype uses simulated app surfaces, sample data and same-origin iframes. The served shell uses real Portal conversations and app discovery, and visible app previews resolve through Portal's owner-frame seam. Product acceptance and production readiness remain open; see the current evidence for provider, companion and owner-control limits.

## Evidence

- Selected artifact: [portal-redesign.html](../mockups/portal-redesign.html)
- Alternate: [portal-redesign-editorial.html](../mockups/portal-redesign-editorial.html)
- Experiment: [Portal redesign operator experiment](/home/matthalloran8/.vrooli/research/topics/experience-engineering/operator-experiments/portal-redesign-20261121/README.md)
- Full-size screenshots and QA scripts: `.../portal-redesign-20261121/data/`
- Reference images supplied by the operator: `.../data/references/`
