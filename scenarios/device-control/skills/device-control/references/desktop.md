# Desktop surfaces

Read this after choosing a host desktop or desktop app. Use a personal screen
only when the operator requests it. For isolated scenario testing, use a fresh
browser or Android guest.

## Local operator access

When the operator requests work on this computer, use the local signed
desktop helper through the ordinary Device Control CLI. Discover the desktop
first to refresh restored transports. A local operator session needs no Agent
Manager run credential or separate Studio turn.

```sh
device-control device discover --scope desktop --json
device-control agent-session create host-desktop --goal "<requested task>" --modality state --json
device-control agent-session observe "$SESSION" --modality screenshot --inline-image --json
```

Use the returned session ID for SESSION. Keep observations scoped to the
requested window. Use a bounded live graph for a frame-based tap and verify
the result before the next action. Direct agent-session act rejects coordinate
taps. Cancel the session when finished. A refusal from the reviewed attach
command only diagnoses that route. Check the current local operator surface
before concluding that desktop control is unavailable. Respect any denial
from that surface and never supply a different caller identity.

Regression coverage lives in
`api/internal/control/desktop_local_graph_test.go`.

## One reviewed Linux desktop turn

An eligible Web Console run can request `device-control agent attach
host-desktop --json`. Show the operator your run ID, then wait for them to
verify it in Studio and approve on that computer. Never answer that prompt
yourself.

Attach again after approval. Follow the short turn in
`path:scenarios/device-control/docs/guides/portal-desktop-owner.md`. Each click
or navigation key needs a fresh local frame. Keep images local and release the
turn before credentials, consent or sensitive decisions. A takeover ends the
assignment. Never replay an uncertain action.

## Running apps and window state

To see which apps are running on a desktop and where their window is:

```bash
device-control desktop applications \
  --socket <owner.sock> --request <request.json>
```

Run this with the desktop `session`. The catalog is ordered focused-first and
reports `focused`/`minimized`, window `bounds` and any declared `data_dirs` only
when the backend can establish them (absent means unknown).

## App data

| Goal | Command |
|---|---|
| Discover databases and files without returning file contents | `device-control desktop app-data --socket <owner.sock> --request <request.json>` with the same `session`, `application_id`, `application_revision`, optional root-relative `path` and `limit`; bounded listing marks SQLite-header files and is read-only under the same observation lease |
| Read at most a bounded prefix of one regular file | `device-control desktop app-data-read` with same session/application handles, a clean relative `path` and optional `max_bytes` (default 64 KiB, max 256 KiB); directories and escaping paths are refused; response returns base64 `data` with `truncated` |
| Query a discovered SQLite database without shelling out | `device-control desktop app-data-query` with same handles plus `query` and optional `max_rows`/`max_bytes`; only one read-only `SELECT`/`WITH` statement is accepted; rows return as columns plus scalar arrays and `query_authority: "on-device"` comes from the helper's SQLite engine |
| Export a file larger than inline bounds | `device-control desktop app-data-export` (or `device app-data-export`) with `path`, optional `offset`, `max_bytes`; each response carries `next_offset`, `size_bytes`, `eof` and per-chunk `sha256`; offsets above 32 MiB supported |
| Change one discovered SQLite database safely | `device-control desktop app-data-write` with same handles, `path`, `confirmed: true` and either one `statement` (`INSERT`/`UPDATE`/`DELETE`/`REPLACE`) or a bounded `statements` migration list (up to 64 atomic DML/DDL entries); requires a control session with `act` authority; creates a consistent pre-write backup with SQLite `VACUUM INTO`, applies one live transaction through the helper's SQLite engine, checks integrity before commit, returns `write_authority: "on-device"`, `backup_path`, content hashes, chunk count and a receipt (`--stream` for bounded JSON-line progress); observation-only leases and unconfirmed requests are refused |

Native operations and application data are declared by the strategy and helper
owners; if a desktop transport cannot establish a capability, follow the
returned capability gap rather than guessing a path or driving the app's raw
filesystem.
