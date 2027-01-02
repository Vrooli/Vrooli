import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).resolve().parents[1] / "tools/generate_endpoint_table.py"
sys.path.insert(0, str(MODULE_PATH.parent))
SPEC = importlib.util.spec_from_file_location("generate_endpoint_table", MODULE_PATH)
GENERATOR = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(GENERATOR)


class GenerateEndpointTableTests(unittest.TestCase):
    def test_renders_manifest_rows_in_stable_order_and_escapes_cells(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "endpoints.json"
            manifest.write_text(
                json.dumps(
                    {
                        "endpoints": [
                            {"id": "b", "category": "z", "method": "POST", "path": "/z|b", "summary": "Z | B"},
                            {"id": "a", "category": "a", "method": "GET", "path": "/a", "summary": "A"},
                        ]
                    }
                )
            )
            self.assertEqual(
                GENERATOR.render_table(manifest),
                "| Method | Path | Summary |\n|---|---|---|\n"
                "| `GET` | `/a` | A |\n| `POST` | `/z\\|b` | Z \\| B |",
            )

    def test_rejects_duplicate_endpoint_ids(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "endpoints.json"
            row = {"id": "same", "method": "GET", "path": "/x", "summary": "x"}
            manifest.write_text(json.dumps({"endpoints": [row, row]}))
            with self.assertRaisesRegex(ValueError, "duplicate endpoint id"):
                GENERATOR.render_table(manifest)

    def test_checked_in_reference_matches_owner_manifest(self):
        reference = GENERATOR.REFERENCE.read_text()
        self.assertEqual(
            GENERATOR.replace_block(reference, GENERATOR.render_table()),
            reference,
        )

    def test_replaces_only_a_single_ordered_marker_pair(self):
        document = "before\n" + GENERATOR.BEGIN + "\nold\n" + GENERATOR.END + "\nafter\n"
        self.assertEqual(
            GENERATOR.replace_block(document, "new"),
            "before\n" + GENERATOR.BEGIN + "\nnew\n" + GENERATOR.END + "\nafter\n",
        )
        with self.assertRaisesRegex(ValueError, "exactly one"):
            GENERATOR.replace_block(document.replace(GENERATOR.BEGIN, ""), "new")


if __name__ == "__main__":
    unittest.main()
