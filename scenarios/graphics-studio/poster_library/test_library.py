import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE.parent) not in sys.path:
    sys.path.insert(0, str(HERE.parent))

from poster_library.store import PosterLibrary


def test_durable_library_compose_remix_showcase_and_legacy_import(tmp_path):
    store = PosterLibrary(tmp_path / "store")
    first = store.compose(
        title="Library Proof Poster", headline="Make It Unmissable",
        endline="One clear promise.", brand="VROOLI",
        archetype="typographic-poster", seed=7, work_id="library-proof",
        tags=["test", "proof"],
    )
    assert first["id"] == "library-proof-v1"
    assert first["floors"]["passed"] is True
    assert first["files"]["png"]["width"] == 1080
    export_dir = tmp_path / "export"
    written = store.export_version(first["id"], export_dir)
    assert Path(written["png"]).is_file()
    assert (export_dir / "poster-card.json").is_file()
    assert (export_dir / "poster-spec.json").is_file()
    assert (export_dir / "poster-floor-report.json").is_file()

    second = store.remix(first["id"], palette="cobalt-cream", headline="Make It Remarkable")
    assert second["id"] == "library-proof-v2"
    assert second["parent_version_id"] == first["id"]
    assert "palette" in second["remix_axes"]
    assert "headline" in second["remix_axes"]
    assert second["work_id"] == "library-proof"

    showcase = store.showcase_create(
        title="Library Proof Showcase", version_ids=[first["id"], second["id"]],
        cols=2, showcase_id="library-proof-showcase",
    )
    assert showcase["version_ids"] == [first["id"], second["id"]]
    assert showcase["files"]["sheet"]["width"] == 1600
    sheet_export = store.export_showcase(showcase["id"], tmp_path / "showcase")
    assert Path(sheet_export["sheet"]).is_file()

    legacy_file = tmp_path / "legacy.png"
    legacy_file.write_bytes(first["files"]["png"] and store.object_bytes(first["files"]["png"]["object"]))
    legacy = store.import_file(
        legacy_file, work_id="legacy-proof", title="Legacy Proof",
        tags=["legacy"], source="old/workspace/legacy.png", notes="Recovered evidence",
    )
    assert legacy["kind"] == "legacy"
    assert legacy["provenance"]["original_sha256"]
    # Importing the same bytes for the same work is idempotent.
    again = store.import_file(legacy_file, work_id="legacy-proof", title="Legacy Proof")
    assert again["id"] == legacy["id"]

    validation = store.validate()
    assert validation["ok"] is True, validation["errors"]
    assert validation["counts"]["works"] == 2
    assert validation["counts"]["versions"] == 3
    assert validation["counts"]["showcases"] == 1
    catalog = json.loads((store.dir / "catalog.json").read_text())
    assert catalog["counts"]["showcases"] == 1
    # Catalog is a lean index; full spec/card payloads stay in version manifests.
    assert "spec" not in catalog["versions"][0]
