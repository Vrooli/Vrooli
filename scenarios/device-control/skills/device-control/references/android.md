# Android and mobile surfaces

Read this after choosing an Android target: a clean isolated executable guest,
an operator-shared emulator, or a physical Android/Google TV device.

## Isolated Android testing

When a clean Android environment fits the request, run
`device-control agent emulator --json` under the current Agent Manager
identity. This creates a fresh guest or recovers the same run's active guest.
No operator device selection or Connect prompt is involved. Use the returned
`id` and `control_id` with `device-control agent frame`, `tap`, `swipe` or
`key`. Read `docs/reference/cli-commands.md` for exact arguments. End the guest
with `device-control agent release`.

If the operator supplies the exact ID of a temporary guest they created in
Devices, `device-control agent attach "$target" --json` requests one turn. A
pending request conveys no access. Ask the operator to match the run in Live,
take control and use Review request. After approval, attach again for the
active control ID. On release the guest remains available to the operator.
Never approve your own turn on an operator's device.

If the request needs a personal phone or existing profile, have the operator
share the exact target in Web Console. Attach with
`device-control agent attach "$target" --json` and use that turn's control ID.
Leave credentials, consent and sensitive account decisions to the operator. If
the operator takes control, wait for them to return it and attach again. An
existing personal target must never substitute for an unavailable clean guest.

## Physical test access

Before asking Connect or Defer, read
`path:scenarios/device-control/.vrooli/device-test-access-policy.json` and
validate it with
`ajv validate -s scenarios/device-control/.vrooli/schemas/device-test-access-policy.schema.json -d scenarios/device-control/.vrooli/device-test-access-policy.json`.
Match only the exact stable `id` from current Device Control inventory. Use the
policy below; a missing file, invalid JSON/schema, unavailable validator, or
missing device entry requires an explicit Connect/Defer answer.

| Policy | Availability question | Scope |
|---|---|---|
| `required` | Ask before physical tests. Defer means do independent work. | No test access until Connect. |
| `skip_for_reversible_tests` | Do not ask again for that device. | Only the listed reversible tests; still run live connect, identity, health, capability, and lease checks. |

The current policy skips the repeated question for Moto G7
`android-6affcac615a281a2` for read-only inspection and reversible UI testing.
All unlisted devices require an explicit answer. Pairing or OS consent,
destructive changes, and high-load tests always need separate authorization.
A Connect answer or test-purpose label never grants those actions.

## Common Android calls

Device is an id or a unique name from `device-control device list` (one short
row per device, with the verbs it supports).

| The user wants | One call |
|---|---|
| Understand what a device can do, observe, and what's missing | `device-control device surface "<name>" --json` (add `--state` for a live read) |
| Screenshot (add `--home` for home screen) | `device-control device screenshot "<name>" [--home] --json` prints the saved PNG path |
| Short screen recording | `device-control device record "<name>" --seconds 8 --json` prints the saved MP4 path |
| Install an APK, open it and screenshot it | `device-control device install "<phone>" --apk /abs/app.apk --open --screenshot --json`, or `program-runtime library run device-control.check-app` |
| Open Netflix, YouTube, Settings or any app | `device-control device open "<name>" --app netflix --json` verifies foreground |
| Tap one control by label or id, no coordinates | `device-control device tap "<name>" --text "Sign in" --json` (or `--resource-id`, `--description`; exactly one) |
| Wake the screen or go Home | `device-control device screen "<name>" --operation ready [--home] --json` |
| Current state, or controls and labels | `device-control device state "<name>" --json`, or `semantics` |
| Observations and their exact acquisition | `device-control device observations "<name>" --json` |
| Watch state, semantics, logs, property, console/network live | `device-control device follow "<name>" --modality state --modality semantics`; add `--modality logs --package <pkg>` for an app log, `--modality property` for TV/receiver state, or `--modality console --modality network [--cdp <loopback-ws-url>]` for a debug-enabled WebView or local desktop browser |
| Installed apps and their storage locations | `device-control device applications "<name>" --json` lists packages with code and data-directory paths, foreground first |
| List bounded metadata or read a bounded file under app data | `device-control device app-data` / `app-data-file` through `run-as` |
| Query a discovered SQLite database safely | `device-control device app-data-query` runs one bounded read-only `SELECT`/`WITH` on the device through the pinned helper (`query_authority: "on-device"`, no host snapshot) |
| Change one app SQLite database safely | Stop the app first, hold a control lease, then `device-control device app-data-write <id> --package <pkg> --path databases/app.db --statement "UPDATE ..." --lease <token> --actor <actor> --confirmed [--expect-changes N] [--max-snapshot-bytes N] --json` (repeat `--statement` for an atomic DDL/DML migration; `--expect-changes` is single-statement only; `--stream` follows stage events). On Android it stages a pinned source-built SQLite helper in the app sandbox, runs the transaction as the app UID, keeps a pre-write backup in app data, verifies integrity before commit, and returns `write_authority: "on-device"`, `backup_path`, `rows_affected`, device-side hashes and an audit receipt. Observation-only leases and unconfirmed writes are refused. |
| Query a goal's free deterministic route before spending inference | `device-control device plan "<name>" --goal "open package:com.example.app" --json` |
| Execute a goal on the free deterministic route | `device-control device run "<name>" --goal "press down" --json`; `--dry-run` validates without actuating; a goal with no deterministic route is reported instead of guessed |

Test an Android app on a phone: the `install` row above does install, verify,
open and screenshot in one call. Permissions go through `device app` or a flow.

If a call ends in `capability_gap`, run the command in its `next_actions`.

## Capability and program reads

| Situation | Step |
|---|---|
| Unfamiliar target or first turn | `device-control device surface <exact-id-or-unique-name> --json`; read only the guide for the transport you choose, plus the returned `guidance`/`references` |
| Query the capability plane from a program | `program-runtime library run device-control.capabilities --input device=<exact-id-or-unique-name> [--input state=true]` |
| Enumerate step kinds or observation modalities | `StrategyService.ListOperations` / `StrategyService.ListObservations` (`device-control/substrate/steps`, `device-control/strategy/observations`), or `device-control strategy steps` / `strategy observations` |
| Tell whether this host can run a transport component and fix a gap | `StrategyService.ListComponents` / `ListActions` / `RunComponentAction`; CLI `strategy components --verify`, `strategy actions`, `strategy component-action <component> <action>` |
| Activate one known control without coordinates | `device-control device tap <exact-id-or-unique-name> --text\|--resource-id\|--description "<selector>" --json`; live accessibility first, verified visual fallback, exits non-zero unless the run passed |
| Get a goal done cheaply before inference | `device-control device plan` / `device run`; from a program `program-runtime library run device-control.run-goal --input device=... --input actor=... --input goal="..."` (never spends inference; returns `needs_observation` when no free route exists) |

Select capabilities per device/transport. Android TV Remote can supply
directional and media input without a frame; never retry screenshot requests on
a screenless transport. Use typed state where available. Use semantic targeting
first, visual anchors next. When semantic state is absent or truncated, use a
bounded fresh screenshot for visual planning if the display is awake and
unlocked. The `device-control.visual-plan` role is local-only by default;
remote inference requires explicit source, caller credential and consent grant.
Visual targets are resolved against a fresh frame before any lease-bound action.
Screenless, sleeping and locked displays do not use this fallback.
