# node-bundle

`node-bundle` is the single cross-platform contract for Bridge node bundles.

It owns the supported OS/architecture matrix, release asset names, installed
executable names, and freshness sidecar/manifest suffix shared by:

- release packaging (`cmd/vrooli-dist`, `internal/nodebundle`)
- Bridge onboarding prebuilds (`scenarios/vrooli-bridge/api`)
- the authenticated release installer (`internal/releaseinstall`)

Keeping these names in one leaf package prevents Bridge prebuilds, release
assets, and installed paths from drifting apart. It has no dependencies outside
the standard library.

## Managed Windows runtime metadata

`RuntimeInfo` is signed by the release manifest and versioned by its
`schema_version`:

- `RuntimeSchemaV1` (1) is the legacy closed selection without the Windows
  Desktop Companion. Existing signed v1 generations remain valid and never
  fetch a companion.
- `RuntimeSchema` (2) is the current selection. For Windows x64 it adds
  `CompanionAssetName` (`device-control-companion_windows_amd64.exe`) and its
  `.fp` sidecar, installed as `WindowsCompanion` (`device-control-companion.exe`)
  and its sidecar. The companion is authenticated by the same signed manifest,
  freshness fingerprint and private generation verification as every other
  runtime file. Presence grants no activation, capability or OS change.
