# Optional Advanced host setup

Advanced setup is an optional catalog and a small set of typed changes. The
default installation stays small: nothing here runs, downloads or installs
until a person opens it and explicitly approves one reviewed change.

## One read model for tools, shared parts and safeguards

`HostService.ListHostCatalog` returns rows for:

- **tools** from the embedded tool owner (`internal/tools` manifests exposed by
  `internal/hostreq`), including `portable_ffmpeg`
- **safeguards** from the embedded safeguard owner (`internal/safeguards`)
- **shared parts** from the resource manifest/catalog owner
  (`internal/resources/catalog` `ManifestAnatomy`), reading only installed
  `resources/*/resource.json` manifests through the resource manifest owner's
  validation. That projection is privacy-safe and declaration-only: no runtime
  environment, source, build output or secrets are copied, and no separate
  snapshot is embedded.

Because tools and safeguards come from compiled embedded manifests, a packaged
install with no checkout still has a truthful list. Shared-part descriptions
are available when the packaged catalog carries their installed manifests;
missing or invalid manifests are reported in `catalog_note` and no rows are
invented. Unchecked shared parts report `not_known`, never a claim that they are
installed, absent or enabled.

Each row carries its observed state, plain language, risk/privilege/bundling,
declared platforms, a cost state (`cost_known` plus measured bytes when known,
and an always-present `cost_note`), `actionability`, and only the operations a
real owner supports:

- `PORTABLE_MEDIA` for the single optional FFmpeg + FFprobe pair
- `SAFEGUARD_CONFIG` only for a selected safeguard whose existing
  `PatchHostSafeguardConfig` path accepts a schema
- nothing for system tools and shared parts; those rows explain where changes
  actually happen instead of offering a general system installer

`ListHostRequirements` and its existing fields are unchanged for current UI
consumers.

## Portable FFmpeg + FFprobe

The optional pair is one typed change through the shared portable-media owner
(`internal/tools/ffmpeg` and the `hostapp.Service` seam). It targets Windows x64
in this release, uses a versioned user-only folder, preserves existing system
installs, and never changes PATH, the registry or elevation.

1. `PlanPortableMedia` is a read-only review. Its source is either the
   owner-pinned HTTPS archive (default) or an exact local zip whose bytes and
   length match the pinned identity. A local archive path is private input: it
   is never returned, logged or put in errors. The response carries plan costs,
   license, retained files, risk and an immutable `review_sha256`.
2. `ApplyPortableMedia` requires `approve=true` and the exact review digest.
   Before any write it recomputes the plan with the same source and exact
   archive path and refuses a changed path, changed bytes, changed host state or
   stale digest. Drift and unmanaged roots are never overwritten or adopted.
   Applying an already-present verified copy makes no file changes.
3. `RecheckPortableMedia` independently inspects the managed root and reports
   whether both ffmpeg and ffprobe are verified.
4. Removal is the same twice-reviewed path with an explicit
   `operation=PORTABLE_MEDIA_OPERATION_REMOVE` (the default remains install).
   Removal plans take no source or archive path; unknown operations and
   conflicting source/path input are refused. A removal plan returns
   `action=remove` with its own fresh `review_sha256` and reports no download or
   install bytes (`cost_known=false`). Applying removal requires `approve=true`
   with that removal digest, never an installation digest, verified human input
   on the local host, and a fresh recomputation of the removal plan before any
   unlink. The response is `status=removed`; the returned status reports the
   honest post-removal `missing` state. Only exact pinned files plus the current
   receipt are removed; extra, modified, linked, unrelated, and system files are
   preserved, and no PATH or registry change occurs.

On other platforms the portable row is `not_applicable` with no operation and a
short explanation; it never urges an unsupported install. Planning and applying
are local-only and require the existing verified-human + write-capability
boundary; listing and recheck stay reads.

The onboarding adapter calls the shared `internal/tools/ffmpeg` owner directly
and resolves the owner home through the existing `internal/config` boundary; no
extra host wrapper sits between them.

## Tests

Focused backend tests use isolated fixtures and typed clients:

```bash
cd scenarios/vrooli-onboarding/api
GOMAXPROCS=2 go test ./internal/hostcatalog ./internal/permissionowners ./handlers/host ./internal/authz -count=1
GOMAXPROCS=2 go test ./internal/server -run 'TestHostCatalog|TestV2HostRequirements|TestConnectReference|TestEndpointContract|TestEveryDeclaredMutationRoute' -count=1
```

No test executes ffmpeg/ffprobe, downloads an archive, elevates, or changes the
real host.
