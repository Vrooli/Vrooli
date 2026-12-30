# Studio and the embedded viewer

Use the [design contract](../../DESIGN.md) for interaction and motion. The production routes are in [app/routes.tsx](../../ui/src/app/routes.tsx). A design prototype is never a data source.

## Surface by task

| User need | UI owner | Invariant |
| --- | --- | --- |
| Start or resume | [Devices](../../ui/src/devices) | Keep private discovery explicit. Show a recent screenshot only where the person has chosen to retain it. |
| Watch or take over | [Live](../../ui/src/live) | Keep the target identity stable across layout changes and viewer reconnects. Only the current controller may send input. |
| Author and review | [Workbench](../../ui/src/workbench) | Library, Runs and Schedules share revision and receipt identity. Editing cannot mutate a completed run. |
| Set preferences | [Application state](../../ui/src/app) | Keep local presentation choices separate from device grants and paid authorizations. |
| Request an operation | [API clients](../../ui/src/api) | Read the server's scoped capabilities. No control may infer authority from a device label or cached response. |

## Opening the workspace

Check owner access before requesting private data. An anonymous viewer can see the public orientation and example. It must never start discovery, load account data, poll a forbidden endpoint or render another user's retained screenshot. An authorization refusal ends that request until the actor or requested scope changes.

The local launcher provides owner access on this machine. An embedded viewer receives the enclosing application's scoped session. Reopening a named target reconnects to that target. A personal tab requires a current grant even if a workspace remembers its identifier.

## Live data

Open views follow shared changes through the generated Connect
`vrooli.live_change.v1.ChangeFeedService/WatchChanges` procedure on the same
Device Control API origin. This is the same independent-human surface as the
desktop computers roster; agents and public callers cannot subscribe. The UI
sends only its last opaque cursor, never a URL, workspace or authorization
field, and relies on the existing operator session. Keep the cursor
byte-for-byte, cancel the bounded watch on unmount, and start the next watch
with the returned cursor. Device Control forwards each watch once to Bridge
through the shared `livechange.NewForwardingHandler`, which owns cursor limits,
sanitization, timeout margin and no-store policy without local polling. Bridge
owns the persistent dataset cursor shared by connected machines, so every
open client sees committed writes without a local cache or polling loop. An
authorization or unavailable error replaces stale data with the existing
access or unavailable state.

## Interaction and feedback

Use the actual displayed image bounds to map pointer and touch coordinates. Ignore letterboxing. Release held keys and pointer buttons on loss of control. Render controller feedback only for supported operations. A local key highlight is separate from remote confirmation. A screenless TV retains its controls when capture is unavailable.

Keep rapid input and media handling off the application navigation path. Drop a stale viewer frame in favor of a current one. Rendering may animate a cursor, click or touch, but its travel never belongs in measured pointing distance. Text values cannot enter presentation telemetry. Respect reduced motion and preserve visible focus.

## Editing and validation

The selected step controls both preview and inspector. Show which revision and environment a run will use before confirmation. A new target, input, program revision or check policy invalidates stale approval. A failed finding opens the step in the revision that actually ran. Keep the next action accessible in short landscape layouts and at phone widths.

Exercise routing, offline behavior, reconnect, takeover, physical input release, redaction and keyboard navigation with [the targeted checks](../internal/TESTING.md).
