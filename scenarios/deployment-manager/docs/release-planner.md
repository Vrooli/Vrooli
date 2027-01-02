# Prepare a desktop or mobile release

Choose **Deploy → Prepare release** or open an app from the directory. Use **More destinations** for existing setups. Listing, sales and store submissions stay separate.

**Release version** applies to the build you start. The planner compares the project version in `.vrooli/service.json` under `service.version` with the latest publication recorded for this scenario across its profiles. If the project version is behind or unchanged, the planner suggests the next patch. Edit the field to choose another release. Starting a build leaves source files and public downloads unchanged.

**Build for** selects platforms independently from device tests. The planner starts with saved shop targets when available, otherwise platforms with available test devices. Selecting a platform includes its available devices. Expand the device list to see additional devices and emulators. Turn off individual tests to exclude them.

**Test on** records planned checks. The local computer is the host running Deployment Manager. The refresh button reads stored Device Control observations without waking a phone, launching an emulator, claiming a lease or installing anything. A mobile device needs a recent healthy observation and available app lifecycle capability. Automatic Android checks also require local emulator identity, device control and screen recording capabilities. Busy, degraded, stale and disconnected devices remain visible. When Device Control is unavailable, local manual tests still work.

**Build** rechecks the selected devices before starting. If a device disappears, refresh and review the uncovered platforms. A build can proceed with gaps. A planned test is never proof of installation or successful use. Review the package and test results separately before publishing.

## Prepare Android access

Scenario to Android builds the app’s existing `ui/dist` bundle. The preview uses its own debug package ID, such as `com.vrooli.preview.app_web_console`. Deployment Manager verifies that identity, the requested version and debug signing before offering the file. Store signing stays separate.

If the build says it cannot locate the Android builder, check `vrooli scenario status scenario-to-android`. If it asks for Android access, review `scenario-authenticator service-principals sync --only deployment-manager-scenario-to-android`. This command previews the read and write grant without changing credentials. A human operator decides whether to issue the grant. A successful Android CLI build proves that the builder works under its caller’s identity. Deployment Manager needs its own service grant.

Go tests run without access to the operator’s keys. Use a dedicated test credential store for a live `TestMobilePreview` run. To verify the response contract independently, set `NASHIRA_ANDROID_PREVIEW_RECEIPT` to the JSON from a private Web Console 0.0.1 Android preview and run `go test ./deployments -run TestAndroidProducerReceipt -count=1` from `api`. This replays the producer’s receipt on loopback without reading the file paths in it.

## Check a private Android package

When a build finishes, open **Inspect files** and choose **Test on emulator** for a selected local Android Virtual Device. Confirm the device ID and use **Install and test** only on a dedicated test emulator. The test records the screen. Selecting a device in the plan gives no permission to install.

Deployment Manager rechecks Device Control availability, the saved build and the Android builder’s immutable APK and AAB pair. Scenario to Android resolves the APK and runs its temporary test on that exact emulator through Device Control. The journey checks for a preexisting package, verifies the temporary installation, runs the app’s launch and resume checks and checks removal. It requires a supported mobile conformance flow. A passing result needs the Android builder’s evidence gate for this device and package. This private test supplies no account profile.

Reopen the build to refresh a pending result. If the builder stops responding, use **Refresh result**. A missing receipt leaves the check open. When automation is unavailable, install the downloaded APK yourself and report whether it opened. A recorded failure stays with the build. Start another build to repeat the check. Physical and remote devices use manual reports.

## Read the plan

`GET /api/v1/planner/{app}` returns the project version, optional previous publication, and devices with their identity, platform, model, kind and status. The flags `inventory_unavailable` and `history_unavailable` distinguish partial information from an empty result. Build requests send platform IDs and selected device IDs grouped by platform. The server derives coverage gaps and rejects duplicate, unavailable and mismatched selections.

## Follow a build

Choose a platform on the assembly line to see its steps, owner and available files. **Pause animation** stops the artwork. Work continues on the server, even when you return to the Street. **Cancel build** requests cancellation. Check the owner’s status when a remote job may still be running.

A single build starts the selected packaging jobs and a comprehensive Test Genie run. An identical active request returns the same build. A different plan for the same app must wait. After a restart, Deployment Manager can reconnect to recorded desktop jobs and Test Genie runs. **View test phases** shows the status of each phase. **Unavailable** means the test provider could not run. Restore the provider and run the suite again before relying on that check. **Show findings** expands long reports in release review. Deployment Manager marks jobs without a recoverable receipt as unknown to avoid starting a duplicate.

| Operation | Result |
| --- | --- |
| `POST /api/v1/builds` | Validate `scenario`, `version`, `platforms` and `devices` and start private work. |
| `GET /api/v1/builds` or `GET /api/v1/builds/{id}` | Read history or one build including tracks, steps, device gaps and evidence. |
| `POST /api/v1/builds/{id}/cancel` | Request cancellation of an active build. |
| `GET /api/v1/builds/{id}/files/{platform}` | Request a private file from its packaging owner. |
| `POST /api/v1/builds/{id}/devices/{platform}` | Record a selected device, the exact SHA-256 and its manual pass or failure. A different result requires a new build. |
| `POST /api/v1/builds/{id}/linux-launch` | Confirm offline Web Console startup with `action: confirm-offline-launch`, `device: local` and the selected AppImage’s `sha256`. Requires Linux x64 and desktop builder read access. See [private Linux checks](workflows/desktop-deployment.md#try-a-private-linux-installer). |
| `POST /api/v1/builds/{id}/emulator` | Send the selected `device`, Android pair `sha256` and `action` of `confirm-temporary-test` or `refresh`. Only a human operator with write access can confirm. Refresh only follows an existing run. |
| `GET` or `POST /api/v1/build-pauses/{app}` | Inspect phases or set a release operator’s pause for 1, 24 or 72 hours. Zero resumes the phase. Pauses affect future builds for this app. |
| `POST /api/v1/builds/{id}/review` | Bind the build digest, exception decision and candidate review to a private record. |
| `GET /api/v1/builds/{id}/review/{key}` | Read the saved decision. |

## Review a mixed build

A build can include both store packages and direct downloads. **Google Play setup** and **App Store setup** open their respective enrollment and submission workflows. Choose **Review desktop downloads separately** to continue with a ready package while another platform is blocked. Select the downloads, then choose **Review selected downloads**. **All checks** returns to the full plan. Changing the selection clears the exception confirmation.

A partial decision keeps the complete original build, digest, shared suite and the exact list of downloads selected for publication. Outstanding checks for a selected file and shared test failures still require acknowledgment. Mobile packages and missing files cannot be selected. The candidate must match the selected architectures, profile, revision and current approval. The receipt names only the published platforms. The website signing workflow prepares Linux x64. Use the appropriate store workflow for Microsoft Store or Mac App Store packaging.

## Decide what can ship

When a device is missing or a test fails, inspect the gap, edit the plan or [ask an agent](api/agent.md) to investigate. A platform remains uncovered until every selected device has a passing result for the file. An iOS project needs a signing host and export before anyone can install it.

**Continue with exceptions** keeps the outstanding checks in the review. A missing package still blocks publication. Publishing requires a separately qualified and approved candidate for the same app, profile, source revision and targets. The private build records the repository HEAD. Local edits can change its contents, so only the signed candidate digest identifies the public file. A local decision cannot replace signing, independent approval or store acceptance.

For Web Console, use a desktop profile for the stable Linux AppImage. The legacy cloud staging profile is reserved for its own tar archive. Keep the Electron project lock and qualification scripts in the selected source commit. See the [commercial release runbook](workflows/commercial-release.md) for publication and recovery.
