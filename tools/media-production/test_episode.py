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
