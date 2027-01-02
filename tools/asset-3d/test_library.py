import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from library import Asset3DLibrary


def test_import_bundle_file_export_validate(tmp_path):
    bundle = tmp_path / "bundle"
    (bundle / "mesh").mkdir(parents=True)
    (bundle / "mesh" / "model.glb").write_bytes(b"glb-bytes")
    (bundle / "mesh" / "preview.png").write_bytes(b"png-bytes")
    (bundle / "asset.json").write_text(json.dumps({"schema": "vrooli.asset-3d/v1", "id": "demo", "title": "Demo", "kind": "prop", "route": {"id": "existing-mesh"}, "license": {"commercial_use": "yes"}}))
    lib = Asset3DLibrary(tmp_path / "store")
    record = lib.import_bundle(bundle, asset_id="demo-model", title="Demo Model", tags=["proof"], verification_path=None)
    assert record["id"] == "demo-model"
    assert record["counts"]["files"] == 3
    assert lib.validate()["ok"] is True
    out = tmp_path / "out"
    written = lib.export_asset("demo-model", out)
    assert (out / "mesh/model.glb").read_bytes() == b"glb-bytes"
    assert "mesh/model.glb" in written
    # idempotence guard
    try:
        lib.import_bundle(bundle, asset_id="demo-model", title="Demo Model")
    except Exception as exc:
        assert "already exists" in str(exc)
    else:
        raise AssertionError("duplicate asset id accepted")


def test_import_file_and_stale_catalog_validation(tmp_path):
    source = tmp_path / "prop.glb"
    source.write_bytes(b"glb-prop")
    lib = Asset3DLibrary(tmp_path / "store")
    rec = lib.import_file(source, asset_id="prop", title="Prop", tags=["test"])
    assert rec["counts"] == {"files": 1, "bytes": 8}
    assert json.loads((lib.dir / "catalog.json").read_text())["counts"]["assets"] == 1
    assert lib.validate()["ok"] is True
