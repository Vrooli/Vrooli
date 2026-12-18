# Aquila Web Console design contract

This contract describes the visual and interaction rules for the Web Console's Aquila workspace. It is written for terminal-first work: the terminal and active task own attention, while surrounding chrome helps users orient, inspect state, and act without obscuring work. Keep the existing Aquila identity; do not imitate another product's appearance.

## Sources of truth

- App brand values live in [`ui/src/design-tokens.css`](ui/src/design-tokens.css). `ui/src/styles.css` contains the app's semantic mappings and component-specific adaptations.
- Run `pnpm tokens:gen` in `ui/` to project stable brand channels and aliases. Run `pnpm tokens:check` to detect drift. Do not hand-maintain generated aliases.
- Runtime terminal colors derived from the active device/theme belong to `ui/src/lib/chromePalette.ts`. Preserve this adaptive owner; stable workspace chrome must not silently shift with terminal output.
- React Component Library owns shared component contracts and their upstream tokens. App-specific adaptation belongs in the app token and style layers, not duplicated component definitions.
- This document sets design decisions. It does not claim that every surface has passed browser, accessibility, or served-build review. Record evidence and remaining gaps in the UI ledger.

## Visual hierarchy and density

Keep the active terminal or browser screen visually dominant. Use quiet marine-blue chrome, clear pane boundaries, and restrained chartreuse emphasis for selection and primary technical actions. Avoid decorative gradients, ornamental cards around whole work surfaces, and extra chrome that competes with task content.

Use the spacing scale 4, 8, 12, 16, 24, 32, 40, 48, and 80px. Use the shared spacing tokens or existing semantic aliases; arbitrary values need a component-specific reason. Reserve framed surfaces for real objects such as dialogs, inspectors, and repeated records.

Choose one primary action for each surface. Place related secondary actions next to it with clear labels. Destructive actions must be visually distinct and confirmed when consequences are material. Keep action rows in document flow when overlay placement would cover terminal or screen content.

## Color and state

Use the app's semantic color roles for background, surface, input, foreground, secondary and faint text, borders, accent, and status. The stable dark brand uses deep navy and marine-blue surfaces with chartreuse reserved for primary actions, selection, and focus. Do not introduce raw palette utilities when a semantic token exists.

Use success, warning, error, and informational colors only for their meanings. A selected item or active control is not a success state. Pair every meaningful state color with readable text, an icon, shape, or position cue; color alone must not carry status. Check contrast in the actual surface, including translucent borders and adaptive terminal themes.

## Type and icons

Use Plus Jakarta Sans with a system fallback for interface text and the monospace stack for terminal content, paths, commands, hashes, logs, and other fixed-width data. Preserve terminal font-size and line-height controls. Use the existing roles: display 32/38px, title 24/30px, heading 18/24px, subtitle 15/20px, body 14/22px, small body/code 13/20px, label 12/16px, and caption 11/16px. Values are font-size/line-height. Keep 11px text to secondary metadata; do not use it for instructions, controls, or essential state.

Use the shared icon sizes 12, 16, 20, and 24px. Give icon-only controls an accessible name and a usable hit target. Do not shrink the hit area to match a compact glyph.

## Controls, focus, and motion

Interactive controls should use the shared height roles 32, 36, 40, 44, or 48px according to density and context. Touch controls and frequently used mobile actions must provide at least a 44 by 44px target, even when the visible icon is smaller. Dense rows may remain visually compact only when the actual target remains usable.

Keep keyboard focus visible and ordered by the task flow. Restore focus to the invoking control when a dialog closes. Do not make hover the only way to find or operate an action. Respect browser zoom and text scaling; do not lock page scaling.

Use existing motion roles (120, 180, 280, and 400ms) for short feedback and spatial transitions. Avoid animation that delays command response or distracts from terminal output. Honor `prefers-reduced-motion` by removing nonessential movement and easing effects.

## Responsive workspace behavior

Design and inspect at 390, 768, and 1440 CSS pixels, then check intermediate widths. Mobile is a complete workflow, not a read-only fallback. Side panels become drawers or route-level views; split work can become sequential tabs or panels while preserving context.

On desktop, keep the Attention queue visible beside the selected item so operators can triage adjacent requests without leaving the decision. On a phone, use separate queue and detail views. Returning to the queue restores the active filter and scroll position. For a decision, show the scope, material change, and timing before the response controls when those details are available.

Selecting a session with unread agent replies opens its Messages view so review starts at the work needing attention. Replies that arrive while the terminal is active turn its existing view action into a labeled unread-count action. Returning to the terminal keeps the same session and context. When Attention shows a waiting prompt, Review prompt opens the current prompt in Messages. Unread reply review opens the first unread reply reported for the session, loading its page when needed. If the session has a separate reading position, Return to reading place restores that message and its scroll offset. For a jump within an open Messages pane, it also restores the prior filters and order when they still include that message. The return remains available after a reload for the same 30-day window as other reading positions. Completing it saves the restored live position and clears the pending return together. Scrolling the archive leaves that position intact. If the page cannot load, Messages stays on the current reply and the return remains available to retry. New arrivals can be opened from the same controls while the original reading place remains saved. The new-message action restores the chronological transcript so filtered replies are visible. The active Messages list advances unread standing when that reply enters view. Terminal activation keeps unread reply standing available.

Respect safe-area insets and the on-screen keyboard viewport. Keep high-frequency actions reachable and visible. No floating toolbar, badge, drawer footer, or navigation control may cover terminal output, browser content, or an essential action. Preserve terminal scrolling, selection, keyboard input, and horizontal content behavior. Support RTL layout and EN/AR/JA strings without clipped or overlapping controls.

## Feedback and copy

Every operation must communicate pending, success, failure, and recovery where applicable. Empty, stale, partial, loading, and permission states should explain what is happening and expose a useful next step rather than leaving a blank pane or indefinite spinner. Keep feedback near the relevant work; reserve toasts for brief confirmation or background results.

Write concise, specific messages: name the condition, say what the user can do next, and explain recovery when available. Preserve user input on failure. Do not expose stack traces, secrets, raw tokens, or irrelevant implementation details. Localize user-facing copy and accessible names in EN, AR, and JA.

## Implementation and review

Primary implementation references:

- [`ui/src/design-tokens.css`](ui/src/design-tokens.css) and [`ui/src/styles.css`](ui/src/styles.css) for brand and semantic styling.
- [`ui/src/lib/chromePalette.ts`](ui/src/lib/chromePalette.ts) for adaptive terminal palette derivation.
- [`docs/guides/ADAPTIVE_CHROME.md`](docs/guides/ADAPTIVE_CHROME.md) for adaptive chrome behavior.
- [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) for surface ownership and system boundaries.
- [`ui/LEDGER.md`](ui/LEDGER.md) for implementation evidence and open acceptance gaps.

Before changing shared design behavior, check the token generator and the component library contract. Verify focused interaction and localization behavior, then review actual browser geometry, keyboard access, zoom/reflow, RTL, and relevant contrast. A source test or successful build alone is not proof that a served viewport satisfies this contract.
