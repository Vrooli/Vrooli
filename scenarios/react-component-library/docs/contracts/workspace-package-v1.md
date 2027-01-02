# RCL workspace package v1

`workspaces export-bundle <workspace-id> --output <file.rclpack>` writes a ZIP
package containing `manifest.json`, the owner-native `workspace.json`, the
common `design_packet.json`, and only workspace images referenced by image
layers. The parent directory must already exist.
Run `workspaces verify-bundle <file.rclpack>` before a consumer reads it; the
verifier checks ZIP entry paths and limits, workspace identity/revision, every
asset digest and length, runtime-rights declarations, and the match between
image references and manifest media.

The manifest follows [workspace-package-v1.schema.json](workspace-package-v1.schema.json).
It binds the source workspace identity and revision, the exact source and
portable workspace JSON hashes, each media path and SHA-256 digest, and the
asset's name, fidelity, rights declaration and rights revision. Workspace-owned
image URLs become relative content-addressed media paths in `workspace.json`.

The additive `designPacketPath` and `designPacketSha256` fields bind
`design_packet.json`, a `common.v1.DesignInterchangePacket`. Its native payload
points to the unchanged packaged `workspace.json` and binds its exact hash and
length. The source identity carries the RCL workspace ID and revision. The
packet projects basic node kind, stable node ID, text, image material refs,
page/display/state variants, and flat string theme values when available. A
theme token set carries only an owner, literal token names and values, and a
content-derived ID/revision based on the exact theme JSON; those IDs are
explicitly not native RCL token revisions. Its `content_sha256` binds the
canonical token records under the shared contract. An absent/opaque theme is
reported in the packet disposition; generated CSS fallbacks do not establish
resolved token identity.
RCL-specific layout properties, algorithms, and behavior remain in
`workspace.json` and are marked preserved or unsupported in the adapter
receipt. Image materials retain the exact RCL rights declaration in the
manifest and record `SCENARIO_RUNTIME` in the common use taxonomy; this status
is distinct from `SHIPPING_AUTHORIZED` and does not grant general redistribution
or publication rights. Any other allowed-use assertions stay in the manifest
and receive a preserved disposition. When distinct asset IDs share one
content-addressed path, the packet retains every material and rights record;
image-node `asset_ref` is omitted with an unsupported ambiguity disposition
instead of choosing one rights identity.
Packet verification checks the sidecar digest, native workspace reference,
material bytes and asset refs before the package can be imported. For packets
that include `design_packet.json`, RCL rebuilds the expected projection from
the verified workspace and manifest assets and compares the complete protobuf;
a forged projection fails even if its sidecar digest is updated. Existing v1
packages with no sidecar remain accepted. Each region's
`base_sha256` fingerprints the common projection using the shared deterministic
protobuf rule with that field cleared; it is not a digest of raw RCL state JSON.
The native payload `format` is `protobuf-json`; the package format stays in the
outer manifest and the native Workspace identity/version is in its schema.
The material preserves `license_id` and `license_uri` separately when present.
The packet is transport metadata and a bounded projection; conversion belongs
to an explicit owner adapter, such as the LPBS-to-RCL importer below. Older v1
packages without these optional manifest fields remain verifiable.

Export refuses remote/data image sources, assets not listed under the current
workspace, missing or stale rights records, anything not declared cleared for
`scenario_runtime`, declarations without source and license/attribution, and
asset bytes whose length or digest differs from the asset record. A package is
limited to 128 MiB of referenced media. Rights declarations are recorded
assertions, not automated legal review.

`workspaces import-bundle <file.rclpack> --actor <identity>` creates a fresh
editable RCL workspace. It assigns receiver-side workspace/page/display/state
and asset IDs, restores rights assertions through the rights revision API, and
rewrites package media paths to receiver asset URLs. It validates the complete
package before its first write and removes the partial workspace if a later
upload, rights, or save step fails. Source bindings are cleared unless a
receiver binding is supplied explicitly.

