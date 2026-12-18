# Native browser zoom capture — 2026-12-08

This is a partial visual-acceptance receipt for the real Nooch UI, not a full
R27.5 pass.

- **Build:** `ui/dist/assets/index-DRprN_vP.js`, SHA256
  `b46d24dfd49ac1a3606e0046e735e315524e4552d686eb7e6811051f5a2cdb39`.
- **State:** Today, no meals planned; date shown as December 8, 2026. No action
  button was activated.
- **Appearance:** Evening.
- **Browser and viewport:** Google Chrome native page zoom, reached with five
  `Ctrl+Plus` steps. At 100%, the CSS viewport measured 1439×999 with device
  scale 1. At 200%, it measured 719×499 with device scale 2 and visual viewport
  scale 1. The captured page image is 1439×999 px from a 1440×1000 Xvfb screen.
- **Overflow check:** `documentElement.scrollWidth` equals the 719 px CSS
  viewport. `body.scrollWidth` is 720 px, a one-pixel rounding difference; the
  capture shows no visible horizontal clipping. The lower week preview remains
  vertically scrollable above the fixed navigation.
- **Reference:** accepted `today.sunroom@v02`,
  [`nooch-today-paired-review-v02.png`](../../../../reference/selected-2026-10-03/images/nooch-today-paired-review-v02.png),
  SHA256 `940dbaeb230db286aa992024c4de02dbb674d510589e3739336acc6b39434e87`.
- **Verdict:** the empty state has no exact mockup, so it is derived from the
  accepted Today layout. At 200% the date/title, empty-plan message, primary
  draft action, whole-day link, week preview, and bottom navigation retain their
  order and readable hierarchy. Food imagery and planned meals are absent
  because the actual local state has no plan; no sample content was substituted.
- **Capture:** [`today-empty-evening-200.webp`](today-empty-evening-200.webp),
  SHA256 `1ea47d852f37b761de07183648d32e62dc206780b9aed16eeb5fa0afa5c631fd`.

This closes only the native 200% browser-zoom capture subgap. The full surface
matrix, Light comparison, focused Cooking state, and remaining per-capture
verdicts stay open in [`../../../PROGRESS.md`](../../../PROGRESS.md) A-002.
