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
