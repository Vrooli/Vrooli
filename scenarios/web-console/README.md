# Aquila (web-console scenario)

Aquila is a workspace for working with coding agents: see which conversations need attention, read structured answers, inspect their files, and carry useful context into the next conversation. Its pane-based terminal remains available alongside message views. The technical scenario key remains `web-console` for API and lifecycle compatibility.

For customer value, current desktop positioning, proof sources and setup boundaries, see [Go to market](docs/business/GO-TO-MARKET.md). The target rewrite goals below are not a release-availability checklist.

## Platform support

Linux is supported and covered by PTY/tmux integration tests. macOS uses the
Unix PTY path with Darwin termios support. Windows uses the native ConPTY
adapter; the Windows build is cross-compiled in validation, while tmux
persistence remains Unix-only. Platform claims and evidence live in
`.vrooli/service.json`.

## Private desktop builds

See [Deliver Web Console](docs/operations/DEPLOYMENT.md) for target selection, verification and release requirements.

Choose Web Console in [Deployment Manager](../deployment-manager/docs/release-planner.md).
For generated desktop manifests, Scenario to Desktop calls the UI’s
`build:desktop` script before collecting assets. This refreshes the renderer
even when an earlier `ui/dist` exists. The exporter checks the built entry
point digest. Offline qualification checks the extracted renderer files,
their sizes and digests, then launches the exact AppImage. Supporting UI
tests run against the checkout. A public release still needs an approved
signed candidate and the matching committed source.

## Browser access in a conversation

Ordinary agents can open an isolated browser, visit websites and test local
apps. This browser starts without your Chrome cookies or tabs. If the task
needs your signed-in Chrome session, the conversation offers **Approve one
tab** or **Decline**. A request expires after five minutes.

After approval, open the page in Chrome and choose **Share this tab** in
the [Device Control extension](../device-control/extension/README.md).
Only that tab is shared. Complete passwords, OAuth consent and account
decisions yourself. Use **Stop sharing** when you're done. You can also
approve on another registered machine if its extension is online.

## Watch the agent and take control

Choose **View browser** in the conversation, or select a shared screen in
**Browser & devices**. As the agent works, the viewer marks its confirmed
actions. The cursor is drawn over the live picture. The typing indicator
shows no characters or counts. You can zoom in without taking over.

Choose **Take control** to pause the agent. For a private step on a shared
Chrome tab, finish it directly in Chrome. The preview stays blank until
it is safe to resume. Choose **Release control** when the agent can continue.
To hide the cues for a shared tab, turn off **Show agent actions in Web
Console** in the extension's sharing settings.

### Return after your phone sleeps

Reopen the conversation and choose **View browser** while the share is
active. Once it expires, the agent loses access. Finish private steps in
Chrome, then choose **Share tab again** to approve the same tab and site
for up to five more minutes. Leave the conversation open in Chrome on
your computer so the extension can receive your decision.

This option lasts up to a day while the same run and Chrome session are
open. **Forget tab** removes the reminder and leaves the tab open. If
you changed sites, stopped sharing or restarted Chrome, choose the tab
again through the extension.

## Use a browser extension

Open the puzzle piece in the browser toolbar. Choose a loaded extension
to open its popup, or pin it for future visits. The separate app link
opens the full scenario. A catalog listing alone cannot confirm that the
selected browser has the extension.

In a managed browser, claim control first. The popup stays attached to
the current tab. Click and type in the viewer, refresh after asynchronous
changes and close it to return to the page. Managed profiles are isolated
from desktop native hosts. For agent sign-in, use the protected credential
flow in [Browser Agent Access](../device-control/skills/browser-agent-access/SKILL.md).

For personal Chrome, select the registered computer under the extension.
The native popup opens on that computer's active tab. Check the active site
before filling. Known companions can report their own presence. Chrome's optional inventory permission lets the bridge confirm absence.
If inventory is partial, check Chrome's extension controls on that computer.
Reload unpacked extensions after updating their files.

## Open Device Control Studio

Choose **Browser & devices → Open Studio** even if the picker is empty.
For a specific managed browser or device, choose **Target options → Open
Studio** in its viewer. You can watch in both places. Release control in
Web Console before claiming it in Studio.

