# Design interchange v1

**Status: experimental shared contract.** The source schema is
[`schemas/common/v1/design_interchange.proto`](../schemas/common/v1/design_interchange.proto).
The envelope keeps each product's native document authoritative and adds an
optional, bounded semantic projection. It is intended to support inspectable
package exchange and honest conversion reports; it does not turn different
design models into one editor.

## Package invariants

- `schema` is `experience-design.interchange/v1`. `source.owner`, native
  document ID, revision, and exact payload SHA-256 identify the producer's
  bytes. A reader verifies both digest and byte length before parsing.
- `native_payload` names a relative package path, media type, serialization
  codec in `format` (currently `protobuf-json` for all three owner payloads),
  native contract identity/version in `schema`, digest, and size. The package
  format remains in the owner's outer manifest. Readers reject absolute paths, traversal,
  symlinks, unlisted files, conflicting path uses, and implicit remote fetches.
- `regions` is an optional projection of explicitly supported semantics.
  Each projected region requires an owner-defined `selector_format` and a
  nonempty stable `selector`; readers must not infer a target from display
  order or region labels. Stable node IDs are package-local; `asset_ref` resolves only to one declared
  material. Unknown native content stays in the native payload and receives a
  `PRESERVED` or `UNSUPPORTED` disposition. A projection is never used to
  rewrite a native payload unless the owner adapter explicitly supports it.
  When present, `base_sha256` is SHA-256 over deterministic protobuf wire
  encoding of that `DesignRegion` with its own `base_sha256` cleared; node and
  child order are significant. It identifies projected region content, not
  source-native bytes or a whole-document digest.
- `variants` identifies the design's own display, state, or locale axis.
  `observation` separately pins the source route, state, data fixture, capture,
  viewport, device/backend and chrome status used as reference evidence. Every
  observation has a stable ID; when a fixture reference is present, its package
  path, SHA-256, byte length and media type are all required and verified
  against package bytes. Partial fixture metadata is invalid. Requested and
  observed capabilities are separate lists, and every nonempty artifact
  observation ID must resolve to the packet observation ID.
- `token_set` pins the semantic token names, values, owner, revision and hash
  used by the projection. `content_sha256` is SHA-256 over deterministic
  protobuf wire encoding of the `DesignTokenSet` with its own hash field
  cleared; token order is significant. A consumer reports
  remapping/normalization and does not claim the same token behavior when it
  only copies rendered values.
- `artifacts` carry relative path, media type, byte length, SHA-256, role and
  fidelity. An estimate stays an estimate when framed or composited.
- `materials` carries per-asset source, license/attribution, usage assertion,
  separate license identifier and license URL, evidence reference and optional
  package path. Multiple material refs may share one path only when it resolves
  to the same verified bytes and media type, preserving distinct per-asset
  rights assertions.
  A material path cannot collide with the native payload or an artifact.
  Missing rights remain unknown;
  verification, import, and rendering do not upgrade `use_status`. The
  `SCENARIO_RUNTIME` assertion stays distinct from `SHIPPING_AUTHORIZED` and
  does not grant general redistribution or publication rights.
- A `token_set` is owned by `source.owner`. Its `content_sha256` is SHA-256 of
  the deterministic protobuf wire encoding of the same `DesignTokenSet` after
  clearing field 4 (`content_sha256`). Repeated token order is significant.
  This exact byte rule avoids language-specific JSON canonicalization. Readers
  verify the digest against the embedded token records before treating the
  identity as bound.
- For an update, `target.revision` and `target.content_sha256` pin the expected
  receiver base. `lineage` records source/target base hashes. The receiver
  returns `APPLIED`, `CONFLICT`, `UNSUPPORTED`, or `REFUSED`, with current
  identity and field-level dispositions. It must not silently replace
  receiver edits. Replaying the same packet is either explicitly idempotent or
  reported as a conflict by the owner.
- A receipt's `source_sha256` is the verified incoming package/payload digest
  selected by the adapter contract; when the receipt describes this packet's
  native payload, it equals `source.content_sha256`. An applied receipt carries
  both target revision and valid target hash. Dispositions use source-schema paths and
  identify the target path when mapped. `NORMALIZED` records any value change;
  `PRESERVED` means the native data remains available but is not editable in
  the target; `UNSUPPORTED` means the adapter refused to represent/apply it.

## Bounded semantic projection

The common node kinds cover containers, text, images, links, and buttons.
Named semantic tokens represent presentation values; non-behavioral
accessibility/role metadata can use `attributes`. Events, data bindings,
responsive algorithms, physical geometry, motion timelines, block-specific
marketing behavior and arbitrary application code remain owner-native. An
adapter may expose only the subset it can faithfully map and must report the
rest.

The envelope is transport and provenance infrastructure. Cross-owner
interoperability exists only after readers implement conversion and pass a
directed reader matrix that checks preserved native payloads, stable asset
references, rights status, explicit losses, and re-export of the common subset.

## Current owners and adoption state

| Owner | Native payload retained by v1 package | Current rights/evidence constraints | Shared adapter |
|---|---|---|---|
| RCL | `Workspace` proto JSON and referenced media in `rcl.workspace-package/v1` ZIP | Export requires current `scenario_runtime` rights assertions; source capture and observation are separate | Additive packet with bounded node/token projection and native-payload comparison |
| Device Studio | Immutable `ShotSnapshot` proto JSON and referenced media in `device-studio.shot-package/v1` directory | Native scene model has source-use claims; package material rights remain unknown where unsupported | Additive packet with explicit unsupported native semantics |
| LPBS | `ProductPresentationDocument` proto JSON and available referenced assets in `lpbs.product-presentation-package/v1` directory | Package marks rights unverified; import replaces draft with generation CAS and does not merge receiver edits | Additive packet with locale/page/theme projection and explicit block losses |

Existing packages remain valid and owner-native. Adoption must be additive:
embed or accompany a common packet, keep each current native payload intact,
and make the owner report loss and rights status. This schema alone proves no
cross-reader conversion, live exchange, update lineage, visual fidelity, or
legal clearance.
