# desktop-component

Owns the one signed package format of Vrooli. A package is a `component.tar.gz`
and a signed entry that describes exactly those bytes. There are two kinds.

| Kind | Holds | Made by | Used by |
|---|---|---|---|
| component (no `kind`) | an optional part of a desktop app | scenario-to-desktop | the desktop runtime |
| `app` | a whole app: its programs, its built screens, its own `service.json` | `vrooli scenario package` | `internal/appinstall`, which puts it in `~/.vrooli/apps` |

Release production, delivery (landing-page-business-suite) and every computer
that takes a package verify it against this one definition.

- `Pack` and `PackApp` write a package. The same files always give the same
  package. `PackApp` also writes `.vrooli/app-package.json` into it, which tells
  a start that there is nothing to build, and holds the fingerprint by which a
  change made on this computer is noticed.
- `Entry.Unpack` checks size and fingerprint before it reads the archive, and
  refuses links, special files, paths that leave the folder and anything over
  the limits.
- `offers` holds the rules of the public list of apps and of its signature.
- `releasetest` signs with a throwaway key, for tests. No test needs the real one.

## Same-machine full app precedence

Packaged desktop apps for the same user share local peer records under the
project config directory (`peers/<scenario>.json`). A standalone app publishes
its live scenario identity, version, ports and declared features there. A
bundling app reads that record before starting an embedded peer or optional
slice: a compatible full app owns the request and the bundled copy stands down.
When the standalone app exits, a later feature lookup may restart the compatible
bundled provider. The record is same-user local discovery; it does not make a
slice a full scenario, route a request to another machine, or let one app replace
another live process's record.

An app that encounters a live record must leave it intact. The standalone app
and the bundling app therefore communicate through the same local peer contract
while preserving each one's own lifecycle and user data.

Governed by `.vrooli/package.json`; see [package governance](../../docs/package-governance.md).
