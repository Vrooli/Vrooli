"""Immutable retained-rebuild worker tests with a temporary edition fixture."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from book_studio.editions import FileEditionRepository


API = Path(__file__).resolve().parents[1]
ENGINE = API / "src/book_studio/engine"
sys.path.insert(0, str(ENGINE))
import package_book
from book_studio.retained_rebuild import rebuild


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


class RetainedRebuildTests(unittest.TestCase):
    def test_rebuild_uses_temporary_renderer_output_and_preserves_edition(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "package"
            package.mkdir()
            source = json.dumps({"title": "Fixture", "figures": []}).encode()
            customization = json.dumps({"cover": {"art_asset": None}}).encode()
            renderer_manifest = json.dumps({
                "package_version": "0.1.0", "format": "trade", "layout": "default",
                "trim_override": {}, "toolchain": {"pdf": {}},
            }).encode()
            files = {
                "source.json": source,
                "customization.json": customization,
                "engine-manifest.json": renderer_manifest,
                "page-map.json": b'{"pages":[]}',
                "interior.pdf": b"retained-pdf",
                "interior.epub": b"retained-epub",
            }
            for name, data in files.items():
                path = package / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(data)
            manifest = package / ".edition.json"
            manifest.write_text(json.dumps({
                "schema": "book-studio.version-manifest.v1", "book": "fixture",
                "version": "0.1.0", "files": {name: sha256(data) for name, data in files.items()},
            }), encoding="utf-8")
            identity = sha256(manifest.read_bytes())
            store = root / "editions"
            repository = FileEditionRepository(store)
            edition = repository.import_package(manifest, identity)
            before = {
                path.relative_to(store).as_posix(): sha256(path.read_bytes())
                for path in store.rglob("*") if path.is_file()
            }
            output_roots = []
            rendered_pdf = b"fresh-rendered-pdf"

            def fake_renderer(argv, *, stdout=None, stderr=None):
                args = list(argv)
                output_root = Path(args[args.index("--root") + 1])
                output_roots.append(output_root)
                path = output_root / "fixture" / "0.1.0" / "trade" / "interior.pdf"
                path.parent.mkdir(parents=True)
                path.write_bytes(rendered_pdf)
                return 0

            with patch.object(package_book, "main", side_effect=fake_renderer):
                receipt = rebuild(store, identity)

            after = {
                path.relative_to(store).as_posix(): sha256(path.read_bytes())
                for path in store.rglob("*") if path.is_file()
            }
            verified = repository.verify(identity)
            self.assertEqual(receipt, {"edition_id": identity, "sha256": sha256(rendered_pdf)})
            self.assertEqual(before, after)
            self.assertEqual(verified.version, edition.version)
            self.assertEqual(len(output_roots), 1)
            self.assertFalse(output_roots[0].exists(), "temporary renderer output must be removed")


if __name__ == "__main__":
    unittest.main()