`workspaces import-interchange <package-directory> --region <exact-id> [--actor <identity>]`
dispatches to a directed owner adapter. The LPBS-to-RCL path verifies the LPBS manifest
digest, native document identity, exact packet digest, shared packet hashes,
and all listed package bytes before creating a workspace through the normal
RCL `CreateWorkspace` route. It imports one selected region as a draft page on
an explicitly receiver-authored 1440×900 desktop canvas. Common containers
become editable stacks and text becomes editable text. Link/button behavior,
images and unknown attributes receive explicit dispositions. Source tokens,
variants, observations, artifacts, native-payload identity and material-rights
records remain attached as workspace metadata; material rights are never
upgraded. Unconverted native bytes and assets remain only in the original
LPBS package, which must be retained separately. The importer bounds the selected
projection to 2 MiB, 1,000 nodes, 12 levels and 4 KiB of text per node.

`workspaces update-lpbs-source <workspace-id> <package-directory>` previews a
three-way merge against the retained imported region and the current receiver.
Preview is report-only; `--apply --actor <identity>` saves a conflict-free
result with workspace revision compare-and-swap. It requires the same LPBS
owner/document and exact region ID plus selector identity, rejects stale source
generations, and treats exact packet replay as a no-op. The merge covers the
RCL projection fields emitted by this importer; source-only semantics and
unknown rights remain retained in packet metadata and are not promoted into
RCL behavior or rights. Same-property divergence is reported before mutation.

The Device Studio adapter accepts only `device-studio.shot-package/v1`. It
strictly checks the outer manifest digest, `ShotSnapshot` protobuf JSON, native
payload digest and identity, packet digest and shared packet invariants, media
inventory, and each media blob's length and digest. Its only supported region
is `screen-content` with selector format
`device-studio.shot-presentation/v1`, selecting
`ShotSnapshot.presentation.source_media_id`; exactly one image node must point
to that same packaged material. This adapter currently accepts decodable PNG
and JPEG bytes. It creates a new RCL reference workspace, uploads that one
screen source through the owner asset API, leaves rights at
`UNSPECIFIED`/unknown without calling the rights API, and saves the resulting
asset URL through the owner workspace API. The view is labeled reference-only;
it is not an editable page design or shipping-ready material. The complete
packet, native payload reference/hash, source revision, source manifest, and
source dispositions remain in workspace interchange metadata; retain the
original package for the owner-native bytes and unprojected scene semantics.
`--actor` is required for the receiver workspace save. If upload or save fails,
the importer removes only the workspace it just created. An unknown-rights
asset cannot be exported as a portable RCL bundle until an authorized person
records the required rights through the owner rights API.

The reference projection above remains a separate operation from native
preservation. Use `workspaces import-device-archive <package-directory>` to
store the exact verified package members in an RCL-owned immutable archive.
This creates no Workspace, pages, device canvas, or editable design semantics.
The API accepts a ZIP transport at
`POST /api/device-studio-shot-archives`; it returns archive metadata at
`GET /api/device-studio-shot-archives/{id}` and the exact submitted ZIP bytes at
`GET /api/device-studio-shot-archives/{id}/bundle`. The normal CLI adds
`workspaces get-device-archive <id>` and
`workspaces export-device-archive <id> --output <new-zip-path>`.

The RCL-local `device_studio_shot_archives` table stores the original ZIP blob,
its SHA-256, canonical package identity, native payload and packet hashes,
source project/shot/revision, and media count/size. ZIP entry bytes preserve the
exact `package.json`, `shot.json`, `design_packet.json`, and every
`media/<sha256>` member. API ingestion verifies the manifest digest, strict
`ShotSnapshot`, common packet, every path/reference/size/hash, and every media
rights status before the first insert. The table rejects update and delete.
Repeated import of the same source revision and package digest returns the
existing archive; a different package for that source revision returns HTTP
409. API reads reverify the stored ZIP and every member before returning it.
Each material is exposed as `UNKNOWN`; no rights API or scenario/shipping
clearance is involved.

The archive transport and uncompressed content are each limited to 128 MiB,
the package manifest to 2 MiB, and package files to 4096 (plus the required
`media/` directory entry). Symlinks, non-regular entries, duplicate/unlisted
paths, missing files, owner/schema mismatches, hash mismatch, media inventory
mismatch, and rights other than `UNKNOWN` are rejected before persistence.
This is an owner-local RCL archive/API; it does not change the shared packet
contract or Device Studio's native package and it does not synchronize later
source revisions.