On the same machine, the default local workspace opens Studio without a
sign-in. Remote browsers use the protected tunnel. Studio checks your
access to the selected screen. The link carries no session, lease or shared
tab. If Studio is unavailable, keep using the compact viewer in Web Console.

In personal-local Aquila Desktop, **Open Studio** starts a one-time private
session at the local Devices list. Select the target there. You can still
use the original viewer for a run-bound browser or a shared Chrome tab.

## Open a private workspace from the desktop app

In personal-local Aquila Desktop, open **Settings → Integrations → Private
browser sessions** and choose **Device Control**, **Source Ledger** or **Vrooli Memory**. The
selected scenario must already be running with its UI on the same device and
under the same OS user. Open the one-time browser link within two minutes.
Creating a new link for the same scenario ends its previous session. Sessions
also end after eight hours or when the desktop service stops.

## Scope Status

- This document describes the **target rewrite scope**.
- Current implementation may not match every requirement yet.
- Product contract is defined by `PRD.md` + `requirements/index.json`.

## Product Goals

1. Pane-based terminal workspace showing multiple terminals simultaneously.
2. Full interactive CLI fidelity in browser (Claude Code/Codex-class flows).
3. Durable sessions with default expiration policy set to never.
4. AI command input with Ollama primary and OpenRouter fallback.
5. Mobile usability through floating terminal keyboard controls.
6. Configurable new-terminal launcher with empty shell and shortcut options.
7. Sidebar/drawer for operational controls and status.
8. Non-destructive session archive with cross-session transcript retrieval and bounded retention.
9. Sender-owned reusable message snippets with named variables, capture from messages/composers, and explicit one-way promotion to governed skills.

## Single-User Design

Web Console is designed for personal server use — a single operator running their own Vrooli instance. There is no multi-user session isolation, RBAC, or user management. Auth is delegated entirely to `packages/api-base`.

## Target UX and Behavior

### Pane Layout
- Desktop: two-column pane layout by default.
- Mobile: single-column stacked pane layout.
- Layout should preserve active session continuity while resizing.

### File inspection and editing

The file drawer supports HTML, audio, images, PDF, video, Markdown, JSON/YAML,
CSV/TSV, code/logs, unified patches, Excel workbooks, Word documents, PowerPoint,
EPUB, archives, 3D models, and folders. Writable files that load as complete
UTF-8 text previews have **Edit**, **Save**, and **Cancel** controls. This includes
Markdown, code, plain text, CSV/TSV, and unified patches. Saving a `.diff` or
`.patch` updates the patch file without applying it.
`Ctrl/⌘+S` saves, `Tab` indents, and leaving with unsaved changes asks before
discarding. Saves are atomic and preserve file mode. If the content revision
has changed on disk, the draft stays open with a **Reload from disk** action.
The editor stays hidden for read-only files, archive members, directories,
SVGs, binary formats, and oversized files. Source readers provide
literal search, original-line navigation, range copying, and log severity filters.
Change review includes file/hunk navigation, old/new line numbers, and wide
comparison views. Excel (.xlsx, .xls, .xlsm, .xlsb) provides worksheet selection,
formatted values, cell/formula inspection, loaded-cell search, address navigation,
and pagination. Phones use row and cell drill-in views. Workbooks are read-only;
formulas display saved results without recalculation. Preview limits and errors
retain access to the original download.

3D previews support GLB, self-contained glTF 2.0, OBJ geometry and STL, with
orbit/pan/zoom, preset views, wireframe, ground grid, lighting and background
controls. The viewer is static and read-only. Models requiring separate assets,
unsupported compression or skeletal/morph geometry retain download access.
WebGL2 is required; parsing and rendering use bounded local resources on any
host OS. Try the original [Orbital study model](fixtures/file-preview/orbital-study.glb).

Open `fixtures/file-preview/operations-workbook.xlsx` for a multi-sheet example
with currency, percentages, dates, booleans, and saved formulas.
Source, change review and workbook settings share a responsive options sheet;
phones keep worksheet selection in a separate full-width row. Explicit phone
table view opens cell details on selection and supports returning to the table.
Other examples are `packages/file-viewer/src/preview/sourceData.ts` and
`/home/matthalloran8/.vrooli/research/topics/design-to-implementation/background/delivery-reliability-research/sources/A134logs/11-toolchain-floor-candidate-v8.patch`.

