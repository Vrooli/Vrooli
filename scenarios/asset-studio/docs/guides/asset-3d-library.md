# 3D asset library

Asset Studio owns the durable 3D asset library under its declared `asset_3d_library` storage entry (`~/.vrooli/data/vrooli/asset-studio/asset-3d-library/`). Pipeline runs may use temporary workspaces, but finished bundles are imported here so their full file set, receipts, previews and manifests remain findable and verifiable by stable id.

## Storage

```
catalog.json                 queryable index (assets, counts, objects)
assets/<asset-id>.json       bundle manifest: native asset.json summary, every relative file -> content hash, source path, tags, verification
objects/<sha-prefix>/<sha>   content-addressed copies of every bundle file and verification receipt
```

Ingestion and export are owned by [`tools/asset-3d/library.py`](../../../tools/asset-3d/library.py); the Asset Studio API serves the read and file streaming surface:

- `GET /api/v1/asset-3d` — catalog index
- `GET /api/v1/asset-3d/assets/{id}` — full bundle manifest
- `GET /api/v1/asset-3d/assets/{id}/file/{relative-path}` — exact archived file bytes (e.g. `mesh/model.glb`, `targets/blender/scene.blend`)
- `GET /api/v1/asset-3d/assets/{id}/preview` — `mesh/preview.png` when present

## Import, export and validate

```bash
# Import a completed asset-3d bundle (every file under the directory is archived)
python3 tools/asset-3d/library.py import-bundle path/to/asset-bundle \
  --asset-id ceramic-teapot --title "Ceramic Teapot" \
  --tags proof,video-props --notes "Dust CC-BY-NC proof; internal use" \
  --verification path/to/verification.json

# Import a single recovered mesh
python3 tools/asset-3d/library.py import-file path/to/mesh.glb \
  --asset-id legacy-mesh --title "Legacy Mesh" --tags recovered

python3 tools/asset-3d/library.py list [--query teapot --tags proof] [--json]
python3 tools/asset-3d/library.py show ceramic-teapot --json
python3 tools/asset-3d/library.py export ceramic-teapot ./exported-bundle
python3 tools/asset-3d/library.py validate
python3 tools/asset-3d/library.py reindex
```

The 2026-12-15 reconciliation archived the `video-props-proof` ceramic teapot bundle (54 files: canonical GLB, LODs, Blender/Three.js/C++/Minecraft/Roblox/interchange targets and receipts), two earlier loose mesh files recovered from `/tmp/opencode` (`mug.glb`, `box.glb`), and two pipeline smoke-test fixture bundles. Those recovered test fixtures are tagged `tmp-evidence`/`test-fixture` and are not design deliverables.
