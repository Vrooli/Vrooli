# Device Control on Linux

## First use and reopen

Choose the release for your machine. Verify its signature and SHA-256 against the trusted release record before running it. Keep the executable in a directory you control. For example, with `image` set to the absolute path of the verified AppImage, run these commands as your normal desktop user.

```sh
chmod u+x -- "$image"
"$image"
```

The normal path mounts the image read-only through FUSE. The packaged launcher selects a trusted Chromium sandbox helper when necessary. If the desktop cannot provide a supported sandbox, fix the host prerequisite. Leave the sandbox enabled. The [desktop requirements](../../../device-control/verification/README.md#desktop-requirements) describe the local browser requirements.

Start with a fresh managed browser and a non-sensitive site. Quit Device Control fully, then open the same verified image from the same user account. The application can restore the local profile independently of its read-only installation. Existing desktop, mobile and browser sessions still require their own authorization.

### Hosts without FUSE

If the normal launch reports a missing FUSE device or a denied mount, use the built-in extraction mode. A fresh private directory prevents two launches from sharing a predictable extraction path. Choose a short, executable, writable temporary filesystem with enough space for the uncompressed image. Retain the normal account's home and configuration directories for profile restoration.

```sh
(
    set -eu
    scratch=$(mktemp -d "${TMPDIR:-/tmp}/image.XXXXXXXX")
    trap 'rm -rf -- "$scratch"' EXIT
    unset NO_CLEANUP
    TMPDIR="$scratch" APPIMAGE_EXTRACT_AND_RUN=1 "$image"
)
```

Use this same command for reopen. Extraction consumes additional disk space and time on every launch. The temporary executable tree is removed when the subshell exits. A power loss or forced kill can interrupt cleanup. Do not point the cleanup command at a profile. When the application itself returns an error, address the reported error before launching again.

## Release validation

When the pipeline generates its own manifest, it invokes the UI package's `build:desktop` script before enumerating assets. Device Control uses its normal production build for this step. Setup must have installed the dependencies. The builder runs offline and records the entry point's SHA-256. Explicit manifests keep their original pins. Packaging checks the staged files against those hashes and rejects extra chunks in a pinned UI tree. Use a fresh staging output for each release.

The packaging service detects the staged managed browser payload. It selects electron-builder's checksum-pinned AppImage toolset 1.0.3, zstd compression, a synchronized desktop identifier and private staging directory permissions. The Linux desktop command is `Exec=AppRun %U`. The application and the desktop shortcut must agree on sandbox behavior. Vrooli release Go builds use the repository distribution policy and default to `-s -w` through `nativebuild.GoArgs`, while explicit linker settings remain under the build owner's control.

Use the approved Scenario to Desktop pipeline for release evidence. The required protocol gate reads the pinned image on the Linux validation worker. It checks the static type 2 runtime, zstd filesystem and embedded desktop command and window identity. This read-only check needs `/usr/bin/unsquashfs` from `squashfs-tools` on the worker. Installed users do not need this tool.

For a focused follow-up on a Linux validation host with the scenario's browser tooling, Bubblewrap, Xvfb and the private Secret Service fixture available, run the following from `scenarios/scenario-to-desktop/api`. Supply `image` and `release_sha256` from the trusted artifact record. Leave interactive profiles, personal browsers and attached devices out of this check.

```sh
export DEVICE_CONTROL_APPIMAGE="$image"
export DEVICE_CONTROL_APPIMAGE_SHA256="$release_sha256"
go test -mod=readonly -count=1 -v ./evidence -run '^TestStudioAppImageInstalledLauncher$'
go test -mod=readonly -count=1 -v ./target -run '^TestDeviceControlAppImageOfflineBrowser$'
```

The second check uses a private display and an isolated loopback site. It exercises input, redacted recording, approved replay, quit and reopen. Each launch receives a new extraction root. The profile lasts only for this run. The logged time to reach Studio includes the test harness and renderer connection.

Compare like-for-like startup conditions. For normal desktop performance, measure a fresh mount for each launch on a private test desktop. For no-FUSE performance, measure a fresh extraction each time. Record the artifact digest, host load and whether the profile is new or retained. Report the time from process start to first splash paint separately from splash to app ready, runtime spawn to runtime ready and server to app ready. Renderer interactivity is a separate observation. See [build and packaging](build-and-packaging.md) for the evidence workflow.
