---
name: "asset-3d"
description: "Generate 3D assets in batches from seeded object images or briefs with local image-to-3D models, then transfer the canonical GLB to Blender, Three.js, C++, Minecraft, Roblox and interchange formats through the data-driven registry."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["3d", "assets", "blender", "threejs", "cpp", "minecraft", "roblox", "batch", "dust", "triposr", "video"]
  icon: "box"
  status: "active"
  revision: 1
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "image-tools", "video-studio"]
    commands: [
      "python3 tools/asset-3d/asset3d.py",
      "node packages/asset-3d/bin/registry.mjs",
      "image-tools ai generate",
      "blender --background"
    ]
  origin:
    kind: "authored"
---
## Practice focus: 3D Assets Across Technologies

Read the data before producing: routes/styles/targets/batches live in `packages/asset-3d/` and staging camera/light recipes live in `templates/video/craft/3d/staging.json`. Do not paste model settings or target options into this skill.

### Production loop

1. **Check the host** — `python3 tools/asset-3d/asset3d.py doctor`. Missing runtimes are created by `tools/asset-3d/bootstrap.sh`; model weights are optional and downloaded only with `--with-dust-model` or `--with-triposr`.
2. **Plan a batch** — `python3 tools/asset-3d/asset3d.py plan --batch <preset-id|batch.json> --out <dir> --seed N --license-policy local|commercial --targets blender,threejs,cpp,minecraft,roblox,obj`. Planning composes a seeded style card (viewpoint, lighting, finish, ground) and chooses a route from the registry.
3. **Generate or import source** — run `generate-images` for clean isolated object images with `image-tools ai generate` (or use a batch asset's `source_image` / `source_mesh` / `source_program`). One object per image, centered on a plain light backdrop, no text.
4. **Generate 3D** — `generate-3d` dispatches on the route backend: `dust` writes an editable Sand3D program and executes it in a confined runner; `triposr` reconstructs a mesh; `procedural` runs an authored Sand3D program; `existing` normalizes a supplied mesh.
5. **Normalize + preview** — `normalize` scales the longest side to `largest_dimension_mm`, centres the base on Z=0, exports canonical GLB + LODs + inspection, and renders a preview with a staging recipe matched to the asset's suit/kind.
6. **Transfer** — `transfer --to ...` writes destination-native artifacts (Blender scene, Three.js module/preview, C++17 header, Minecraft datapack, Roblox `.rbxmx`/Luau/OBJ/GLB, interchange). Every target folder has a receipt with hashes, options and limits.
7. **Verify** — `verify` re-hashes every file, checks GLB/PNG/XML/commands and compiles+runs the C++ target when a compiler exists. A batch is done only when `verification.json` says `ok: true`.

A one-command chain is `python3 tools/asset-3d/asset3d.py run --batch <id|path> --out <dir> ...`.

### Durable 3D library (Asset Studio)

Temporary batch folders are not the final home. Import completed bundles (or recovered loose meshes) into Asset Studio's declared `asset_3d_library` storage so they remain discoverable by stable id:

```bash
python3 tools/asset-3d/library.py import-bundle <bundle-dir> --asset-id <id> --title "<title>" --tags <tags> [--verification <verification.json>]
python3 tools/asset-3d/library.py import-file <mesh-file> --asset-id <id> --title "<title>" --tags recovered
python3 tools/asset-3d/library.py list|show <id>|export <id> <out-dir>|validate
```

Library path: `~/.vrooli/data/vrooli/asset-studio/asset-3d-library/`; API: `GET /api/v1/asset-3d`, `/assets/{id}`, `/assets/{id}/preview`, `/assets/{id}/file/{path}`. See `scenarios/asset-studio/docs/guides/asset-3d-library.md`.

### License and rights boundary

- **Dust research weights are CC-BY-NC-4.0 (non-commercial).** The default `local` policy allows them for research/internal work and records the restriction in every `asset.json`. Use `--license-policy commercial` to exclude restricted routes (and fail closed if one is forced); that selects TripoSR (MIT) or authored/existing routes.
- Dust and TripoSR infer hidden surfaces and scale from limited views; those are estimates, not measurements. Record any AI-generated disclosure and inspect meshes before physical or publication use.
- Never copy model assets or other creators' scripts into generated videos; generated programs belong to the project and keep their model/prompt provenance.

### How to extend

- Add a batch/asset: edit `packages/asset-3d/presets.json` or pass a batch JSON. No pipeline change.
- Add a source-image style or axis: edit `packages/asset-3d/styles.json`, then `node packages/asset-3d/bin/registry.mjs generate`.
- Add a technology target or palette/options: edit `packages/asset-3d/targets.json`; add a writer in `tools/asset-3d/transfers.py` only when interchange exports are not enough.
- Add a model route/backend: add a route record + backend script under `tools/asset-3d/backends/`, then `node packages/asset-3d/bin/registry.mjs validate`.
- Add a staging recipe: edit `templates/video/craft/3d/staging.json`.

### Failure modes

- A busy or multi-object source image; tiny/cropped object; text baked into generated art
- Running model-generated code without the confined runner
- Ignoring license policy when producing commercial marketing/video work
- Treating voxel Minecraft/Roblox output as the exact mesh instead of a block-native approximation
- Claiming a target completed without `verify` receipts and file hashes
- Writing generated binaries into the repository instead of the caller's output directory

### Where the evidence lives

- `packages/asset-3d/README.md` — routes, styles, targets, batches and registry commands
- `tools/asset-3d/README.md` — pipeline contract, outputs, runtime setup and proof run
- `templates/video/craft/3d/staging.json` — staging/camera/light recipes
- `docs/research/asset-3d/README.md` — Dust/TripoSR research notes, proof evidence and limits
- `templates/video/adapters/asset-3d.json` — adapter declaration for Video Studio
- `scenarios/asset-studio/docs/guides/asset-3d-library.md` — durable Asset Studio 3D library store, import/export and API
- `tools/asset-3d/library.py` — bundle/file import, catalog, export and validation CLI
