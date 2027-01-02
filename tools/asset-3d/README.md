# Asset-3D pipeline

Batch image/text-to-3D generation and programmatic transfer to the technologies Vrooli uses for video and games.

```
batch briefs (JSON)
  ├─ seeded style card + route/license choice      packages/asset-3d
  ├─ source image generation (image-tools)          one clean isolated object
  ├─ 3D generation backend
  │    Dust 2B/4B/9B -> Sand3D Python -> GLB        (local, editable 3D-as-code; weights CC-BY-NC)
  │    TripoSR -> GLB                               (MIT single-image mesh)
  │    Sand3D/Blender program -> GLB                (deterministic authored/imported)
  └─ canonical normalize + inspect + LODs + preview
       ├─ Blender   scene.blend + preview.png + recipe manifest
       ├─ Three.js  model.glb + ES module + preview.html
       ├─ C++17     mesh_asset.hpp + main.cpp (g++ verified)
       ├─ Minecraft datapack + palette + blocks.json
       ├─ Roblox    voxel_model.rbxmx + import.luau + model.obj/glb
       └─ glTF/OBJ/FBX/STL interchange
```

The canonical asset is always **GLB in metres**, centered on X/Y with its base at Z=0, with an `asset.json` manifest, mesh inspection, LODs, preview render and per-target receipts.

## Quick start

```bash
python3 tools/asset-3d/asset3d.py doctor

# Plan a batch (seeded style/route/targets, license policy enforced)
python3 tools/asset-3d/asset3d.py plan --batch video-props \
  --out /tmp/asset3d/video-props --seed 11 --license-policy local \
  --assets ceramic-teapot --targets blender,threejs,cpp,minecraft,roblox,obj

# Full chain on the planned workspace
python3 tools/asset-3d/asset3d.py run --batch-dir /tmp/asset3d/video-props
# or run stages explicitly:
python3 tools/asset-3d/asset3d.py generate-images --batch-dir /tmp/asset3d/video-props --image-model flux-2-klein-4b
python3 tools/asset-3d/asset3d.py generate-3d --batch-dir /tmp/asset3d/video-props
python3 tools/asset-3d/asset3d.py normalize --batch-dir /tmp/asset3d/video-props
python3 tools/asset-3d/asset3d.py transfer --batch-dir /tmp/asset3d/video-props --to blender,threejs,cpp,minecraft,roblox,obj
python3 tools/asset-3d/asset3d.py verify --batch-dir /tmp/asset3d/video-props

# One-command chain
python3 tools/asset-3d/asset3d.py run --batch video-props \
  --assets ceramic-teapot --out ~/.vrooli/data/vrooli/asset-3d/batches/teapot \
  --seed 11 --targets blender,threejs,cpp,minecraft,roblox,obj
```

Existing/approved meshes skip image and model generation:

```bash
python3 tools/asset-3d/asset3d.py plan --batch my-batch.json --out /tmp/asset3d/x --skip-images
# batch assets may set "source_mesh": "/abs/path/model.glb" (route existing-mesh)
```

## Commands

| Command | Outputs |
|---|---|
| `doctor` | Checks registry, Blender, Sand3D/Dust runtimes, cached Dust model, image-tools, compiler, node, staging recipes. |
| `plan` | Batch workspace with `brief.json`, seeded `style_card`, chosen route/license, targets and initial `asset.json`. Re-planning preserves completed stages. |
| `generate-images` | `source/image.png` + `source/image-generation.receipt.json` via `image-tools ai generate` (or copies an existing `source_image`). |
| `generate-3d` | `source/program.py` (Dust/Sand3D), `source/raw.glb`, generation and confined execution receipts. |
| `normalize` | `mesh/model.glb`, `mesh/lods/model.lod*.glb`, `mesh/inspection.json`, `mesh/preview.png` from a data-driven staging recipe. |
| `transfer` | Per-target folders and receipts; creates a staged Blender `.blend`, Three.js module/preview, C++ header, Minecraft datapack, Roblox model and interchange exports. |
| `verify` | `verification.json` + per-asset results; checks hashes, GLB/PNG structure, C++ compile/run, Minecraft commands/palette, Roblox XML/Luau/OBJ/GLB. Exits non-zero on any failure. |
| `run` | Chains plan → images → 3D → normalize → transfer → verify. |
| `registry <cmd>` | Passthrough to `packages/asset-3d/bin/registry.mjs` list/show commands. |
| `library.py import-bundle|import-file|list|show|export|validate|reindex` | Archive finished bundles/files into Asset Studio's durable 3D library (`~/.vrooli/data/vrooli/asset-studio/asset-3d-library/`); see [`scenarios/asset-studio/docs/guides/asset-3d-library.md`](../../scenarios/asset-studio/docs/guides/asset-3d-library.md). |

Useful flags: `--license-policy commercial` (excludes Dust/non-commercial routes), `--route`, `--style`, `--recipe` (staging recipe), `--voxel-resolution`, `--max-cpp-vertices`, `--max-new-tokens`, `--temperature`, `--dust-model`, `--assets`, `--targets`, `--to`, `--force`.

## Asset folder

```
<out>/<asset-id>/
  brief.json
  asset.json                 vrooli.asset-3d/v1 manifest (route, license, state, hashes)
  source/
    image.png, image-generation.receipt.json
    program.py, generation.dust.receipt.json, execution.sand3d.receipt.json
    raw.glb
  mesh/
    model.glb                canonical GLB in metres
    lods/model.lod1.glb, model.lod2.glb
    inspection.json
    preview.png
  targets/
    blender/  scene.blend, scene_manifest.json, preview.png, scene_recipe.json
    threejs/  model.glb, asset.module.js, preview.html, README.md
    cpp/      mesh_asset.hpp, main.cpp, compile_receipt.json, README.md
    minecraft/ pack.mcmeta, data/<ns>/functions/place.mcfunction, blocks.json, README.md
    roblox/   voxel_model.rbxmx, import.luau, model.obj, model.glb, README.md
    obj|fbx|stl/ model.*
  work/                      Blender specs/logs, intermediate mesh/voxel arrays
```