Word (.docx) provides a reflowing reader with headings, an outline, literal search,
text sizing, tables, embedded raster images and text copying. Pagination and complex
page layouts may differ from Word. Parsing happens locally in a bounded worker;
external resources and embedded styles stay disabled. Try
`fixtures/file-preview/operations-brief.docx`.

Folder previews use a full-width filter and responsive options for sorting and
hidden files. Wide drawers show aligned size/date columns; phones keep those facts
beneath each filename. History Back stays in a dedicated navigation row, restores
the previous location, and disables at the starting folder. Parent-folder and
breadcrumb navigation are separate actions. Open `fixtures/` to explore both
sample documents through the folder reader.

### Terminal Fidelity
- PTY-backed stream handling with binary-safe input/output.
- Reliable resize and cursor-report handling.
- Reconnect-safe input sequencing.
- Interactive CLIs must remain usable after tab visibility changes and reconnects.

### Session Continuity
- Default policy: never expire.
- Refreshing page or reconnecting should restore session context.
- Missed output while disconnected must be replayed and visible.
- Closing a pane archives it and preserves its transcript. Permanent deletion is a separate confirmed action.
- Archived sessions expose `Reopenable`, `Read-only`, or `Nothing to restore` before the operator acts.

### Groups, Roles, and Handoffs

- A **group** is one piece of work, named for the task. The new-session dialog
  states which group it will join on every open, and can create one by name
  without leaving the dialog.
- A **role** is a named position inside a group. A role is *running* when it
  holds a session and *waiting* when it holds a command and no session. A
  waiting role costs no process and no PTY, survives a restart, and renders as
  a dashed placeholder. Roles are optional: dragging a session into a group
  keeps working and creates none.
- A **group template** is a saved role list. Creating a group from one creates
  the group and its roles in a single action; only a role marked *starts now*
  spends a process.
- A **handoff** sends a message from one session to one or more targets in the
  same group, from the pane header, the file viewer, or a sidebar role. It
  starts a waiting target first, reports a per-target `sent`, `queued`, or
  `failed` result, and is never dropped silently. The payload is a file path, a
  passage, or nothing — the console never classifies it.
- A **capture rule** decides when a handoff is *suggested*. A rule never sends
  anything: a match is a dismissible chip that opens the same composer a button
  opens.
- A group with no sessions and no waiting roles closes itself, reversibly. The
  waiting-role exemption is what keeps a half-started group alive.

Shipped templates and rules are ordinary editable rows. Deleting them leaves
every capability working. Design record:
`docs/internal/ROLES-AND-HANDOFFS-UX.md`.

### Snippets and Message Actions

- Snippets are flat, sender-owned reusable text with optional lowercase named
  variables. They have no receiver, group, role, or privileged built-in state.
- Operators can capture message or composer text, insert snippets from desktop
  and mobile composer surfaces, and manage, pin, recolor, or delete them in
  Settings.
- Handoffs can target the current group, other live sessions, or a new
  ungrouped session. Message text resolves by per-target edit, selected
  snippet, receiver role prompt, then payload.
- Message actions come from one declared registry with at most three actions
  inline; remaining actions use one overflow menu with 44-pixel hit targets.
- Promotion copies a snippet into prompt-manager once. No identifier or sync
  link is retained. Design record:
  `docs/internal/SNIPPETS-AND-MESSAGE-ACTIONS-UX.md`.

### Conversation Messages

- Messages use a bounded 500-event window. Opening a Messages pane reads the newest page; approaching the top loads the preceding page without shifting the visible content.
- `ConversationService.Get` accepts `limit` and `before_sequence`; callers that omit both retain the legacy complete-history response.
- Per-session whole-history search is server-side and debounced in the UI. Cross-session archive search uses SQLite FTS5 and returns sequence-addressable message excerpts across retained lineages.
- Message jump loads the page containing an off-window search result. Export Select All uses the server range endpoint, capped at 5,000 events, so it does not silently omit older history.
- Virtualized message and navigator lists keep first paint bounded even for multi-thousand-event sessions. Inactive Messages panes unmount while terminal panes remain warm.

### AI Input
- Command-generation UI should be available from main shell workspace.
- Provider policy:
  1. Try Ollama first.
  2. Fall back to OpenRouter if Ollama fails or times out.
- Provider routing must be explicit and observable.
- Context: user prompt + last N lines of terminal output (no environment injection).

