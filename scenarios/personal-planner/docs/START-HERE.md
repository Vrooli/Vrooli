# Start Here — Personal Planner

Personal Planning covers the owner's goals, deadlines, manual work, lessons and
project sources; this checkout owns the Planner application. The broader context
is the [Personal Planning home](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.dc6m4yea535i).

## Current Work

The v4 Observatory redesign has landed (2026-12-18/19): the UI is
`ui/src/observatory`, the old UI is deleted, and the backend gained the
contracts v4 needed (composed Inbox, calendar feed and sources, day capacity
and slot suggestions, goal outlooks, weekly priorities, machine activity,
open URLs). The build record, decisions D1–D10 and remaining items are in
`.vrooli/work/personal-planner-redesign/BUILD.md`.

| Need | Source |
| --- | --- |
| Product reference | [source implementation plan](reference/source-implementation-plan.md) |
| Design contract | [DESIGN.md](../DESIGN.md) |
| Surfaces and IA | [concepts/EXPERIENCE.md](concepts/EXPERIENCE.md) |
| UI code, data flow, sync routes | [concepts/UI-ARCHITECTURE.md](concepts/UI-ARCHITECTURE.md) |
| Decisions | [internal/DECISIONS.md](internal/DECISIONS.md) |
| Known problems | [internal/PROBLEMS.md](internal/PROBLEMS.md) |

Preserve the journey the product exists for: private calendar, goals and work,
an accepted plan, recorded actuals, capacity and forecasts, an honest review.

## Source Authority

Drive is the living authoring and review workspace for Personal Planning.
The approved UI is the v4 Observatory redesign (Web Studio work
`personal-planner-redesign`). The product reference is the
[source implementation plan](reference/source-implementation-plan.md); its
phase sequence is history, not a queue. The earlier I18 acceptance pin was
`sha256:8ea48135bcbfd758c0ca08f4235ece3b32b6869b307bd2fd7214a96a46627783`.

Current navigation metadata was verified by the Drive coordinator on
2026-10-04; it is not a new accepted product revision:

- [Home](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.dc6m4yea535i)
- [Personal Planning context](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.rpgxvlyt4ku2)
- [Sources and workflow](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.je41dh43elpo)
- [Work history](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.1xfmqel5rzgc)
- [Retained originals](https://docs.google.com/document/d/1k9Ifow_SxI8dkh5SYYBFiEhHqrvZFlZe_2Eyq7Yl20M/edit?tab=t.0): all 31 original anchors retained.
- [Planner app design review](https://docs.google.com/document/d/1zRlVbD5tYa1XwjI2Xjoxqz7JQEhthmtztXGLVqGsY3I/edit): I18 wording and Resume navigation corrections do not approve unreviewed D1–D7 pixels.
- [Source and asset catalog](https://drive.google.com/file/d/1N5_k3NDPMR2-dpaeAR8aOmnJXgGHjTov/view): `source-and-asset-catalog.v0.7.json`, 150344 bytes, modified `2026-10-04T02:23:17.300Z`, SHA-256 `4a3ac115bb966a8a814c6b031748ddb34875697ce594887e8147dad260d1506b`.
- [Drive application receipt](https://docs.google.com/document/d/1ktzOFKj4CFDLCR7XMIbQiO34MR0EakeLVqtCa-WnH6U/edit).

The coordinator's observed START revision is
`AHj4eMTEAgfJzju8ZYooT7NGDwMsJQO9plZPseLFLZgk-nSctlbantLiDPVHqQHTCI2BaxV1hil9oTLaazDurLiN_u_kJVKxwNmN7Ire4A`.
These live navigation/catalog pins remain separate from immutable accepted
scope. R1 ingestion remains read-only; R3 writeback, household editing,
duplicate financial ownership, R2 statistical claims and unreviewed D1–D7
pixels are not added by this migration.

## Historical Scaffold Reference

The scenario was generated from the `react-vite` template. Its scaffold
(example domain, placeholder home, library shell) has been replaced; the
template's own guidance lives in `scenarios/template-manager/docs`. Do not run
initialization, orientation finalization or example removal again.

## Initialization Protocol

Initialization is complete. Gates 0–8 (scaffold health, charter, requirements,
domain map, dependency decisions, design decision, experience contract,
business stubs, first vertical slice, example removal, handoff) were passed
during orientation; their state is in `requirements/`, `experience/`,
`docs/manifest.json` and [internal/PROGRESS.md](internal/PROGRESS.md). For new
work, keep those artefacts current instead of re-running the gates.

## Architecture Rules

- Business logic belongs in `api/internal/<domain>/`; server engines own every
  figure the UI shows.
- Wire contracts belong in
  `packages/proto/schemas/personal-planner/v1/<domain>/`; regenerate under
  `flock /tmp/claude-1000/pp-protogen.lock make -C packages/proto generate SCENARIO=personal-planner`
  and verify with `make -C packages/proto verify-committed-gen`.
- UI and CLI translate; they own no business rules. In the UI, protos appear
  only in `ui/src/observatory/data`; components render view models.
- Domain schemas live next to the domain code; generated files are regenerated,
  never hand-edited (`ui/src/consts/strings.generated.ts`,
  `selectors.manifest.json`, `.vrooli/endpoints.json`).

Read [`concepts/ARCHITECTURE.md`](concepts/ARCHITECTURE.md) before changing
structure, [`concepts/UI-ARCHITECTURE.md`](concepts/UI-ARCHITECTURE.md) before UI
work, and [`internal/TESTING.md`](internal/TESTING.md) before adding tests.

## Replacing The Example Domain

The template's `notes` example domain is gone; the procedure below is how a
new domain joins. Use plural package names and PascalCase for components and
Go exported names.

1. Add proto messages and a service under
   `packages/proto/schemas/personal-planner/v1/<domain>/`, then run
   `make generate` from `packages/proto`.
2. Add `api/internal/<domain>/` with `types.go`, `repository.go`,
   storage implementation, `service.go`, `schema.sql`, `schema.go`,
   tests, and co-located mocks.
3. Add `api/handlers/<domain>/` with a thin generated Connect handler,
   `module.go`, conversion helpers if needed, endpoint descriptors, and
   tests.
4. Register the domain schema/endpoints in
   `api/internal/modules/registry.go` and mount the module in
   `api/main.go`.
5. Declare the domain's commands in `cli/manifest.json` (each bound to a
   `connect-rpc` `service`/`method` with an `architecture.primitive`, or
   listed in `omitted[]`), then wire the handlers as cli-core primitives
   (`cliapp.ProtoList`/`ProtoMutation`/`ProtoOperational`) via
   `cliapp.LoadFromManifestPrimitives` in `cli/domains/<domain>/register.go`
   and register the group in `cli/domains/domains.go`. Building each command
   with its declared primitive is what earns *verified* L4 command-architecture
   maturity (cli-health verifies the evidence against the declaration).
6. Run the scenario's endpoint generation (`make endpoints`) after wiring
   the domain; it regenerates `.vrooli/endpoints.json` and cross-checks
   every Connect endpoint against `cli/manifest.json` (bound or omitted).
7. In the UI, add the hooks in `ui/src/observatory/data/<area>.ts` (a thin
   client in `ui/src/api/` only for REST edges), pure logic in
   `observatory/model/`, components in the owning page or overlay, strings in
   en, ar and ja, and tests on the rig `observatory/testing/rig.tsx`.
8. Run string/code generation as needed, then run `make test`.

If the domain needs opaque binary uploads, keep bytes on a REST multipart edge
and keep metadata proto-typed.
