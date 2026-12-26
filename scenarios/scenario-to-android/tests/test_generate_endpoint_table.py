import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).resolve().parents[1] / "tools/generate_endpoint_table.py"
SPEC = importlib.util.spec_from_file_location("scenario_to_android_endpoint_table", MODULE_PATH)
GENERATOR = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(GENERATOR)


class GenerateEndpointTableTests(unittest.TestCase):
    def test_checked_in_table_matches_generated_owner_manifest(self):
        reference = GENERATOR.REFERENCE.read_text()
        self.assertEqual(
            GENERATOR.replace_block(reference, GENERATOR.render_table()),
            reference,
        )

    def test_renders_transport_reason_and_escapes_table_cells(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "endpoints.json"
            manifest.write_text(
                json.dumps(
                    {
                        "endpoints": [
                            {"id": "rest", "category": "z", "method": "GET", "path": "/api/v1/x", "summary": "A | B", "rest_exception": {"reason": "ops_probe"}},
                            {"id": "rpc", "category": "a", "method": "POST", "path": "/vrooli.example.v1.Service/Read", "summary": "Read"},
                        ]
                    }
                )
            )
            table = GENERATOR.render_table(manifest)
            self.assertLess(table.index("/vrooli.example"), table.index("/api/v1/x"))
            self.assertIn("REST · ops_probe", table)
            self.assertIn("A \\| B", table)

    def test_rejects_duplicate_ids_and_untagged_rest_paths(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "endpoints.json"
            row = {"id": "same", "method": "POST", "path": "/vrooli.example.v1.Service/Read", "summary": "Read"}
            manifest.write_text(json.dumps({"endpoints": [row, row]}))
            with self.assertRaisesRegex(ValueError, "duplicate endpoint id"):
                GENERATOR.render_table(manifest)
            row["id"] = "untagged"
            row["path"] = "/health"
            manifest.write_text(json.dumps({"endpoints": [row]}))
            with self.assertRaisesRegex(ValueError, "untagged literal REST path"):
                GENERATOR.render_table(manifest)

    def test_requires_one_ordered_marker_pair(self):
        document = "before\n" + GENERATOR.BEGIN + "\nold\n" + GENERATOR.END + "\nafter"
        self.assertIn("new", GENERATOR.replace_block(document, "new"))
        with self.assertRaisesRegex(ValueError, "exactly one"):
            GENERATOR.replace_block(document.replace(GENERATOR.BEGIN, ""), "new")


if __name__ == "__main__":
    unittest.main()
