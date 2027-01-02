"""Authorized worker for immutable retained-edition PDF rebuilds."""
from __future__ import annotations

import argparse
import contextlib
import hashlib
import io
import json
import re
import shutil
import sys
import tempfile
from pathlib import Path

from .editions import FileEditionRepository


ENGINE = Path(__file__).resolve().parent / "engine"
EDITION_ID = re.compile(r"^[0-9a-f]{64}$")
FORMATS = {"letter", "trade", "large_print"}


def _artifact(editions: FileEditionRepository, identity: str, name: str, target: Path) -> None:
    with editions.open_artifact(identity, name) as source, target.open("wb") as output:
        shutil.copyfileobj(source, output)


def rebuild(store: Path, identity: str) -> dict[str, str]:
    if not EDITION_ID.fullmatch(identity):
        raise ValueError("invalid edition identity")
    editions = FileEditionRepository(store)
    edition = editions.verify(identity)
    if edition.kind != "editable":
        raise ValueError("only editable retained editions can be rebuilt")
    required = {"source.json", "customization.json", "engine-manifest.json"}
    if not required <= edition.files.keys():
        raise ValueError("retained edition lacks production renderer inputs")

    with editions.open_artifact(identity, "engine-manifest.json") as stream:
        manifest = json.load(stream)
    with editions.open_artifact(identity, "source.json") as stream:
        source_data = json.load(stream)
    version = manifest.get("package_version")
    format_name = manifest.get("format")
    layout = manifest.get("layout", "default")
    if not isinstance(version, str) or not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", version):
        raise ValueError("retained edition has no valid package version")
    if format_name not in FORMATS:
        raise ValueError("retained edition has no supported print format")
    if not isinstance(layout, str) or Path(layout).name != layout:
        raise ValueError("retained edition references an unavailable renderer layout")

    sys.path.insert(0, str(ENGINE))
    import package_book
    from build_interior import layout_file

    layout_file(layout)

    with tempfile.TemporaryDirectory(prefix="book-studio-retained-rebuild-") as temporary:
        root = Path(temporary)
        inputs = root / "inputs"
        inputs.mkdir(mode=0o700)
        source_path = inputs / "source.json"
        customization_path = inputs / "customization.json"
        _artifact(editions, identity, "source.json", source_path)
        _artifact(editions, identity, "customization.json", customization_path)
        argv = [
            str(source_path), "--version", version, "--root", str(root / "output"),
            "--format", format_name, "--layout", layout,
            "--customization", str(customization_path), "--print-pdf",
        ]

        trim = manifest.get("trim_override") or {}
        if trim.get("packaged_path") and "trim.json" in edition.files:
            trim_path = inputs / "trim.json"
            _artifact(editions, identity, "trim.json", trim_path)
            source_version = trim.get("source_version")
            if not source_version:
                raise ValueError("retained trim override has no source version")
            argv.extend(["--trim", str(trim_path), "--source-version", source_version])
        pdf = manifest.get("toolchain", {}).get("pdf", {})
        if isinstance(pdf, dict) and pdf.get("print_locators"):
            argv.append("--print-locators")

        customization = json.loads(customization_path.read_text(encoding="utf-8"))
        if customization.get("cover", {}).get("art_asset"):
            cover = next((name for name in edition.files if name.startswith("cover-art.")), None)
            if cover is None:
                raise ValueError("retained edition lacks its configured cover asset")
            cover_path = inputs / Path(cover).name
            _artifact(editions, identity, cover, cover_path)
            argv.extend(["--cover-art-file", str(cover_path), "--cover-art-sha256", edition.files[cover]])

        for figure in source_data.get("figures", []):
            asset = figure.get("path")
            if not isinstance(asset, str) or asset not in edition.files:
                raise ValueError("retained edition lacks a declared figure asset")
            asset_path = (ENGINE / asset).resolve(strict=True)
            if not asset_path.is_relative_to(ENGINE.resolve()) or hashlib.sha256(asset_path.read_bytes()).hexdigest() != edition.files[asset]:
                raise ValueError(f"renderer figure asset differs from retained edition: {asset}")

        output = io.StringIO()
        try:
            result = package_book.main(argv, stdout=output, stderr=output)
        except SystemExit as error:
            raise RuntimeError(f"production renderer exited with status {error.code}: {output.getvalue()}") from error
        if result != 0:
            raise RuntimeError(f"production renderer failed: {output.getvalue()}")
        slug = re.sub(r"[^a-z0-9]+", "-", source_data["title"].lower()).strip("-")
        pdf_path = root / "output" / slug / version / format_name / "interior.pdf"
        if pdf_path.is_symlink() or not pdf_path.is_file():
            raise RuntimeError("production renderer did not write its expected PDF")
        output_hash = hashlib.sha256(pdf_path.read_bytes()).hexdigest()

    editions.verify(identity)
    return {"edition_id": identity, "sha256": output_hash}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("edition_id")
    args = parser.parse_args()
    try:
        print(json.dumps(rebuild(args.store_dir, args.edition_id), sort_keys=True))
    except (OSError, ValueError, KeyError, TypeError, RuntimeError) as error:
        parser.exit(2, f"{error}\n")


if __name__ == "__main__":
    main()
