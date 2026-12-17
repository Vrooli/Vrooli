# Build & Packaging Checklist

Centralize prerequisites and failure points before cutting installers.

## Prerequisites
- **UI build present** in the target scenario at `ui/dist` (Scenario Inventory now validates this).
- **Node 18+** and **npm** available for `platforms/electron`.
- **electron-builder** bundled via template dependencies (no global install required).
- **Wine (Linux → Windows builds)**: provide working host Wine; see `docs/guides/wine-installation.md`.

## Build Commands (inside generated `platforms/electron/`)
- Dev: `npm run dev`
- Current platform: `npm run dist`
- Targets: `npm run dist:win | dist:mac | dist:linux | dist:all`
- Debug unpacked Windows build: `npm run dist:win:debug` then run from `dist-electron/win-unpacked/`.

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
