# Asset-3D registry

Data-driven answer to **how Vrooli creates 3D assets**, **which model/route is allowed**, **how source images are framed**, and **which technologies a canonical mesh can be transferred to**.

This package owns declarations and generated catalogs. Executable orchestration lives in [`tools/asset-3d/`](../../tools/asset-3d/README.md). Staging camera/light recipes live in [`templates/video/craft/3d/staging.json`](../../templates/video/craft/3d/staging.json).

## Files

| Path | Purpose |
|---|---|
| `routes.json` | Generation routes: Dust image/text-to-3D-code (local open weights), TripoSR single-image mesh (MIT), authored Sand3D/Blender procedural, existing mesh. Each route states its input, default-when, why, license/commercial-use, runtime requirements, invocation, provenance and fallback. |
| `targets.json` | Cross-technology transfer targets: Blender editable scene, Three.js/WebGL, C++17 header, Minecraft Java datapack, Roblox `.rbxmx` + Luau + OBJ/GLB, and glTF/OBJ/FBX/STL interchange. Each states outputs, capabilities, requirements, verification and honest limits (including the Minecraft block palette). |
| `styles.json` | Seeded source-image prompting: shared negative prompt, four orthogonal axes (viewpoint, lighting, material finish, ground) and six object styles with prompt templates. Images are always clean, isolated, centered objects on plain backdrops. |
| `presets.json` | Starter batches (`video-props`, `product-hero`, `game-world-props`) with 14 ready briefs. Add a batch or asset here or in your own batch JSON. |
| `schema/*.json` | Contracts for routes, targets, styles and batches. |
| `bin/registry.mjs` | Validation, seeded style composition, route/license selection, target lookup and generated catalog writer. |
| `catalog/` | Generated projections (`routes.json`, `targets.json`, `styles.json`, `presets.json`, `INDEX.md`). Regenerate with `generate`; `--check` fails on drift. |

## Routes at a glance

| Route | Input | License | Commercial | Role |
|---|---|---|---|---|
| `dust-image-to-code` | image | Dust weights CC-BY-NC-4.0; runtime Apache-2.0 | **restricted** | Default local image-to-3D path; writes an editable Sand3D Python program (named parts, real dimensions, materials) then executes it to GLB. |
| `dust-text-to-code` | text | same | **restricted** | Text-only Dust program generation. |
| `triposr-image-to-mesh` | image | MIT | yes | Fast single-image colored mesh; no editable parts, hidden surfaces/scale are estimates. |
| `blender-procedural` | program | project source | yes | Deterministic authored Sand3D/Blender program; no model dependency. |
| `existing-mesh` | mesh | supplied asset | yes | Import an approved GLB/OBJ/STL/FBX and normalize/transfer it. |

`--license-policy commercial` filters `restricted`/`no` routes out of choice and refuses explicitly naming one. `--license-policy local` allows all installed local routes and records the license in the asset manifest.

## Transfer targets

`blender`, `threejs`, `cpp`, `minecraft`, `roblox` are the core cross-technology destinations; `gltf`, `obj`, `fbx`, `stl` cover interchange. A target record is sufficient to make a technology selectable; add a writer in `tools/asset-3d/transfers.py` or Blender worker when a new destination needs custom output. `minecraft` carries its data-driven block palette and `roblox`/`cpp` carry options in the target record.

## Commands

```bash
node packages/asset-3d/bin/registry.mjs validate
node packages/asset-3d/bin/registry.mjs generate [--check]
node packages/asset-3d/bin/registry.mjs list-routes
node packages/asset-3d/bin/registry.mjs list-targets
node packages/asset-3d/bin/registry.mjs list-styles
node packages/asset-3d/bin/registry.mjs list-batches
node packages/asset-3d/bin/registry.mjs show ceramic-teapot
node packages/asset-3d/bin/registry.mjs compose --brief-file brief.txt --style ceramic-studio-hero --seed 11
node packages/asset-3d/bin/registry.mjs choose-route --input image --license-policy commercial
node packages/asset-3d/bin/registry.mjs targets-for --ids blender,threejs,cpp,minecraft,roblox
```

## Add or change something (no pipeline code needed)

- **New batch or asset:** edit `presets.json` (or write a standalone batch JSON) with `id`, `title`, `brief`, optional `style`, `suit`, `largest_dimension_mm`, `source_mesh` or `source_program`. Validate and run `tools/asset-3d/asset3d.py plan --batch <id|path> --out <dir>`.
- **New source-image style or axis option:** edit `styles.json`; keep `{brief}`, `{viewpoint}`, `{lighting}`, `{material_finish}` and `{ground}` placeholders. Update `generate` catalog.
- **New generation backend:** add a route record and a backend script under `tools/asset-3d/backends/`; the pipeline dispatches on `invocation.backend`.
- **New technology target:** add a `targets.json` record with outputs/verification/limits (and options such as a block palette); add a writer if the output needs more than an interchange export.
- **New staging scene recipe:** edit `templates/video/craft/3d/staging.json`.

## Tests

```bash
node --test packages/asset-3d/bin/rules.test.mjs
node packages/asset-3d/bin/registry.mjs generate --check
```

## Boundary

The package owns declarations and catalogs only; it never runs generation. Authored scripts and prompts live with the pipeline/batches; durable media bytes and rights provenance remain with Asset Studio/Video Studio owners, while `tools/asset-3d` writes self-contained asset folders to the caller's output path. License policy is enforced at route selection and recorded in every `asset.json`.
