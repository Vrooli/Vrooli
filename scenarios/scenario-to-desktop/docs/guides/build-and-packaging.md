# Build & Packaging Checklist

Centralize prerequisites and failure points before cutting installers.

## Prerequisites
- **UI build present** in the target scenario at `ui/dist` (Scenario Inventory now validates this).
- **Node 18+** and **npm** available for `platforms/electron`.
- **electron-builder** bundled via template dependencies (no global install required).
- **Wine (Linux → Windows builds)**: provide working host Wine; see `docs/guides/wine-installation.md`.

## Private Linux inputs

A single-platform `development-local` build in staging can reuse the
resource release in the scenario’s cache under
`private-resources/<platform>`. An explicit resource artifact root takes
precedence. Production releases require their own reviewed inputs.

For Web Console on Linux x64, prepare the pinned cloudflared bytes from
the repository root. This example uses the default storage root.

```sh
go run ./cmd/vrooli-dist --resource-artifacts --resource cloudflared \
  --platform linux-amd64 --root "$PWD" \
  --out-dir "$HOME/.vrooli/cache/vrooli/scenario-to-desktop/private-resources/linux-amd64"
```

The resolver checks release provenance, file sizes and SHA-256 pins.
The distributor can reuse an already verified uncompressed service binary
when both the acquisition and executable pins match. A mismatched file
never counts as a cache hit.

Embedded UI services need their built `dist` directory. Development
dependencies are excluded. The generated catalog includes the root app
and each embedded peer's declarative service manifest. Discovery-only
peers keep their own manifests. For Device Control, follow the
[managed browser and host tools instructions](../../../device-control/bundle/README.md)
to stage and verify the browser runtime, Android and media tools.

Deployment Manager selects shared runtime readiness for private Linux
builds. The installed app and unsigned private preflight then both wait for
critical services. Serial startup, signed builds, publishing and production
keep full preflight checks. The build receipt distinguishes services that
failed (`unavailable`), services still starting when the check ended
(`starting`) and skipped services (`deferred`). The builder still verifies
artifacts needed only by optional peers with `startup_policy: ignore`.
The runtime defers those peers’ managed services until setup. A service
needed by any active dependency must start. For example, Web Console can
start without a phone tunnel. Private packaging does not configure a tunnel
or provide a connector credential.

