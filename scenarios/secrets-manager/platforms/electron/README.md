# Desktop wrapper

The desktop shell shares the display name in [name.txt](../../name.txt).
The application identifier, Electron package name, user profile and signing
configuration remain stable. The preload declares the direct distribution
channel. Its limited bridge belongs to this app alongside the main process,
authentication and IPC handlers.

## Source checks

From this directory in a Vrooli checkout with the desktop dependencies installed,
run the following commands.

```sh
node scripts/materialize-template.mjs
npm run verify:sources
node --test scripts/materialize-template.test.mjs
```

The materializer reads an explicit list of shared files from
[scenario-to-desktop](../../../scenario-to-desktop/templates/vanilla).
It renders the splash, records content digests and checks for edits before
refreshing the generated files. An unknown digest means the local change
needs review. Keep the receipt for this check and for interrupted refreshes.
Use `npm run build -- --outDir /absolute/path/to/new/output` for an isolated
TypeScript build. The command also refreshes the shared files.

## Packaging

Prior bundles, signed AppImages and update metadata describe the releases
that produced them. Never relabel these files as the current version. The
packaging hook checks the payload's product name, version and UI entry point
against this checkout. It refuses a mismatched payload without changing it.

Use the scenario-to-desktop bundle owner to stage a fresh sidecar. Review the
bundle manifest, the UI and the service data boundary before packaging. A
source check alone does not validate a distribution. Signing, publishing
and installation require their own release workflow.
