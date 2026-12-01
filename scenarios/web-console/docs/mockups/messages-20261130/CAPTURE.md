# Flight Log mockup capture

**Capture ID:** `aquila-messages-flight-log-20261130`
**Fidelity:** `rendered` design studies, not captured product screenshots
**Source:** `mockup.html` and `states.html` in this folder, rendered with Playwright/Chromium at device scale 2.

| Artifact | Viewport | Theme | Source |
| --- | --- | --- | --- |
| `desktop-dark.png` | 1440 × 900 | dark | `mockup.html?view=desktop&theme=dark` |
| `desktop-light.png` | 1440 × 900 | light | `mockup.html?view=desktop&theme=light` |
| `phone-dark.png` | 390 × 844 | dark | `mockup.html?view=phone&theme=dark` |
| `phone-light.png` | 390 × 844 | light | `mockup.html?view=phone&theme=light` |
| `states-dark.png` | 900 × auto | dark | `states.html?theme=dark` |
| `states-light.png` | 900 × auto | light | `states.html?theme=light` |
| `current-phone-dark.png` | operator device | dark | Operator capture, 2026-11-30 |
| `current-desktop-dark.png` | 1440 × 900 | dark | Prior 2026-11-27 build capture (`../browser-device-workspace-20261127/integration/messages-desktop-dark.png`) |
| `implemented-desktop-dark.png` | 1440 × 900 | dark | Built app, live **Investigate low GPU utilization** session, served from the source `ui/dist` on a local lifecycle-managed port |
| `implemented-phone-dark.png` | 390 × 844 | dark | Same built app at phone width; shell top bar and composer unchanged |
| `live-restart-desktop.png` | 1440 × 900 | dark | Post-restart running scenario; 7 UI-owned + 8 programmatic sessions, new Messages build |
| `live-restart-phone.png` | 390 × 844 | dark | Post-restart phone view; session header tint is shell appearance, composer unchanged |
| `live-restart-terminal.png` | 1440 × 900 | dark | Post-restart terminal reattachment on the GPU session |
| `live-final-desktop.png` | 1440 × 900 | dark | Final correction pass: sidebar navbar with approvals, 44 px Messages strip, centered 960 column, flat status row, visible rail |
| `live-final-phone.png` | 390 × 844 | dark | Final phone view; shell top bar and composer unchanged |
| `live-final-terminal.png` | 1440 × 900 | dark | Final terminal view; sidebar approvals reachable |

The phone captures set the transcript to a stable 9:05 anchor so the proposal, not an accidental scroll position, is compared. The state atlas uses the same rail, dock and token set as the default captures.

The mockups use the app's semantic token values from `ui/src/styles.css` and `ui/src/design-tokens.css`: slate surfaces, cyan accent, warning amber, system sans and monospace metadata. They do not import React, the component library, or the running API. They prove composition and token parity only. Behavior, focus, virtualization and API states must be verified after implementation.

## Reproduce

```bash
# from the scenario root
node /path/to/capture.mjs   # see the command recorded with this run
```

The capture script is intentionally not committed: the page is deterministic and can be captured with any Playwright/Chromium install. Open `index.html` for the decision page and `BRIEF.md` for the full feature map.
