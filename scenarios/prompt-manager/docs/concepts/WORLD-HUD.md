# World controls

The world exposes work, conversation and Attention without requiring a 3D canvas.

- **Roster rail**: search, team filter, All/Working/Available tabs, per-agent
  status, elapsed time and island index. Portrait tiles use the active world's
  tone tokens with alternating warm backgrounds. Selecting a row closes the
  mobile shelf, frames the agent on their island and greets them.
- **Topbar**: world title and working/available counts, Attention requests and
  Customize. Attention shows offline/retry copy when Notification Hub is
  unreachable.
- **Focus bar**: appears when there is more than one island. Previous/next
  arrows and the select jump to any island (with team and working counts) or
  return to All islands.
- **Minimap**: desktop overview of islands, bridges, the camera viewport and the
  explorer in Walk mode. Click or drag it to move the camera.
- **Islands**: each island seats up to five agents. Bridges connect islands in
  a deterministic layout. Focused islands show a plate with team, agent and
  working counts; multi-island view shows numbered destinations. Clicking island
  art focuses it; clicking a focused island returns to all islands. Focused
  islands show clickable Library/Observatory (or Command center/Observatory on
  Starfall Station) landmark shortcuts, while non-active islands dim and stay
  compact. Island variants mirror, scale and lightly tint the artwork
  deterministically. Roster searches frame only matching districts.
- **Agent seats**: click an agent to select and greet them; double-click to open
  Chat. Status dots, emote bubbles (`?` waiting, `!` worried, dots working,
  `✦` celebrating), speech bubbles and mood motion reflect observed state.
  Orbit seats expose a shield badge on hover, selection or low shield.
- **Selected agent card**: status and elapsed time, team, skills, shield (orbit),
  Chat, Say hi, Assign task, Watch run, Profile, History and close. Assign task
  adds a personal task with an origin link back to the agent. On phones it
  becomes a bottom sheet and the camera keeps the island framed above it.
- **Pulse chip**: working/available counts, decorative vitality (`bunnies` or
  `Shields %`), answers observed here, Gentle restore badge and Pause/Resume
  effects. Decorative vitality is always separate from real work and never shows
  a purchase prompt.
- **Toolbar**: Places menu for Library, Observatory/Activity, Post office/Chats,
  Notice board/Tasks, Boutique/Customize and Town hall/Settings; Walk toggle;
  zoom out/in; rotate 45°; recenter (resets rotation); show all islands.
- **Gesture and keyboard controls**: drag to pan, scroll/trackpad to zoom around
  the pointer, pinch on touch, double-click empty space to fit all islands.
  Arrows/WASD pan, `+`/`-` zoom, `0` or Home fits, `r` rotates, Escape closes
  selection. In Walk mode, WASD/arrows or tapping the ground moves the explorer,
  the camera follows, and `E`/Enter or Talk greets the nearest agent; Escape
  leaves Walk mode.
- **Ask dialog**: clicking a fox/visitor or their badge opens the request sender,
  question, context and a link to the authoritative Notification Hub request.
  Answering there and returning updates the world; declining never blocks free
  exploration.
- **Customize**: Worlds, Skins, Dances and Objects tabs. Free choices persist;
  supporter items preview Honeywood and open the support flow instead of
  silently charging or unlocking.
- **Support Vrooli**: explains the optional supporter collection, links to
  Account for plans and receipts, offers "Check again" and a local preview. No
  payment is collected from the preview dialog.
- **Display preferences**: Settings → Display exposes Appearance (light, dark,
  system), Gentle mode (slows wildlife, disables chases and zaps), Pause world
  effects (local freeze), Agent motion, Reduce motion, High contrast, Keyboard
  hints and Start in chats. Advanced shows storage use, shortcuts, reset
  controls and a local support report. Compact screens keep the header bell
  visible and add Attention to the More menu.
- **Profile and tasks**: the Profile destination chooses the first active
  membership for an agent so Chat and recent work are immediately usable while
  the team selector remains available. Tasks can be created from a chat reply
  or world selection with an origin link; Activity filters loaded runs by team,
  status and searchable agent/team names.