Runtime outputs belong outside the repo. The pipeline writes only under `--out`; nothing is copied into `docs/` or scenario source trees.

## Runtime setup

The pipeline needs Node (registry), Blender (normalize/transfer/preview), and Python 3 with Pillow/numpy (image-tools is optional for existing-image batches). Dust additionally needs two cached runtimes:

```bash
tools/asset-3d/bootstrap.sh                 # Sand3D (Py3.13 + bpy) and Dust inference (Py3.12 + torch/transformers)
tools/asset-3d/bootstrap.sh --with-dust-model  # also download Sandflow/dust-research-v1-2b (~5.1 GB; CC-BY-NC-4.0)
```

Paths default to `~/.vrooli/cache/asset-3d/{sand3d-venv,dust-venv}` and `~/.vrooli/data/vrooli/asset-3d/models/dust-research-v1-2b`; override with `ASSET3D_SAND3D_PYTHON`, `ASSET3D_DUST_PYTHON`, `ASSET3D_DUST_MODEL`, `ASSET3D_BLENDER`, `ASSET3D_TRIPOSR_PYTHON`, `ASSET3D_TRIPOSR_SOURCE`, `ASSET3D_TRIPOSR_MODEL`, `ASSET3D_IMAGE_TOOLS`.

TripoSR (MIT) works through `image-tools ai image-to-object` when that backend is installed/enabled, or locally when `ASSET3D_TRIPOSR_SOURCE` and `ASSET3D_TRIPOSR_MODEL` point at the pinned source profile and weights and `ASSET3D_TRIPOSR_PYTHON` has torch/trimesh/omegaconf/einops/scikit-image/transformers.

## How the pieces fit

- **Routes, styles, targets, batches:** [`packages/asset-3d/`](../../packages/asset-3d/README.md). No code change needed to add a batch, style, target declaration or palette.
- **Staging/camera/light recipes:** [`templates/video/craft/3d/staging.json`](../../templates/video/craft/3d/staging.json). The same recipes drive preview renders and Blender scene targets, linking 3D assets to video production.
- **Video ecosystem:** [`templates/video/adapters/asset-3d.json`](../../templates/video/adapters/asset-3d.json) makes the pipeline discoverable in Video Studio's adapter registry; `blender` and `threejs` adapters advertise GLB/export inputs.
- **License enforcement:** `plan` calls the registry with the selected license policy; `verify` refuses a commercial-policy manifest whose chosen route is not commercially cleared. Every manifest records model weights, runtime and notes.
- **Confined program execution:** Dust output is untrusted code. `backends/run_sand3d.py` applies an AST policy, restricted builtins/imports, blocks Sand3D file I/O except our export, runs in a clean temp cwd with rlimits and a timeout. Use OS/container isolation for hostile inputs; do not run arbitrary internet programs.
- **Session provenance:** Dust receipt records model config/weights SHA-256, form/joints/dimension, prompt hash, tokens, latency; Sand3D execution receipt records program hash and output hash; normalize and transfer receipts record canonical GLB hash and every produced file hash.

## What the proof run produced

A real end-to-end run on 2026-12-15 lives at:

`~/.vrooli/data/vrooli/asset-3d/batches/video-props-proof/ceramic-teapot/`

- Source image: `image-tools ai generate` with `flux-2-klein-4b` from the seeded `ceramic-studio-hero` style prompt (seed 11).
- Dust 2B image-to-code: 109-line Sand3D program (teapot body, lid, spout, loop handle, ceramic/blue material), 1,376 output tokens, ~29 s decode, ~99 s total generation; confined Sand3D execution to GLB in 2.8 s.
- Normalized mesh: 44,592 triangles; preview render + 2 LODs.
- Verified targets: Blender `.blend` + manifest/preview, Three.js module + preview, C++ header compiled and ran, Minecraft datapack with 2,488 voxels, Roblox `.rbxmx` + Luau + OBJ/GLB, OBJ interchange — 30 checked files, `verification.json` ok.
- License: Dust weights **CC-BY-NC-4.0 (non-commercial)**. Run with `--license-policy commercial` to force a commercially cleared route such as TripoSR (MIT) or authored Sand3D.

## Tests

```bash
cd tools/asset-3d && python3 -m pytest -q
node --test ../../packages/asset-3d/bin/rules.test.mjs
```

`test_asset3d.py` covers staging recipes, seeded planning, license filtering, the full fixture chain through every core target (including real C++ compile/run), tamper detection and error paths. Dust/TripoSR model inference is not run in unit tests; the proof run above exercises it.

## Limits and next steps

- Dust produces stylized solid geometry with material colours, not UV textures; one image cannot verify hidden surfaces or true metric scale.
- Voxel targets trade fine geometry for block-native forms; the exact mesh remains in GLB/OBJ.
- Completed bundles should be imported into Asset Studio's durable 3D library (`python3 tools/asset-3d/library.py import-bundle <dir> --asset-id ... --title ...`), which archives every file content-addressed under `~/.vrooli/data/vrooli/asset-studio/asset-3d-library/` and serves it through `/api/v1/asset-3d`. The pipeline output directory remains the working/render receipt path, not the final library home.
- Multi-view source generation (four consistent views/turnaround sheet) and texture baking/UVs are the next quality lever; the route/style/pipeline contracts already accept repeated `--image` views in Dust.
