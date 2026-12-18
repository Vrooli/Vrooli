# LPBS Product Presentation package v1

LPBS exports its canonical `ProductPresentationDocument` without adding
transport fields to that strict protobuf JSON. The package is an LPBS-owned
directory containing:

```text
package.json   # package identity, source revision/generation, hashes, asset dispositions
document.json  # native ProductPresentationDocument protobuf JSON
design_packet.json # common DesignInterchangePacket JSON sidecar
assets/        # optional assets/<sha256>.<ext> bytes verified by the LPBS owner
```

`format` is `lpbs.product-presentation-package/v1`. The manifest identifies
`landing-page-business-suite`, source variant, source revision and generation,
native schema version, SHA-256 of the exact `document.json` bytes, and a
canonical manifest SHA-256. Offline verification rejects unknown manifest
fields, unsupported owner/format, a changed payload or manifest, and any
assertion that the package is publication eligible. The sidecar is checked
with the shared `packages/proto/contracts` packet validator against the native
document and bundled material bytes; `interchange_sha256` binds the exact
sidecar file bytes. LPBS v1 packages created before the sidecar was added remain
readable when both sidecar manifest fields are absent, including earliest
packages that predate the canonical manifest digest; new writes include and
verify the sidecar. Readers reject symlinked package paths or members and
reject files that the manifest and packet do not reference.
The export writes to a new directory atomically and does not replace an
existing destination.

## Assets and rights

The native document is preserved. The manifest enumerates declared LPBS asset
records and media/reference fields embedded in block content. Export attempts
to fetch declared PNGs from their exact content-addressed same-origin URL and
local MP4s from LPBS's hash-bound playback path when the requested revision is
the current draft or active revision. Each response must pass size, MIME,
ETag, and SHA-256 checks before bytes are placed under `assets/<sha256>.<ext>`.
Ordinary admin session authentication reaches the draft MP4 GET path; it does
not require the upload route's step-up authorization. A historical revision
that is neither current draft nor active has no supported MP4 byte route.

Every asset reference has a per-entry disposition. `bundled` entries include
bytes and their hash; `preserved-reference` entries explain why bytes were not
materialized. The manifest always records `rights_disposition: unverified`:
byte integrity does not establish license or usage permission. Package
portability is `complete` only when every enumerated reference has bytes; any
unresolved asset, external URL, or unavailable historical media makes it
`references-only`. Import preserves the native document and uploads bundled
local MP4s through LPBS's step-up-protected content-addressed media route. The
target must have recent administrator reauthentication for MP4 upload. Earlier
successful uploads remain as content-addressed media if a later upload or draft
save fails; retrying the same bytes is idempotent. Backdrop PNG bytes are
included for transport, while the document retains its Backdrop release
identity; LPBS must still resolve and verify that release before publication.

## Authenticated route

`presentation-package-export` reads a requested revision (or current draft)
through the administrator-authenticated `ProductPresentationAdminService`.
`presentation-package-verify` is local and offline. `presentation-package-import`
verifies the package, reads the target's current generation, then calls the
same authenticated service's `SaveDraft` with that generation as its compare
and swap precondition. A racing write is rejected by the owner API. Import
replaces the target draft document; it does not three-way merge a receiver's
earlier edits. SaveDraft's normal LPBS validation remains authoritative.

Import creates or updates a draft only. Package hashes establish byte integrity,
not asset approval, rights, visual fidelity, source lineage, publication
qualification, or eligibility. LPBS must re-resolve assets and re-run its
owner-controlled publication qualification before publication. This format
does not convert to RCL or Device Studio models and does not establish a shared
container convention; LPBS uses a directory while RCL currently uses ZIP.

## Experimental shared packet

`design_packet.json` uses `experience-design.interchange/v1`. It retains the
native payload reference and LPBS source variant/revision/hash. The bounded
projection includes locale and page variants, page regions with plain title
and description text, theme colors as semantic tokens, and assets as materials
with `UNKNOWN` use rights. Individual LPBS marketing blocks, navigation,
footer, display details, apps, fixtures, strings, Backdrop qualification,
responsive/crop metadata, and behavior are preserved in the native document
and reported by dispositions. Receipt result is `UNSUPPORTED` because this
adapter performs no receiving-owner conversion or apply operation.
Page variant, region, node, and theme-token identities include both page ID
and locale, so translated pages that share a native page ID remain distinct.
Region hashes use the common deterministic region-content hash convention;
token hashes use the shared token-set digest helper. The packet is metadata and
a bounded projection, not a cross-owner reader.