Both directed imports create a new workspace only. They do not update that
workspace when the source changes, merge receiver edits, or establish a
scenario-code update chain. The LPBS adapter does not transfer image assets. A checked-in package emitted by the
LPBS `Build`/`Write` producer has now been consumed through the healthy RCL
owner API as a new workspace. RCL then exported the imported workspace as an
RCL bundle, verified it offline, and imported that bundle as a fresh RCL
workspace; the LPBS packet id, packet hash, source owner, variant, and revision
survived in workspace metadata. The initial draft was edited through the
normal RCL save route to revision 2, changing its title while retaining the
original LPBS provenance, then exported and verified again. The exact source,
RCL import snapshots, edited workspace snapshot, bundles, verification output,
and receipt are under the EX15 run's
`evidence/lpbs-to-rcl-live/` directory.

This exercises a live RCL consumer using the deterministic LPBS fixture; it
does not prove a live LPBS owner export because the LPBS CLI admin session was
not configured. The fixture has no assets or material bytes. No served
behavior, visual fidelity, interaction equivalence, or full cross-owner
interoperability is established. Other foreign owners are refused until they
have a directed package-manifest and semantic adapter. Package and packet
hashes prove internal byte consistency; they do not cryptographically
authenticate the producer or grant material rights. Source identity and
license fields remain recorded assertions.

For layouts that have explicit receiver-owned behavior slots, RCL can also
generate readable TSX with `workspaces export-region-source`. Its supported
nodes, slot contract, restrictions, and reviewed-hash replacement rule are in
[workspace-region-source-v1.md](workspace-region-source-v1.md).

RCL native `import-bundle` does not create a source-update lineage. Neither
package importer synchronizes later foreign-owner revisions or merges
receiver edits. RCL's separate region-source path supports a digest-bound
scenario update from an RCL-owned workspace; the Personal Planner chain has
two source-level owner updates, but independent replay and served behavior
remain open. The existing `workspaces export-seed` command remains a separate
operation that promotes a workspace into the reviewed curated-template shelf.

## 2026-12-08 live Device Studio reference transfer

A Device Studio package exported through the normal owner CLI was imported through the normal RCL CLI/owner API as a reference-only workspace. The import retained Device Studio owner, source shot/revision, native payload identity/hash, packet identity/hash, package manifest, common region, and unsupported dispositions. The imported material retained unknown rights; the normal portable RCL bundle exporter refused it with `no recorded rights revision`. Receipt, source package, final workspace snapshot, and asset metadata are in the EX15 run's `evidence/device-studio-to-rcl-fixture-20261208/` directory.

This fixture used a synthetic 2×1 PNG and a draft-incomplete shot with no scene/render/capture. It validates the producer package CLI, RCL verifier/import route, reference-only classification, provenance retention, and rights refusal. It does not establish screenshot fidelity, device/capture behavior, or served UI appearance. The importer supports PNG/JPEG and rejects other image MIME types.

The imported workspace now carries a receiver mapping for its source-owned `screen-reference` image field and the state ID returned by workspace creation. `workspaces update-device-reference <workspace-id> <package-dir> --actor <name>` verifies the same project and shot and requires a strictly newer package revision. Exact same-revision package replay is idempotent; stale revisions, same-revision content changes, and identity mismatches are rejected. The merge updates only the mapped image URL in both `WorkspacePage.SpecJson` and the mapped state’s `ArgsJson.spec`, plus source lineage metadata. It refuses if either copy was edited at the receiver, while unrelated page/state/spec/summary fields are preserved. Save uses the workspace revision returned by `GetWorkspace` as the CAS base; on a definitive CAS conflict, the newly uploaded asset is removed through `DeleteWorkspaceAsset`. New assets remain reference fidelity with unspecified rights. Focused hermetic tests cover state-rendered URL refresh, update/replay, unrelated edits, both source-field edit refusal paths, stale input, and CAS cleanup after conflict. This does not establish capture behavior or shipping rights.