### Launcher and Shortcuts
- New-terminal action presents:
  - Empty terminal
  - Configured shortcut entries
- Default shortcut entries:
  - `vrooli agent launch --runner claude --arg=--dangerously-skip-permissions`
  - `codex --yolo`

### Mobile Toolbar
- Floating keyboard toolbar should expose keys/chords needed for terminal workflows.
- Toolbar mode should be configurable per workspace/session context.
- Mobile is P0 — operators actively use phones for terminal access.

### Drawer/Sidebar
- Provides session summary, workspace controls, policy controls, and diagnostics.
- Must not block core terminal operations.

## Architecture Direction

### API Layer (Go)
- Session lifecycle endpoints for create/list/delete/inspect.
- WebSocket streaming for terminal IO.
- SQLite-backed transcript and session persistence.
- Session policy controls (never/preset/custom expiration, or archive when idle).
- AI provider orchestration endpoint with fallback policy.

### UI Layer (Vite + xterm.js)
- Pane-based terminal workspace.
- Launcher flow and shortcut management UI.
- Drawer with status and controls.
- Floating keyboard toolbar.
- Shared `packages/api-base` for all HTTP/WebSocket routing.

### Integration Layer
- Parent embedding via iframe.
- `postMessage` bridge for status/events and parent operations.
- Auth/proxy boundaries enforced by parent stack via api-base.

## Storage Architecture

- **Backend**: SQLite (WAL mode) — no Redis or Postgres.
- **Schema**: Initialized on first API start; migrations managed via embedded SQL.
- **Isolation**: Database file scoped to scenario data directory.
- **Rationale**: Single-user design bounds concurrency; SQLite simplifies deployment and eliminates external resource dependencies.

## Dependencies

### Required
- Go toolchain
- POSIX shell runtime
- `resource-ollama`
- `packages/api-base`
- Scenario-managed local storage path

### Optional
- `resource-openrouter` (fallback AI provider)

## Configuration Model

- Session policy: default `never` expiration, configurable per workspace.
- Shortcut catalog: configuration-driven (service/workspace/parent context).
- AI provider policy: provider order and timeout configurable.
- SQLite database path: configurable via environment variable.
- Routing: relies on shared api-base resolution behavior.

## Validation and Testing Expectations

- Requirements coverage tracked in `requirements/index.json`.
- Tests should include `[REQ:WC-...]` tags for stable sync.
- Acceptance coverage should include:
  1. Interactive CLI fidelity (Claude Code-class flows)
  2. Reconnect and offline output replay
  3. Responsive pane layout behavior
  4. AI provider fallback behavior
  5. Launcher + shortcut configuration behavior

## Lifecycle Commands

```bash
cd scenarios/web-console
make setup
make start
make test
make logs
make stop
```

## Notes

- Avoid direct process execution outside scenario lifecycle commands.
- Keep docs and requirements in lockstep as rewrite decisions evolve.

Font files (`.ttf`, `.otf`, `.woff`, `.woff2`) open as local specimens with
editable text, size/spacing controls, mapped Unicode character browsing and
authored variable axes. They require no OS installation or remote converter.
Try the existing [Archivo font](../landing-page-business-suite/ui/public/presentation/archivo.ttf).
The `console-stencil` fixtures are original geometric test fonts, including
a variable TTF; they are parser/transport specimens rather than readable typefaces.


SQLite files (`.sqlite`, `.sqlite3`, `.db`, or an extensionless SQLite header)
open in a read-only table browser with column filters, sorting, 50-row pages,
column/index/relationship details, bounded cell inspection and CSV export of
the current page. Phones use records with local Back; wide drawers use a grid.
Try [Project Atlas](fixtures/file-preview/project-atlas.sqlite), an original
sample with projects, tasks, relationships, JSON, binary and edge-case values.

Database snapshots include committed WAL changes, are limited to 32 MiB, and
never change the source database's journal mode. Refresh obtains a new snapshot.
The bundled browser engine uses no system SQLite command, remote viewer, OPFS
or browser persistence. Views/virtual tables, encrypted databases and incomplete
journal-dependent archive members are not supported. Values are bounded to
16,384 characters (at most 64 KiB UTF-8); oversized results require a narrower
filter. Original download is the raw source file, which may need its journal
when opened in another application.
