# RCL workspace region source v1

`workspaces export-region-source <workspace-id> --page <page-id> --state
<state-id> --region-id <stable-id> --output <file.tsx>` lowers a workspace
state's `TemplateNode` layout into readable React TSX. An optional `--display`
selects a display when the state id is ambiguous; `--component` selects the
generated component name. The command also writes a deterministic JSON receipt
to `<file.tsx>.receipt.json` and a complete `GetWorkspace` response snapshot as
`<file.tsx>.workspace.json`; `--receipt` and `--snapshot` select other paths.

The layout must contain at least one named `slot` node. Slot IDs become
optional `ReactNode` properties on the component's `slots` prop. The receiver
continues to supply controls, callbacks, async status, error behavior, and
product state through those slots. Imported `button` and `input` nodes also
become receiver-owned slots. Their fallback is a disabled native control that
preserves its visible label and bounded presentation metadata; it has no
callback, does not submit a form, and never carries a captured field value.
Generated control slot IDs use `control-<node-id-slug>-<first-12-hex-digits-of-sha256>` so they remain stable when a layout node keeps its identity, stay readable, and avoid collisions between similar labels. The receiver can replace each fallback with an accessible product control and own its behavior, validation, async state, and data.

Supported authored nodes are `page`, `stack`, `row`, `grid`, `surface`, `card`,
`text`, `divider`, `spacer`, `slot`, `button`, and bounded `input` controls
(`text`, `email`, `number`, `search`, `tel`, `url`, `textarea`, `select`,
`checkbox`, and `radio`). Select options must use receiver-local `option-N`
values. Imported `css` and authored `sourceStyle` declarations are normalized
to React style properties after safety checks. The generator refuses images,
unknown node types and control types, unsafe style values, malformed or
duplicate options/slots, missing IDs, and oversized trees.

The source mapping carries numeric gap, padding, height, radius and grid-column
values; row wrapping; grow; supported alignment and justification; and
`surface` background choices (`default`, `surfaceAlt`, and `accent`). Every
generated dimension can be overridden with `--rcl-region-<region>-gap` for the
region gap, or `--rcl-region-<region>-node-<node>-<property>` for a node's
`gap`, `padding`, `min-height`, `block-size`, `radius`, or `columns`. Names
preserve authored stable region and node IDs. Exact shared spacing values (4,
8, 12, 16, 24, 32, 40 and 48px) use `--space-3xs` through `--space-2xl`, and
6, 8, 16 and 9999px radii use `--radius-control`, `--radius-panel`,
`--radius-overlay` and `--radius-pill`; each token has its literal pixel
fallback. Other values remain literal fallbacks behind the region override.
Colors allow per-node overrides, then use receiver semantic tokens
`--color-surface`, `--color-surface-muted`, `--color-primary`,
`--color-foreground`, or `--color-primary-foreground`, followed by a validated
workspace palette color from direct `theme_json` palette keys (`surface`, `surfaceAlt`,
`accent`, `ink`, `accentInk`) and then a built-in fallback. Only hex and
numeric rgb/hsl forms are accepted from the workspace palette; malformed
JSON, absent entries, and invalid colors fall back safely. `sourceStyle` keeps
safe CSS properties and values; unsupported color strings and dimensions
outside 0..10000 are refused. Static text and heading/title mapping to `h2`
remain literal. This is a readable layout translation, not a claim of
screenshot or device fidelity.

Generated source carries the RCL workspace, page, display, and state ids and
revision in its header and in a typed `<ComponentName>Source` constant
(`schema: "rcl.workspace-region-source/v1"`). Scenario callers can use that
identity to construct a workspace handoff without parsing generated source
comments. The constant is provenance only; receiver behavior and update
lineage remain owned by the scenario. The output also includes exactly one
stable `data-rcl-region` identity and `data-rcl-region-version` marker pair on
the same JSX opening element. Receiver
attributes may be inserted between the markers or reorder them without changing
lineage identity. Missing, duplicated, or split markers are refused.
Writing a new export path is allowed; replacing an existing file requires its
exact reviewed SHA-256 through `--replace-sha256`. The receipt records the
received workspace provenance and revision, selected workspace/page/display/
state identities, stable region id/version, absolute generated source path,
source SHA-256 and byte length, the snapshot path/hash/length, and the SHA-256
of `theme_json` when present. The snapshot is serialized from the exact
`GetWorkspace` response and the receipt's `snapshot_sha256` binds its bytes.
Existing receipts and snapshots also require review: pass their exact digests
with `--receipt-replace-sha256` and `--snapshot-replace-sha256`. All three
outputs are checked before any write.
Receipt v1 is specified by
[workspace-region-source-export-receipt-v1](workspace-region-source-export-receipt-v1.schema.json).
It is a local consistency/provenance record: it does not cryptographically
authenticate the caller, validate the server, or prove authorization or rights.
The theme digest records the token input used to produce the validated preview
fallbacks described above. The receiver's semantic variables remain runtime
overrides, so its token values control the installed component.