The [private installer workflow](../../../deployment-manager/docs/workflows/desktop-deployment.md#try-a-private-linux-installer)
uses the exact completed job. The builder checks the retained AppImage
against its recorded digest before reporting availability and again before
streaming. The inspection and download endpoints require a verified
`scenario-to-desktop:read` capability.

## Build Commands (inside generated `platforms/electron/`)
- Dev: `npm run dev`
- Current platform: `npm run dist`
- Targets: `npm run dist:win | dist:mac | dist:linux | dist:all`
- Debug unpacked Windows build: `npm run dist:win:debug` then run from `dist-electron/win-unpacked/`.

## Microsoft Store and Mac website packages

Regenerate the Electron project first. These commands live in the generated
`platforms/electron` directory. Use a different, new output directory for each
attempt, outside the staged app. A successful local check does not submit an
app, attest to a store decision or open the shop.

### Windows x64

On Windows with the Windows SDK's MakeAppx.exe on PATH, run
`npm run store:stage:win`. It produces an unpacked application and a sibling
`.store.json` file binding the app ID and version to the archive fingerprint.
Keep those together. The ordinary NSIS installer and builds made with Wine
cannot satisfy this preflight.

Use the identity, publisher and publisher display name from the same Partner
Center reservation. The assets folder must contain three branded PNGs named
`StoreLogo.png` (50 × 50), `Square44x44Logo.png` and `Square150x150Logo.png`.
The local profile contains public package metadata only. For example, save
the following as `store-win.json` after replacing the sample values.

```json
{
  "shop": "win",
  "source": "dist-electron/win-unpacked",
  "assets": "assets/store",
  "identity": "Example.ReservedName",
  "publisher": "CN=Example",
  "publisherDisplayName": "Example"
}
```

```sh
npm run store:check -- store-win.json
npm run store:pack -- store-win.json output-win
npm run store:verify -- output-win
```

The packer validates the executable architecture, archive, version and PNG
headers, constructs a full-trust desktop manifest and runs MakeAppx. The
result is an unsigned `package.msix` for the operator's first submission.
Have the operator review the restricted capability and complete Partner Center.
The Store owns updates for packaged installs. Certification and a clean-PC
installation must be checked separately.

### Mac with Apple silicon

Use a generated project with Mac signing configured and
`entitlements.mac.plist` prepared. On the authorized Mac, run
`npm run store:stage:mac`. The staging build requires a signing identity and
enables hardened runtime. It disables automatic submission to Apple. An
authorized signing owner must obtain and staple the notarization ticket before
the local package check. Keep credentials out of the profile.

Save a profile such as `store-mac.json` with the actual app path and team.

```json
{
  "shop": "mac",
  "source": "dist-electron/mac-arm64/Example.app",
  "team": "ABCDE12345"
}
```

```sh
npm run store:check -- store-mac.json
npm run store:pack -- store-mac.json output-mac
npm run store:verify -- output-mac
```

The local checks read the bundle identifier and version, verify the arm64
binary, inspect the Developer ID signature and team, and require hardened
runtime, staple validation and Gatekeeper acceptance. A failed check stops
packaging. The output is a website download called `package.zip`. The Mac
App Store uses a separate distribution process. Check an actual quarantined
download on a fresh Mac before drawing conclusions about the customer experience.

If Gatekeeper explicitly rejects the signed application, `store:pack` exits
with a failure and writes only `refusal.json` in the new output directory.
The `gatekeeper_refused` report identifies the inspected main executable by
byte count and SHA-256. The `main-executable` label keeps its path private.
The checks list includes `stapled` only when staple validation passed.
A failed staple check alone or an unavailable assessment produces no report.
Resolve the failed checks and pack again into a new directory. Run
`store:verify` only after successful packaging.

### Record the checks in Nashira

Check returns `inputs_checked`. Successful packaging emits `receipt.json` with the
`vrooli.desktop-package.v1` schema and `local_only` status. Verify compares
the adjacent artifact's byte count and SHA-256 with the report. It cannot
establish who supplied those bytes.

Open the Windows or Mac shop, choose the report, inspect the version and
fingerprint and import it. The equivalent authenticated operation is
`POST /api/v1/shops/{shop}/packages?app={scenario}&version={version}` with
the JSON report as the body. GET on the same path reads the latest import,
optionally filtered by version. An absent report returns `unverified`.
The import rejects mismatched identities, incomplete check lists, conflicting
metadata and public status claims. Only report metadata is transferred.
A report never changes approval, shopper or public availability records.

The focused test uses fixture files and simulated native tool responses.
Run `node --test templates/vanilla/scripts/__tests__/store-package.test.cjs`
from the scenario root. Native packaging and provider review require separate
verification on the respective platforms.

## Common Issues
- **App won’t start (Windows)**: run the unpacked exe from PowerShell to see logs; see `docs/guides/debugging-windows.md`.
- **Wine not found**: use control-plane-owned host setup, or build on Windows; see `docs/guides/wine-installation.md`.
- **No icon in .exe**: ensure the `afterPack` hook and rcedit/Wine are available; rebuild after fixing Wine.
- **Cannot reach server**: verify proxy URL, firewall, or SSH tunnel; thin clients require the remote scenario to be running.

## Outputs & Paths
- Installers: `dist/` (MSI/PKG/AppImage/DEB; legacy EXE/DMG if configured)
- Unpacked builds: `dist-electron/<platform>-unpacked/`
- Telemetry: `deployment-telemetry.jsonl` under OS user data (see `docs/reference/telemetry.md`)

## Optional managed renderer packs (development-local)

For a private Linux/amd64 bundle, the release assembler can package the exact
managed Blender and FFmpeg/FFprobe profiles already installed for the current
Vrooli user. It does not download tools or accept arbitrary paths. The source
tool must be present in the install ledger and pass the profile owner's complete
tree and fixed-probe checks. Use a fresh output directory because artifact
publication refuses to overwrite existing packages:

```bash
ROOT=/home/matthalloran8/Vrooli
RELEASE_DIR="$ROOT/scenarios/device-studio/docs/internal/goal/evidence/E7/desktop-private/renderer-release-1"
cd "$ROOT"
go run ./cmd/vrooli-dist --root "$ROOT" --out-dir "$RELEASE_DIR" --renderer-profiles blender,ffmpeg-video
go run ./cmd/vrooli-dist --verify-release-manifest --release-artifact-root "$RELEASE_DIR" --trust-mode development-local
```

The selector accepts only `blender`, `ffmpeg-video`, or both. The resulting
release-v1 manifest binds each package tree digest and role. `development-local`
verification is unsigned and non-promotable; it is useful for the private
desktop staging path but does not grant redistribution rights or qualify another
host/platform. Select the same finite IDs in the desktop pipeline with:

```bash
scenario-to-desktop pipeline run device-studio \
  --stages bundle --platforms linux --location-mode staging \
  --tool-artifact-root "$RELEASE_DIR" \
  --renderer-tool-profiles blender,ffmpeg-video \
  --artifact-trust-mode development-local
```

The pipeline still needs the scenario's valid Electron bundle manifest and a
supported Linux target. Do not call package assembly proof a completed
private-app or offline-render qualification.

For embedded scenario peers, package assembly stages each peer's declared build
source and UI/assets through a temporary read-only source overlay; it does not
copy a peer working tree into the root scenario. The immutable resource plan
walks the same local `embed`/`either` closure and admits required active peer
resources through the configured artifact trust gate. A missing required peer
source or required resource artifact fails the build with its owner-path error.

## Tests
- Run scenario tests from repo root: `make test` or `vrooli test help` for options.
- UI/unit tests live under `ui/`; API/CLI tests under `api/` and `cli/`.


## Generator freshness and authoritative source profiles

Before consuming the compiled template generator, run the owner read operation:

```bash
cd scenarios/scenario-to-desktop/templates/build-tools
node write-build-stamp.js --check
```

This verifies the recorded input hash/schema and a regular compiled generator
entry without writing, rebuilding, installing or generating output. The existing
build command still writes the stamp after TypeScript compilation. Missing,
invalid or stale inputs fail with the governed setup instruction. The input
contract includes non-test TypeScript, package/tsconfig and the stamp producer
itself; dist/node_modules/test sources are excluded. JS producer and Go verifier
use the same byte-ordered path/content framing. Run `test:stamp` for isolated
read-only/stale-input regressions; the normal build-tools test entry includes them.
A valid input stamp is a freshness check, not a native packaging/release verdict.
The build-tools lockfile is tracked through an exact root `.gitignore` exception;
normal scenario setup runs `npm ci --prefer-offline --ignore-scripts` before the
build so a clean checkout installs the same dependency graph.

### Programs an app installs on other computers

Some apps put a small program on another computer. Compute Manager's watcher is
one. An installed app has no source to build it from, so packaging builds it for
every kind of computer it runs on, whichever platforms are being packaged. The
list is `packages/platform-go/managedservice`: a row with `Carried` names the
folder, the Go package and the targets.

Packaging stops if one of them can't be built, or if the app has no service to
hand them out. The staged `bundle.json` names each file under that service's
`assets`, so the installed app refuses to start the service without them.

### Bundle Device Control

Follow the [Device Control staging procedure](../../../device-control/bundle/README.md#transfer-interactive-desktop-browser-assets).
The generated bundle takes its service definitions from the scenario.
Device Control packages the driver, Node and verified browser under one
asset root. Confirm that the target host supports sandboxed launch and the
[local verification worker](../../../device-control/verification/README.md#desktop-requirements).
Select the platform for which the staged assets were verified.
The [Linux AppImage guide](linux-appimage.md) covers first use, reopen,
private extraction on hosts without FUSE and focused launcher validation.

The standalone Device Control shell serves its UI on its own loopback port.
The shell uses that URL even when custom-scheme optimization is requested,
because the original requesting frame must be available to the main process.
A child frame, different origin or reused request cannot open the private
browser channel. The supervisor forwards each admitted request to the
installation's own personal-browser socket. The live development instance
and a second installation use different sockets.

Run the renderer check on a Linux builder with Electron dependencies installed.
From `scenarios/scenario-to-desktop`, choose a fresh private output directory
for `OUT` and run the following commands.

```sh
templates/vanilla/node_modules/.bin/esbuild templates/vanilla/runtime/device-control-renderer.ts --bundle --platform=node --outfile="$OUT/renderer.cjs"
export DEVICE_CONTROL_TEST_RENDERER="$OUT/renderer.cjs"
export DEVICE_CONTROL_TEST_ELECTRON="$PWD/templates/vanilla/node_modules/electron/dist/electron"
(cd runtime && xvfb-run -a go test . -run 'TestDeviceControl(Electron|Renderer)')
```

The check uses a private API fixture. Native packaging, update and clean-host
qualification still need a verified browser inventory on each target.

New generation build-status artifacts retain `derived_config_sha256` for the exact
temporary JSON bytes and `derived_config_status=ephemeral-not-retained`. The worker
removes that temporary file after generation.
The digest remains diagnostic evidence on successful and failed attempts. It does
not store arbitrary feature/native-extension/signing inputs, recover their values
or promise full reproduction. No neighboring profile is automatically asserted to
be the source. A generic typed input reference remains future work.
Existing historical records are not rewritten or represented as newly qualified.

## Bounded external experiments

Use `prompt-manager skill read local-experimentation` and `performance-health`.
For confirmation, reuse hash-pinned built artifacts first; rebuilding is not
required for every measurement. Record the source, compiled entrypoint, bundle,
tool/runtime identities and profile settings. Prepared source may differ from
old compiled output: rebuild both comparison profiles from identical inputs in
that case, and keep the old artifact as a separate calibration.

When a source experiment needs a build, copy the minimum prepared source,
bundle and already-installed approved toolchain into a task-owned directory
outside the checkout. Verify independent files and dependency closure through
Scenario Dependency Analyzer; acquire anything missing through that owner.
Do not run package-manager installs in the experiment. Copy `node_modules` as
independent project files: Electron Builder can silently omit transitive modules
when the whole directory is a symlink, even inside the experiment. Check archive
contents and dependency-resolution warnings before accepting a package. A copied
Go entrypoint needs module-graph metadata as well as compiled-package sources;
retain both inventories and build with downloads disabled. An already-prepared
TypeScript/Electron Builder fixture can invoke its copied tools directly:

```bash
node node_modules/typescript/bin/tsc --project tsconfig.json
node node_modules/electron-builder/cli.js --linux AppImage --publish never --config experiment-builder.json
```

Derive the builder configuration from the fixture's existing build settings.
Point `electronDist` at an independently copied, version-matched existing Electron
archive and retain its SHA-256; this avoids an implicit runtime download.
For an unsigned JavaScript-only fixture, `npmRebuild: false` and
`afterAllArtifactBuild: null` can suppress native rebuilding and release signing
in both profiles. These are declared experiment differences, not release settings;
native dependencies need their owning build route. Retain the exact configuration
and commands. Do not add a service or wrapper merely to run these tools.

Preview each measurement with `performance-health packaged capture --plan`.
Name the reference journey and compiled strategy/toggles explicitly. Count every
batch's discarded warmup and protocol/demo starts, including failures. Run builds
and tests outside measurement windows. Let the existing Desktop owner execute
and cancel captures; verify exact processes, temporary installs and capacity
release, and inventory retained media/scratch. A successful scratch build is not
production integration or strategy certification.

## Fast screening of an existing artifact

Use the existing `SmokeTestService.StartSmokeTest` Connect API when a pinned
artifact needs a startup and journey check without the measured capture's two
60-second resource windows. It uses the same smoke runner, recorder, journey,
status store and cancellation owner. It does not rebuild or install dependencies.
There is no standalone CLI leaf for this API.

Send this request through the normal caller-authenticated client to
`/vrooli.scenario_to_desktop.v1.domain.SmokeTestService/StartSmokeTest`:

```json
{
  "scenarioName": "hello-desktop",
  "artifactPath": "/absolute/path/to/frozen.AppImage",
  "recordDesktop": true,
  "deploymentMode": "bundled",
  "journeyId": "hello-desktop"
}
```

Use `proxy` with an explicit `proxyUrl` only for an external-server target.
Omitting mode preserves the legacy target behavior. Use explicit bundled mode
for a bundled experiment; do not substitute a live Tier 1 service. Recorded runs
use a job-owned profile; cold measured stages use separate children of that root.
The owner removes the profile root on exit, including failed or cancelled runs.
On Linux, a short job root also supplies child `TMPDIR`, so AppImage extraction
is removed with the profile. The executor checks both launch markers and owned
executable/working-directory paths when a child sanitizes its environment.

Retain `smokeTestId` before waiting. Read `GetSmokeTest` with that ID and keep
the terminal status, journey review, artifact hashes, recording and startup
traces. The status includes `deploymentMode`, `screenContentSource` and
`processLifetimeChecks` from the existing owner state. Require a nonempty
session ID, passing check and no remaining PIDs for each attempted stage.
Application failure and cleanup success are separate; an unstarted demo needs
no cleanup receipt. Missing receipts remain unknown.
These are harness cleanup checks, not proof that the application's own shutdown
stopped every service. Historical marker-only receipts do not gain stronger
coverage when the current owner is upgraded.
The job outlives the initiating HTTP request. At the declared deadline,
call `CancelSmokeTest` with the same ID and verify terminal status and exact
process/display/profile cleanup. A successful cancellation response only means
cancellation was requested.

One recorded smoke normally starts protocol and demo once each, with no owner
warmup. This route is diagnostic screening; it does not establish cold/warm
comparability, idle CPU, steady PSS or reliability. Confirm selected candidates
through Performance Health using unchanged artifacts and metric definitions.

## Desktop target platform matrix

Bundle packaging accepts a finite OS and architecture matrix:

| Canonical key | OS | Architecture |
|---|---|---|
| `linux-amd64` | Linux | x86_64 |
| `linux-arm64` | Linux | ARM64 |
| `darwin-amd64` | macOS | x86_64 |
| `darwin-arm64` | macOS | ARM64 |
| `windows-amd64` | Windows | x86_64 |
| `windows-arm64` | Windows | ARM64 |

Aliases such as `linux-x64`, `macos-aarch64`, and `win-amd64` normalize to a
canonical target. A bare OS key selects the build host architecture. Binary
resolution matches both OS and architecture aliases; it does not borrow a
different architecture's artifact.

Before any bundle output is changed, the packager checks every selected target
against each service. A service needs an available matching binary or a
nonempty source-build declaration. Unsupported cells fail with the target,
service, and reason; an existing bundle is left untouched by this preflight
failure.

For a service with a Go build declaration, packaging always runs the Go
build. Go can reuse its build cache. An existing file at the manifest path
cannot bypass the current source, distribution flags or native runtime
settings. If the build fails, packaging stops. Standalone projects outside
a Vrooli checkout keep their own linker settings.

Each successful package includes `platform-matrix.json` at the bundle root. It
lists all six target cells, service disposition, and whether each selected
runtime/service artifact was staged, with paths relative to the bundle. Selected
cells say `built` and `bundled: true` only after the package operation stages
them successfully. Unselected cells report manifest prebuilt availability,
configured source-build fallback, shared UI, or unsupported service state; they
do not claim that an unselected target was built. The matrix covers service
binaries and the desktop runtime. Resource payload compatibility remains
reported by the separate resource deployment plan.

## Web Console release candidates

The stable Linux x64 route builds a bundled AppImage. The historical
`web-console/staging` profile remains a staging archive and cannot select
this route. The website’s external-server desktop entry is specific to
Landing Page Business Suite.

1. Select a source commit that includes Web Console’s UI lock and
   `ui/desktop/electron-lock.json`. This second file is the npm lock for
   the generated Electron wrapper. Refresh it when the template dependency
   set changes, then review and commit the new lock with the app source.
2. Prepare the immutable Scenario to Cloud source release at that commit.
   The desktop builder checks the source archive digest and obtains the
   runtime and embedded peer sources from a separate checkout at the exact
   revision. Before UI or desktop packaging, it verifies that checkout's
   declared Go build owners, CLI, embedded peers, shared repository and
   desktop runtime resolve offline without missing imports or assets. The UI
   package, locks and service declaration must agree.
3. Supply required production release directories through
   `VROOLI_RESOURCE_ARTIFACT_ROOT` and `VROOLI_TOOL_ARTIFACT_ROOT` on the
   builder. These paths select inputs only. Production verification still
   checks the resource plan and signatures. Keep the Deployment Manager
   manifest exporter aligned with the candidate revision and renderer.
4. The builder resolves resources, packages services, runs preflight and
   generates a fresh wrapper. A missing peer, stale renderer or incompatible
   lock stops preparation. The candidate owner signs the resulting AppImage
   with the reviewed managed Linux key and retains the exact bytes and
   detached signature in custody. A retry of the same intent reuses that
   object. Publication remains a separate release decision.
