# Device Control runtime assets

## Retain a running variant

A retained scenario release contains the API, the built UI, the Playwright
sidecar, reviewed settings and the [verification worker](../verification/README.md). The
[release declaration](../.vrooli/runtime-release.json) selects paths per
variant. An instance with a separate source tree uses its own declaration.

Keep the instance healthy and its sources stable during capture. From the
repository root, use a variant that the lifecycle owner already built.

```sh
make -s -C scenarios/device-control retain-runtime VARIANT=convergence \
  RUNTIME_SOURCE="$PWD/tmp/device-control-convergence" > "$receipt"
```

Set `receipt` to a private new file. Omit `RUNTIME_SOURCE` for the canonical
scenario. The command stages built artifacts in a private temporary directory.
The driver's existing compiler locates server imports. Staging follows their
installed pnpm links, including peers and aliases, and preserves relative
paths. The lifecycle owner captures the declared files, validates the Node
graph and interpreter, and verifies the saved release. The temporary tree
is removed on exit. The command leaves launch state and release selection
unchanged. Durable copying can take several minutes on a busy disk.

Staging copies the reviewed `.vrooli/config.schema.json` and numeric or
boolean overrides in `.vrooli/config.json` to `settings/` in the retained
runtime. It rejects host-specific path overrides and schema drift. The
browser supervisor and worker resolve those two files relative to the
captured API. A missing file fails startup even when a checkout is present.
Older releases without the files keep their original binaries. Build a new
release to qualify this policy. The interactive driver keeps its lifecycle
Node binding. Verification uses a separate pinned interpreter.

For a dedicated rental, follow the [checkout worker procedure](../verification/DEDICATED.md).
The ordinary runtime's `verification_require_lease` option restricts local
admission only. The dedicated build runs without the UI, interactive
driver or workspace state.

The JSON receipt identifies the source, build, variant, pinned Node runtime
and release. To recheck a receipt, use the same instance name and its
release ID. Pass the retained runtime directory directly to recheck the
worker and the interactive driver's video encoder.

```sh
vrooli scenario verify-runtime device-control@convergence "$(jq -r .ID "$receipt")" --json
go run ./scenarios/device-control/verification/assets/stage --verify-only --recording \
  --variant convergence --out "$(jq -r .RuntimeDir "$receipt")"
```

To exercise the exact retained browser and interpreter, run the installed
client qualification against this release. Use a new output directory.

```sh
make -s -C scenarios/device-control verification-qualify VARIANT=convergence \
  RELEASE_ID="$(jq -r .ID "$receipt")" OUT="$PWD/tmp/retained-qualification"
```

The test verifies the release through lifecycle, copies its settings and
worker assets, then exercises the current Go test server and installed
client with the verification worker’s pinned Node interpreter. The corruption and missing
settings tests change only temporary copies. A rental-only release gets
a synthetic deadline confined to this test. The release stays untouched.

Successful verification covers the stored bytes and launch bindings.
Recovery still needs a lifecycle restart rehearsal with a compatible state
contract, data and host dependencies. This procedure never selects or
starts a release.

## Prepare verification assets

On a Linux x64 builder, [provision the verification runtime](../verification/README.md#provision-the-worker)
before capturing a release. The [asset stager](../verification/assets/stage/main.go)
checks the [compiled pin](../verification/assets/assets.go), then copies
the exact verified Chrome headless shell, Playwright core, Node, axe and
UI Health capture probes into `verification/runtime/{variant}`. The shared
browser closure digest covers installed file paths, modes and bytes.
Retained verification never consults the developer checkout or browser cache.
The [reviewed Playwright encoder](../verification/README.md#browser-video)
travels with the interactive driver in `playwright-driver/dist/{variant}/ffmpeg-1013`.
Staging performs no acquisition or automatic pin changes.

For the official release and advisory check, two-buyer rehearsal and planned
updates, use the [operator review](../verification/DEDICATED.md#review-a-new-runtime).

## Transfer interactive desktop browser assets

The desktop build shares the verified runtime with the interactive driver.
Deployment Manager reads the [service manifest](../.vrooli/service.json)
and adds one asset directory, `resources/managed-browser`, to the generated
bundle. The API starts the driver on a dedicated port using the included
Node executable. The driver digest also covers the encoder, license and
notice in `driver/dist/ffmpeg-1013`. Check the [distribution requirements](../verification/README.md#distribution-review)
before release. The packaged runtime works offline after staging.

Use a Linux x86-64 build workspace. Provision the inputs described above,
install the scenario dependencies through setup and build in a clean output
directory. From the repository root run the following commands.

```sh
(cd scenarios/device-control/ui && pnpm run build)
make -C scenarios/device-control desktop-assets desktop-verify
scenario-to-desktop pipeline run device-control --platforms linux \
  --deployment-mode bundled --location-mode staging --update-provider none \
  --stages bundle,preflight,generate,build,smoketest --json
```

Pass the returned ID to `scenario-to-desktop pipeline wait <id> --timeout 1200 --json`.
Review each stage and its evidence. Preserve the previous output before
rebuilding. The stager refuses an existing destination and publishes a new tree
only after it verifies the files, mode bits, runtime pin and driver entry point.
Transfer the complete verified desktop artifact using the normal release
channel. Keep its checksum and the release authorization together.

For interactive browsing the host must support Chromium sandboxing.
When user namespaces are unavailable the launcher can use a root-owned,
setuid system helper at a supported system location. It checks the helper and
its parent directories. It will fail to launch if neither mechanism is usable.
The verification worker has [additional host requirements](../verification/README.md#desktop-requirements).
Desktop packaging and update support for other operating systems still
require qualification. A local staging result grants no release approval.

## Check a Linux AppImage offline

Use the absolute AppImage path and SHA-256 from the reviewed build record.
This opt-in check runs an existing package. No scenario or build pipeline
needs to be running. In addition to the scenario's development dependencies,
the test host needs Bubblewrap with namespace support, Python 3, Node,
`xvfb-run`, Xvfb, xauth, `dbus-run-session`, `gnome-keyring-daemon`,
`secret-tool` and a working Chromium sandbox.

From the repository root, with `app` set to the absolute path and `digest` to
the 64 lowercase hex digits from the build record, run the following.

```sh
cd scenarios/scenario-to-desktop/api
DEVICE_CONTROL_APPIMAGE="${app:?select an AppImage}" \
DEVICE_CONTROL_APPIMAGE_SHA256="${digest:?supply the build SHA-256}" \
go test -mod=readonly -count=1 -v ./target -run '^TestDeviceControlAppImageOfflineBrowser$'
```

Optionally set `DEVICE_CONTROL_APPIMAGE_EVIDENCE` to a fresh private directory
for screenshots. The test uses a private virtual display, an empty profile and
a disposable Secret Service. Its only website is a loopback fixture. It opens
a managed browser through Studio, checks real keyboard and pointer input,
verifies typed text is redacted, then records a separate click and approves
one replay. After quitting and relaunching, it checks that the saved browser
returns in observer mode. It also checks the fixture's exact request sequence
and removal of the private package state.

On a regular Linux desktop, managed profiles require a running Secret Service
and `secret-tool`. If Studio reports an unavailable credential store, unlock
the desktop keyring and retry using the same profile.
