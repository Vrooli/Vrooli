# Agent Worlds

The `/world` destination is a full-bleed, connected archipelago inside the shared
Worlds shell. It is a lightweight React/SVG surface with no WebGL or Three.js
runtime. The world is an optional, useful view of the same roster, running
heartbeats and Attention requests used by the rest of the product.

## Structure

- `ui/src/worlds/pages/WorldPage.tsx` composes the roster rail, world stage,
  selected-agent card, Ask dialog, pulse controls, Places menu, customization
  dialogs and toolbar.
- `ui/src/worlds/world/Archipelago.tsx` lays out up to five agents per island,
  connects islands with deterministic bridges, owns the camera, keyboard/touch
  navigation, walk mode, minimap and focus bar.
- `ui/src/worlds/world/geometry.ts` holds pure layout and camera math: seat
  anchors, island placement, bridges, fitted scale, focus zoom, inverse
  screen/world projection, rotation-aware panning and cursor-anchored zoom.
- `ui/src/worlds/world/Critters.tsx` renders decorative wildlife and Attention
  creatures. One animation frame loop moves them and writes transforms directly
  to DOM nodes; React does not re-render the island tree for a hop.
- `ui/src/worlds/world/vitality.ts` owns the playful state (bunnies, shields,
  observed answers), sender-to-agent matching, storage and pause/gentle inputs.
- `ui/src/worlds/world/sprites.tsx` contains original inline artwork for foxes,
  bunnies, space visitors and the explorer.
- `ui/src/worlds/world/AskDialog.tsx` shows a request with its sender and links
  to the authoritative Notification Hub reply surface.
- `ui/src/worlds/world/CustomizeDialog.tsx` and `SupportDialog.tsx` own world
  selection, skins, dances, objects and the optional support flow.
- `ui/src/worlds/world/customization.ts` persists local cosmetic choices.
  `ui/src/components/account/useSupport.ts` asks the API whether this person
  supports Vrooli. The API verifies the [shared record](../../../vrooli-onboarding/docs/concepts/SUPPORT.md)
  used by Onboarding. Returning to the tab picks up a payment or refund
  confirmed in another app. **Check again** requests a fresh answer from
  the website. An older browser grant stays in effect until the first
  successful signed-in refresh. Free local work remains available throughout.
- `ui/src/worlds/world/playPreferences.ts` stores browser-local display switches
  (pause, reduced motion, high contrast, keyboard hints and start destination);
  gentle mode remains a WorldService display preference (`ambientLife`).
- `ui/src/world/data/roster.ts` reads teams and agents from the existing owners;
  `useWorldGraph` supplies optional skill counts.

## Runtime behavior

- **Placement**: each island seats up to five agents; additional agents fill
  existing islands before a new island is created. Seats are durable during
  filtering and live updates. Islands are connected by an automatically
  generated spanning bridge network. Islands carry deterministic visual variants
  and, when focused, two landmark shortcuts (Library and Observatory in meadow
  and honeywood; Command center and Observatory in orbit) plus a team/count
  plate. Non-active islands dim and collapse to numbered destinations while one
  island is focused.
- **Camera and navigation**: drag pans, scroll or trackpad zooms around the
  pointer, pinch zooms on touch, arrow/WASD keys pan, `+`/`-` zoom, `0` fits,
  `r` rotates 45°, Escape closes selection. The focus bar jumps to any island or
  back to all islands; clicking island art focuses it; the minimap scrubs the
  camera. Double-click empty space fits all islands. Roster searches and
  filters reframe the camera to the matching district bounds (or one focused
  island), dim non-matching minimap entries and show a clear empty state with a
  reset action when nothing matches.
- **Walk and talk**: Walk mode moves an explorer with WASD/arrows or a ground
  tap, follows it with the camera and shows the nearest agent. `E` / Enter or
  the Talk button selects that agent and exchanges a greeting; double-clicking
  an agent opens its conversation. Mouse and touch remain available.
- **Helpful information**: the topbar reports working/available counts and
  Attention; island plates and the focus bar report team names and working
  counts; the selected card carries status, elapsed time, team, skills, shield
  (orbit) and Chat/Say hi/Assign task/Watch run/Profile/History actions; the pulse chip
  separates real work from decorative vitality and exposes pause.
- **Agent state**: observed work and running-heartbeat status come from the
  existing owners. Missing data stays idle and is never inferred from animation.
  Moods animate reading/typing-like movement, waiting, worry, celebration and
  greetings, but labels and the selected card remain the source of truth.
- **Living world**: pending Attention requests appear as foxes (meadow and
  Honeywood) or badge-carrying visitors (Starfall Station). Meadow foxes chase
  bunnies down to a floor of two; answers observed while the world is open bring
  two back up to twelve and celebrate. Orbit visitors occasionally zap a shield
  by five down to a floor of ten; observed answers restore thirty up to full.
  Ambient bunnies and peaceful visitors keep both worlds alive without requests.
  Replies and receipts stay in Notification Hub; the browser never fabricates a
  reply or grant.
- **Calm controls**: Gentle mode slows wildlife and disables chases and zaps;
  Pause freezes playful effects (available in the pulse chip and Settings);
  `prefers-reduced-motion` removes ambient motion, chases and hits while keeping
  status, labels and navigation usable. Effects also pause while dialogs are
  open and when the tab is hidden.
- **Theme**: the active world (`meadow`, `orbit` or `honeywood`) restyles the
  shared shell, dialogs and documents through semantic theme tokens. Honeywood
  and supporter cosmetics can be previewed locally without changing saved
  choices. Settings adds an Appearance choice for light, dark or system, and
  dark token overrides cover every route and dialog. High contrast strengthens
  edges and secondary text through the same token sheet, and surface
  stylesheets are guarded against hardcoded hex colors and malformed token
  declarations.
- **CLI**: `prompt-manager world config` and `world update --ambient-life=on|off`
  read and update the same WorldService preference through the generated
  Connect client.

## Verification

- Run `node scripts/world-smoke/worlds.mjs <output>` from `ui/` with the scenario
  running. It exercises desktop and phone navigation, island focus, pause,
  selection/greeting, walk mode, world selection, customization preview and the
  shared account return path.
- Run `node scripts/world-smoke/ambient.mjs <output>` for isolated browser
  fixtures of Notification Hub requests and display preferences. It verifies
  foxes, bunnies, chases, visitors, shield zaps, request dialogs and answer
  restoration without writing to the scenario API.
- Unit tests in `ui/src/worlds/world/*.test.ts` cover camera math, island layout,
  vitality rules and sender matching.
