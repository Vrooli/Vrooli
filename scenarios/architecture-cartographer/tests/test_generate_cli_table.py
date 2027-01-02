import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).resolve().parents[1] / "tools/generate_cli_table.py"
sys.path.insert(0, str(MODULE_PATH.parent))
SPEC = importlib.util.spec_from_file_location("generate_cli_table", MODULE_PATH)
GENERATOR = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(GENERATOR)


class GenerateCLITableTests(unittest.TestCase):
    def test_checked_in_reference_matches_owner_manifest(self):
        reference = GENERATOR.REFERENCE.read_text()
        table = GENERATOR.render_commands()
        self.assertEqual(
            GENERATOR.replace_marked_section(reference, GENERATOR.BEGIN, GENERATOR.END, table),
            reference,
        )

    def test_renders_command_inputs_and_binding(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "manifest.json"
            manifest.write_text(
                json.dumps(
                    {
                        "groups": [
                            {
                                "name": "domains",
                                "commands": [
                                    {
                                        "name": "extract",
                                        "description": "Derive | domains",
                                        "positionals": [{"name": "scenario", "required": True}],
                                        "flags": [{"name": "json"}],
                                        "binding": {"kind": "connect-rpc", "service": "DomainsService", "method": "ExtractDomains"},
                                    },
                                    {"name": "help", "description": "Local helper", "binding": {"kind": "local"}},
                                ],
                            }
                        ]
                    }
                )
            )
            table = GENERATOR.render_commands(manifest)
            self.assertIn("architecture-cartographer domains extract", table)
            self.assertIn("Derive \\| domains", table)
            self.assertIn("<scenario>, --json", table)
            self.assertIn("DomainsService.ExtractDomains", table)
            self.assertIn("architecture-cartographer domains help", table)
            self.assertIn("| local |", table)

    def test_rejects_duplicate_commands(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "manifest.json"
            command = {"name": "show", "description": "Show"}
            manifest.write_text(json.dumps({"groups": [{"name": "domains", "commands": [command, command]}]}))
            with self.assertRaisesRegex(ValueError, "duplicate CLI command"):
                GENERATOR.render_commands(manifest)


if __name__ == "__main__":
    unittest.main()