When the selected page has typed `WorkspacePage.source_identity`, the export
receipt carries that upstream capture identity in its optional
`source_identity` object. This lets the scenario-code consumer retain the
public page URL, frozen HTML digest, mapped-page baseline digest, capture id,
and manifest digest alongside the exported workspace revision. See
[workspace page source identity v1](workspace-page-source-identity-v1.md).

`workspaces preview-region-update --base <old.tsx> --receiver <current.tsx>
--proposed <new.tsx> --report <new-report.json>` performs an offline,
three-way source merge preview. The report binds all three inputs by SHA-256 and
records their RCL workspace, page, display, state, stable region id/version,
and base/proposed revisions. It rejects different source locations/regions,
a receiver whose generated origin revision differs from the saved baseline,
or a proposed revision older than the baseline.
Clean report contains the merged source; an overlapping edit produces a
conflict report without merged output. This preview creates a new report file
and does not write receiver code or advance a baseline. The bounded merge uses
line hunks and can combine disjoint text edits when both sides change one JSX
line, such as receiver-owned attributes beside RCL-owned style properties.
Overlapping text edits remain conflicts. The merge does not yet identify
`data-rcl-node` regions when edits span multiple lines. See
[workspace-region-source-merge-v1](workspace-region-source-merge-v1.schema.json).

`workspaces install-region-source --root <scenario> --source <file.tsx>
--target <relative.tsx>` installs only at a new path inside the scenario and
creates a `.vrooli/rcl-region-sync/<region-id>.json` lineage receipt (or the
new path selected with `--lineage`). The receipt pins the RCL source baseline,
scenario root, receiving path, and installed content digest. Parent folders
are created only for the receipt; receiver target folders must already exist.
Symlinked paths and traversal outside the scenario root are refused.

`workspaces update-region-source --root <scenario> --lineage <receipt.json>
--proposed <new.tsx> --report <new-report.json>` writes a review report and
does not mutate either source file by default. Add `--apply` to apply a clean
merge and atomically advance the receipt. Conflicts still produce a report and
leave source and receipt unchanged. Applying an update stores one reversible
snapshot; `workspaces undo-region-source --root <scenario> --lineage
<receipt.json>` restores it only while the receiver still matches the recorded
digest. A newer receiver edit blocks undo. Each applied update replaces the
single undo snapshot. These operations provide source-level install/update
plumbing, not proof that an authentic RCL workspace was installed or consumed
by a receiving product. The receipt shape is described by
[workspace-region-source-lineage-v1](workspace-region-source-lineage-v1.schema.json).

Applying an exact replay of the current RCL baseline is a clean no-op when its
merged output already equals the receiver source. The command writes its merge
report and explicitly says that the baseline is already applied; it leaves the
receiver and lineage receipt byte-identical, including the saved undo snapshot.

The Personal Planner Plan seam keeps scheduling behavior in `PlanPage.tsx` and
passes four live slots through a `slots` object whose keys match the generated
component contract (`composer`, `job-status`, `feedback`, and `proposal`). Its
current source artifact identifies workspace
`ws_8824bf94f5bf6ce102bd32f7c494c8a3` and is consumed at
`scenarios/personal-planner/ui/src/components/ScheduleRangeRegionLayout.generated.tsx`.
The receiving wrapper owns visibility and the generated layout owns slot
placement. The first PP8 preview/applied reports and
`scenarios/personal-planner/.vrooli/rcl-region-sync/schedule-range.json` bind
the merge inputs, output, and revision 2 lineage digest; the applied digest
matches the module. The update preserved an accessible region name added by
the receiver. Focused region and Plan tests pass (54). This establishes
source-level integration and the first receiver-edit-preserving update. A
normal RCL owner save advanced the workspace to revision 3, then
`export-region-source` retained the exact source, versioned receipt, and full
workspace snapshot under the EX15 run's `evidence/rcl-region-source` folder.
The second preview and applied reports in
`~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/quality/pp8/rcl-schedule-range/PP8-RCL-region-update-2-*` bind the
revision-2 base, current receiver, exact revision-3 proposal, and merged
output. The applied digest matches the generated module and lineage receipt;
the update preserved the receiver's accessible name and
`data-planner-region` marker while applying token-backed 16px stack spacing.
This establishes two source-level owner updates and a receiver edit across the
second update. Independent replay, served behavior, screenshot, device, and
usability evidence remain unestablished.
