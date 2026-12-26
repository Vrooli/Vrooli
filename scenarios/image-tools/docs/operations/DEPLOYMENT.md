# Running Tarazed and checking a desktop package

The Vrooli scenario is `image-tools`. Tarazed is the name on the window and installer. The desktop builds described here are unsigned, private engineering builds. No shop, public download, update channel or support inbox is enabled by this procedure.

## Run the Vrooli installation

Use `make -C scenarios/image-tools start`, then `vrooli scenario wait image-tools`. The lifecycle supplies the Go API and UI ports. The API owns the SQLite catalog and files under the storage resolver. The browser uses the UI proxy. The CLI remains available on the Vrooli installation.

A home installation opens without signing in. Everyone who can reach its loopback listener can act as the owner. Keep it off public interfaces. See [Home, shared installations and Guest view](../reference/configuration.md#home-shared-installations-and-guest-view) before granting access from another computer. Phone access uses the authorized connection to this installation. A separate mobile app and a hosted service are outside this build.

Follow the [runbook](RUNBOOK.md#start--stop--status) to check that the replacement actually reached the browser and the service. Keep recording bundles available for comparison.

## Build a private desktop package

Use a Linux x64 build host with Go, Python 3.11 or later, pnpm, Node, npm and the installed Image Tools UI and scenario-to-desktop template dependencies. The Windows build also uses Wine and 7-Zip. Run with a desktop session or an isolated virtual display. The build checks the target prerequisites using `scenario-to-desktop`. Electron and its build tools may need to populate their package caches.

From the repository root, choose one build.

```sh
make -C scenarios/image-tools desktop-check DESKTOP_PLATFORM=win
make -C scenarios/image-tools desktop-check DESKTOP_PLATFORM=mac
make -C scenarios/image-tools desktop-check DESKTOP_PLATFORM=linux
```

Prefix the command with `xvfb-run -a` on a headless Linux builder. The command prints a private temporary output directory. Each target gets its installer and `SHA256SUMS`. From the target directory run `sha256sum -c SHA256SUMS` on Linux. A matching hash checks the file against that build. It cannot establish publisher identity.

[The build script](../../scripts/desktop.py) stages fresh source and a dedicated catalog, then exercises the production scenario-to-desktop bundle, preflight, generator and compiler through [its isolated integration test](../../../scenario-to-desktop/api/isolated_build_test.go). Each architecture gets its own API, runtime and host inventory executable. The build requires the packaged service manifest for retention. It checks the installer contents against the staged binaries, projected registries and renderer asset hashes. It writes no deployment profile and never signs or publishes.

The desktop runtime reserves its configured health path for a JSON response. Keep this at `/health` so the first request to `/` opens Photos. Check that the root returns the application HTML and its script loads. Then launch the installer or executable in an isolated home. Import a picture, adjust it, export a copy and reopen the app to check the saved revision. A supervisor can report healthy even if its window only displays a status object.

| Target | File and installation on a trusted test machine | Local evidence |
|---|---|---|
| Windows x64 | Run the Tarazed Setup executable in an isolated Windows session. | NSIS built with Wine and unpacked for inspection. Native installation and launch remain unverified. |
| macOS Intel and Apple silicon | Choose the ZIP for the target CPU. Extract Tarazed.app and move it to Applications. | Both ZIPs were unpacked and checked for target architecture, matching interface assets, private storage and optional licensing. Native launch and Gatekeeper checks remain unverified. |
| Linux x64 | Give the AppImage execute permission and open it in a desktop session with FUSE. | The actual AppImage launched under Xvfb. A picture brought in through its file picker was edited and exported. A second launch opened the same edit and returned identical result bytes. |

Stop if a platform rejects the unsigned build. Never ask someone to disable platform protections. For a public release use the [deployment process](../../../../docs/deployment/README.md) with the required publisher identity, signing and notarization. Run the native checks on each actual target.

## What runs on the computer

The private bundle serves the Vite UI and Go API on loopback ports assigned by the bundled supervisor. It uses the home access mode and leaves the separate Vrooli CLI socket alone. The supervisor supplies the installation data directory. The API keeps its private capacity ledger there and reads the retention policy from the bundled service catalog.

Basic conversion and cropping need no model download. The package includes no model weights. Automatic model acquisition is off. The [catalog projector](../../api/cmd/desktop-catalog/main.go) evaluates the stored rights for monetized use with unknown customer revenue. It omits unqualified entries, unverified adapters, dependent presets and the image and video face-swap tools. It builds the UI and API declarations together without editing the personal catalog. Eligibility is separate from machine readiness. See [platform receipts](../reference/platform-support.md) before promising an AI operation. A required safety check must still run successfully before the app can release a result.

On Linux, `desktop-check` launches the actual AppImage with `scenario-to-desktop validate-artifact` and saves `launch.tar.gz`. A second check starts the extracted bundle in a fresh supervisor session. It checks access mode and the catalog through the UI proxy, expects both excluded routes to return 404, converts a synthetic PNG, decodes the result and verifies its job and managed file references. It also checks the private capacity ledger and startup log. The session is removed on completion.

## Household license and help

The default package has no commercial configuration. To exercise an authorized household build, set `DESKTOP_ENTITLEMENT_CONFIG` to the absolute path of the shop's public release configuration before running the same build. The [package parser](../../api/internal/entitlement/package.go) validates a release timestamp and public RSA signing keys. Keep private keys, customer licenses, credentials and payment records out of the build tree.

In an enabled build, open **Settings → Household license → Choose license file** and select the signed `.vrooli-license` file from the purchase. Use the same file on the replacement computer. One-picture editing stays available without a license. A household license enables **Do this to more**. Installing a license does not copy the photo library. Follow the [backup and restore procedure](RUNBOOK.md#backup--restore) separately.

For a launch issue, record the target CPU, operating system, installer version, checksum and the failing step. Keep photos, keys and full logs private. A purchase or refund must go through the merchant identified on the receipt. Removing the app does not request a refund. This private build cannot take payment or issue a refund.

## Release and recovery

Before distribution, exercise clean installation, offline license restore, payment, credits, refund and the complete restore-and-send journey with an independent user. Confirm the intended model, safety and software distribution rights, support destination and return policy. Keep the release closed until these checks and native package validation have evidence.

For a failed update, preserve the library and database, close the failed build and use a previously verified package with a compatible schema. Restore the verified backup before opening an older build if a migration changed compatibility. Restarting the scenario alone does not undo migrations or model changes. The [runbook](RUNBOOK.md) covers service recovery and [observability](OBSERVABILITY.md) covers local diagnostics.
