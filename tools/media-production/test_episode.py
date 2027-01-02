"""Regression checks for reopening an episode across sibling run directories."""

import json
from pathlib import Path
import tempfile
import unittest

from episode import SCHEMA, file_hash, inspect


class EpisodeTest(unittest.TestCase):
    def test_parent_and_dependency_changes_are_detected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            parent, child = (root / "first" / "episode.json", root / "second" / "episode.json")
            for label, manifest in (("first", parent), ("second", child)):
                manifest.parent.mkdir()
                (manifest.parent / "source").write_bytes(label.encode())
                (manifest.parent / "master").write_bytes(b"mp4")
                record = {
                    "schema": SCHEMA, "series": "series", "episode": label, "format": "animation",
                    "files": [
                        {"id": "source", "role": "source", "path": "source", "carry_forward": True,
                         "provenance": "Original artwork"},
                        {"id": "master", "role": "master", "path": "master", "provenance": "Render"},
                    ],
                }
                if manifest == child:
                    record["continues"] = {
                        "path": "first/episode.json", "sha256": file_hash(parent), "reuse": ["source"],
                    }
                manifest.write_text(json.dumps(record))
                manifest.write_text(json.dumps(inspect(root, manifest, lock=True)))
            self.assertEqual(inspect(root, child)["episode"], "second")
            (parent.parent / "source").write_bytes(b"modified")
            with self.assertRaisesRegex(ValueError, "Asset changed"):
                inspect(root, child)

    def test_continuation_proves_reused_asset_bytes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "art").write_bytes(b"character rig")
            (root / "cut").write_bytes(b"mp4")
            parent, child = root / "parent.json", root / "child.json"
            record = {
                "schema": SCHEMA, "series": "series", "episode": "first", "format": "animation",
                "files": [
                    {"id": "rig", "role": "source", "path": "art", "carry_forward": True, "provenance": "Original rig"},
                    {"id": "master", "role": "master", "path": "cut", "provenance": "Render"},
                ],
            }
            parent.write_text(json.dumps(record))
            parent.write_text(json.dumps(inspect(root, parent, lock=True)))
            record["episode"] = "second"
            record["files"][0]["reuses"] = "rig"
            record["continues"] = {"path": "parent.json", "sha256": file_hash(parent), "reuse": ["rig"]}
            child.write_text(json.dumps(record))
            child.write_text(json.dumps(inspect(root, child, lock=True)))
            self.assertEqual(inspect(root, child)["files"][0]["reuses"], "rig")
            (root / "different-rig").write_bytes(b"new rig")
            record["files"][0]["path"] = "different-rig"
            child.write_text(json.dumps(record))
            with self.assertRaisesRegex(ValueError, "Reused asset differs from parent"):
                inspect(root, child, lock=True)

    def test_rejects_asset_outside_topic(self):
        with tempfile.TemporaryDirectory() as directory:
            parent = Path(directory)
            (parent / "outside").write_bytes(b"outside")
            root = parent / "topic"
            root.mkdir()
            manifest = root / "episode.json"
            manifest.write_text(json.dumps({
                "schema": SCHEMA, "series": "series", "episode": "first", "format": "animation",
                "files": [
                    {"id": "source", "role": "source", "path": "../outside"},
                    {"id": "master", "role": "master", "path": "master"},
                ],
            }))
            with self.assertRaisesRegex(ValueError, "in the research topic"):
                inspect(root, manifest, lock=True)
