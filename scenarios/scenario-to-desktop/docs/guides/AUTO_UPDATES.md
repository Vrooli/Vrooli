# Auto-Update System for Desktop Applications

This guide explains how to configure automatic updates for desktop applications built with scenario-to-desktop.

## Implementation Map

- [CODE: api/generation/types.go#UpdateConfig] - canonical update config schema (`provider`, `channel`, `generic.url`, `github`)
- [CODE: api/pipeline/stage_generate.go] - generation-time validation/warnings for update configuration
- [CODE: templates/build-tools/template-generator.ts#getPublishConfig] - electron-builder publish config generation
- [CODE: templates/build-tools/template-generator.ts#getEffectiveUpdateProvider] - runtime-safe provider fallback (`generic` -> `none` when URL missing)
- [CODE: api/pipeline/stage_deploy.go] - deploy-stage update URL derivation for LPBS
- [DOC: docs/guides/DEPLOYMENT.md#upload-flow] - LPBS deployment/upload flow
- [CODE: templates/vanilla/storage/update-recovery.ts] - atomic apply intent and installed-client receipt

## Optional component lifecycle boundary

This guide owns updates to the installed desktop application and its retained
application data. Optional runtime components have a separate catalog and
compatibility contract; installing or updating one must not be described as
updating the desktop shell. Component installation, version-range checks,
staging, rollback, and removal must use the component lifecycle owner and
respect the compatibility window described by
[packaging strategies](../../../../docs/architecture/packaging-strategies.md).
The retained application update receipt described later in this guide is not a
component version record.

## Overview

The auto-update system uses [electron-updater](https://www.electron.build/docs/api/) to check for and apply updates. Scenario-to-desktop supports multiple update providers:

| Provider | Description | Use Case |
|----------|-------------|----------|
| **generic** (default) | Self-hosted update server | Full control over update distribution |
| **github** | GitHub Releases | Open source projects with public releases |
| **none** | Disabled | Development or manual-update-only builds |

### Trying early Linux updates

Packaged AppImages using the stable HTTPS LPBS feed can offer **Try early
updates and share anonymous startup results** beside **Check for Updates**.
Participation starts off. Turning it on creates a random installation token
in the app profile. Turning it off removes the token and stops sending
trial signals. Participation requires a build with the menu enabled.

The first ten eligible installations can download a trial. A trial always
asks before restarting, even if the normal updater installs on quit.
The app checks for `/bin/sh` and `/usr/bin/sha512sum` before staging a trial.
A Linux supervisor verifies the sibling AppImage and starts it in
extract-and-run mode. If it exits before committing, the supervisor checks
the original executable against the pre-trial digest and reopens it.
It never launches a changed predecessor. If the computer loses power,
open the original shortcut when the machine returns. A failed launch report
that could not reach the server stays pending for the next startup.
After a successful launch the candidate verifies both files, checks that
the trial is still allowed and replaces the old executable atomically.
The app keeps the existing profile. Releases must be compatible with
its saved data. Already updated copies receive a higher repair version.

See the [LPBS trial contract](../../../landing-page-business-suite/docs/contracts/linux-update-trials.md)
for stop conditions and test coverage. Older builds that point to an
unreachable local feed need a one-time manual installation.

### Manual AppImage replacement on Linux

For a build configured with provider `none`, quit the installed application and
keep a copy of its AppImage. Place the new executable alongside the installation
under a temporary filename and verify its checksum against the release receipt.
Rename the verified executable over the installed filename, then launch it with
the same application data directory. Staging in the same directory keeps the
installed filename available if the copy is interrupted.

To roll back, quit and repeat the replacement with the verified prior AppImage.
Use an application version that can read the current profile's data format.
Retain the application ID across builds so the default profile location stays
consistent.

### Check for Updates from Help

**Help > Check for Updates…** is present in every generated app with a menu,
including private builds with no verified update source and Windows builds
whose automatic updates remain on hold. The command never invents a release
feed for those builds. It shows a native dialog with the installed version, why
updates are unavailable (disabled, no verified source, development build, or
Windows hold), and the safe next step.

A build with a verified source reports visible checking, current, available,
offline, and error states. Current and available messages name the configured
release channel only after the check or manifest binding is verified. The
check uses an indeterminate native taskbar progress state while running and
serializes repeated requests.

Downloads still require a verified manifest binding (application, channel,
platform, architecture, and artifact digest). Nothing installs until the user
chooses **Restart Now** or **Later** (install when you quit) in the **Update
Ready** dialog; dismissing the dialog does not approve an install on quit.
Installation failures and interrupted recovery appear as native dialogs or in
the next **Check for Updates** result with installed version and recovery facts.
Windows builds keep their hold and report any recorded offer or recovery state
without downloading or installing. Update dialogs and telemetry never include
feed URLs, request headers, tokens, or raw provider errors.

## Provider: Generic (Self-Hosted)

The generic provider is the default and recommended choice for most scenarios. It works with any HTTP server that can serve static files.

### Configuration

```json
{
  "update_config": {
    "provider": "generic",
    "channel": "stable",
    "auto_check": true,
    "generic": {
      "url": "https://updates.example.com/my-app"
    }
  }
}
```

### URL Structure

The update URL follows this pattern:

```
{base_url}/{channel}/latest.yml
{base_url}/{channel}/latest-mac.yml
{base_url}/{channel}/latest-linux.yml
{base_url}/{channel}/{artifact-file}
```

For example, with `url: "https://updates.example.com/my-app"` and `channel: "stable"`:

- `https://updates.example.com/my-app/stable/latest.yml` (Windows)
- `https://updates.example.com/my-app/stable/latest-mac.yml` (macOS)
- `https://updates.example.com/my-app/stable/latest-linux.yml` (Linux)
- `https://updates.example.com/my-app/stable/my-app-1.2.3.exe` (artifact)

### Custom Channel Paths

Use `channel_path` to customize the URL structure:

```json
{
  "update_config": {
    "provider": "generic",
    "generic": {
      "url": "https://updates.example.com/my-app",
      "channel_path": "/releases/{channel}"
    }
  }
}
```

This produces: `https://updates.example.com/my-app/releases/stable/latest.yml`

### Manifest Format

The manifest files (`latest.yml`, `latest-mac.yml`, `latest-linux.yml`) use the electron-updater YAML format:

```yaml
version: 1.2.3
path: my-app-1.2.3.exe
sha512: <base64-encoded-sha512-hash>
releaseDate: 2026-02-05T12:00:00Z
files:
  - url: https://updates.example.com/my-app/stable/my-app-1.2.3.exe
    sha512: <base64-encoded-sha512-hash>
    size: 85234567
vrooli:
  applicationKey: my-app
  channel: stable
  platform: windows
  artifactRef: sha512:<base64-encoded-sha512-hash>
```

LPBS adds the `vrooli` binding after it selects the immutable channel revision. A packaged client refuses a supplied binding for another application, channel, platform, architecture, or digest. The update URL remains the product and channel boundary, so redirects and feed responses must stay within the configured owner path.

The client writes `update-intent.json` atomically before `quitAndInstall`. The intent records the predecessor and successor versions, target, channel, and artifact references, then moves from `apply_pending` to `applying`. A restart on the predecessor records an interrupted outcome. A successful receipt is written only after the successor executable is identified and the application server and window have both reached ready state. The receipt is stored at `userData/update-receipt.json` and emitted through the existing telemetry/evidence path; a downloaded or verified update is never treated as installed.

The shell has one explicit apply state: `idle`, `pending`, `applying`,
`installing`, or `failed`. Concurrent quit/restart requests share the applying
operation; new download events cannot replace an operation in progress. The
existing `update-state.json` serializes the allowed offer, download, verification,
apply, installation and recovery transitions. Its bounded transition history
survives the predecessor exit and successor launch, allowing the real J10
AppImage journey to verify the path as well as the installed receipt. Installation
requires successful persistence; updater events cannot overwrite a later state.
Recovery runs before new update offers are enabled. No extra state store is used.
The consumed [lifecycle spec](../../templates/vanilla/storage/update-lifecycle.spec.json)
declares all state/event pairs and recovery traces; its conformance test fails on drift.

### Manifest Generation

Update metadata and publish behavior are configured during template generation/build. In current code:

1. `update_config.provider` defaults to `"generic"` when omitted.
2. If provider is `generic` and `update_config.generic.url` is missing, generation logs a warning and the effective provider becomes `none` (auto-updates disabled).
3. If a valid provider config exists, electron-builder publish config is emitted and updater metadata is produced as part of the build/publish path.

When using LPBS, the deploy stage can derive an update URL (`.../api/v1/updates/{app_key}`) from the remote profile and expose it in deploy results.

## Provider: GitHub

For open source projects, GitHub Releases integration is simpler to set up:

```json
{
  "update_config": {
    "provider": "github",
    "channel": "stable",
    "auto_check": true,
    "github": {
      "owner": "your-org",
      "repo": "your-app"
    }
  }
}
```

**Note:** GitHub provider relies on electron-builder's built-in GitHub publishing, which handles manifest generation automatically. No manual manifest generation is performed.

### Private Repositories

For private repos, set `private: true` and ensure the `GH_TOKEN` environment variable is set at build time:

```json
{
  "update_config": {
    "provider": "github",
    "github": {
      "owner": "your-org",
      "repo": "your-private-app",
      "private": true
    }
  }
}
```

## Testing against a local update server

An update URL on this computer (`localhost`, `127.0.0.1`) is accepted only with `--location-mode staging`. Generation refuses to write one into the scenario's own `platforms/` folder, because later builds ship from there. Deploy refuses a package that checks a local feed, and a release whose feed differs from its destination.

## Provider: None

To explicitly disable auto-updates:

```json
{
  "update_config": {
    "provider": "none"
  }
}
```

## LPBS Integration

When using the Landing Page Business Suite (LPBS) as your update server, configure the URL to point to the LPBS update endpoint:

```json
{
  "update_config": {
    "provider": "generic",
    "generic": {
      "url": "https://your-lpbs-domain.com/api/v1/updates/{app_key}"
    }
  }
}
```

Replace `{app_key}` with your actual application key registered in LPBS.

**Expected LPBS Endpoints:**
```
GET /api/v1/updates/{app_key}/{channel}/latest.yml
GET /api/v1/updates/{app_key}/{channel}/latest-mac.yml
GET /api/v1/updates/{app_key}/{channel}/latest-linux.yml
```

These endpoints should:
1. Look up the latest artifact for the given app_key and platform
2. Return manifest YAML with `Content-Type: application/x-yaml`
3. Be publicly accessible (electron-updater doesn't support authentication)

## Configuration Options

### update_config

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `provider` | string | `"generic"` | Provider type: `generic`, `github`, or `none` |
| `channel` | string | `"stable"` | Update channel: `stable`, `beta`, or `dev` |
| `auto_check` | boolean | `false` | Check for updates on app startup |

### update_config.generic

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `url` | string | Yes | Base URL for update server |
| `channel_path` | string | No | Custom channel path template |

### update_config.github

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `owner` | string | No | GitHub organization or user |
| `repo` | string | No | GitHub repository name |
| `private` | boolean | No | Set to `true` for private repos |

## Troubleshooting

### "Generic update provider without URL"

This warning appears when:
1. No `update_config` is provided (default provider is generic)
2. `provider: "generic"` is set without a URL

**Solution:** Either:
- Add `update_config.generic.url` with your update server URL
- Set `provider: "none"` to explicitly disable updates

### Manifest not generated

Check that:
1. Build completed successfully with artifacts
2. `update_config.generic.url` is set
3. Publish/update provider configuration is valid for the selected provider

### Update check fails at runtime

Verify:
1. Manifest files are accessible at the expected URLs
2. Server returns correct `Content-Type` header
3. SHA-512 hashes in manifest match actual files
4. Certificate is valid (HTTPS required for production)

### Hash mismatch errors

The SHA-512 hash in the manifest must match the actual file. If you manually upload artifacts:
1. Generate the hash: `shasum -a 512 myapp.exe | xxd -r -p | base64`
2. Update the manifest with the correct hash
3. Ensure no file corruption during upload

## Architecture

```
Pipeline + Templates
──────────────────────────────────────────────────────────────────────────
update_config ──► Generate Stage ──► template-generator (publish config)
                                     │
                                     ├─ provider=generic + URL    -> generic publish enabled
                                     ├─ provider=github            -> github publish enabled
                                     └─ provider missing/invalid   -> updates disabled safely

Build/Publish Output
──────────────────────────────────────────────────────────────────────────
electron-builder artifacts + updater metadata (latest*.yml)
                                     │
                                     └─► Deploy Stage (LPBS flow) uploads artifacts
                                          and derives update URL when available
```

## See Also

- [electron-updater documentation](https://www.electron.build/docs/api/)
- [LPBS Deployment](./DEPLOYMENT.md)
- [Pipeline Stages](../reference/smoke-test-pipeline.md)

### Check the packaged Linux recovery path

The [offline guest check](../../../device-control/verification/shopper/README.md#packaged-linux-trial)
uses Electron’s relauncher and three locally built AppImages. It deliberately
exits the first candidate before startup, then checks the original app
reopens with its document and the repair takes over the original shortcut.
The app downloads both candidates through the LPBS update handlers on guest
loopback. PostgreSQL records the failure and the successful repair. The test
substitutes local immutable files for object storage and never contacts a public site.
