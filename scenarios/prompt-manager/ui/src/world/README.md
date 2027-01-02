# world

Shared data and HUD components used by the Worlds shell.

- `data/roster.ts` adapts the agent/team owners into the roster used by the
  world, chats, tasks and profiles.
- `data/conversations.ts` persists local conversation shelves/drafts and reads
  the Agent Manager transcript owner through `services/heartbeatService`.
- `data/config.ts` stores world preferences through `WorldService`.
- `hud/` holds the focused HUD pieces still used by the Worlds pages:
  `AgentChats`, `AgentProfile`, `Attention`, `RunReport`, `RunTask`,
  `RunTimeline`, `RunDecisions`, `Connections`, `promptTemplate`, `format`,
  `observedWork` and `islands/landscape`.

The illustrated archipelago and customization live in `src/worlds/world`.
