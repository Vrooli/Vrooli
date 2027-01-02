import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
SCRIPT = ROOT / "tools/customize.py"
sys.path.insert(0, str(ROOT))
from build_interior import build, format_trim, validate, validate_customization


class CustomizationTests(unittest.TestCase):
    def call_cli(self, state, command, *args):
        return subprocess.run([sys.executable, str(SCRIPT), command, "--state", str(state), *map(str, args)], capture_output=True, text=True)

    def test_save_reopen_undo_reset_import_export_and_preset_after_customization(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp = Path(tmp)
            state = tmp / "state.json"
            self.assertEqual(self.call_cli(state, "init").returncode, 0)
            self.assertEqual(self.call_cli(state, "edit", "--accent", "#123456").returncode, 0)
            self.assertEqual(self.call_cli(state, "save", "--name", "my-style").returncode, 0)
            # Preset remains applicable after a manual edit; it is versioned and undoable.
            self.assertEqual(self.call_cli(state, "preset", "--name", "field-notes").returncode, 0)
            active = json.loads(state.read_text())["active"]
            self.assertEqual(active["id"], "field-notes")
            self.assertEqual(active["revision"], 3)
            self.assertEqual(self.call_cli(state, "undo").returncode, 0)
            self.assertEqual(json.loads(state.read_text())["active"]["style"]["accent"], "#123456")
            self.assertEqual(self.call_cli(state, "reopen", "--name", "my-style").returncode, 0)
            imported = tmp / "import.json"
            config = json.loads((ROOT / "customizations/field-notes.json").read_text())
            imported.write_text(json.dumps(config))
            self.assertEqual(self.call_cli(state, "import", "--config", imported).returncode, 0)
            exported = tmp / "export.json"
            self.assertEqual(self.call_cli(state, "export", "--config", exported).returncode, 0)
            self.assertEqual(json.loads(exported.read_text()), json.loads(state.read_text())["active"])
            self.assertEqual(self.call_cli(state, "reset").returncode, 0)
            self.assertEqual(json.loads(state.read_text())["active"]["id"], "default")

    def test_style_changes_preserve_all_book_body_and_source_assets(self):
        for book_id in range(1, 5):
            source_path = ROOT / "sources" / f"BK{book_id}-source.json"
            original_source = source_path.read_bytes()
            source = validate(json.loads(original_source))
            default = validate_customization(json.loads((ROOT / "customizations" / f"BK{book_id}.json").read_text()))
            alt = validate_customization(json.loads((ROOT / "customizations" / f"BK{book_id}-low-ink.json").read_text()))
            self.assertEqual(alt["cover"]["family"], default["cover"]["family"])
            self.assertTrue(alt["cover"]["variants"]["low_ink"])
            self.assertTrue(alt["cover"]["variants"]["plain"])
            for fmt in ("letter", "trade", "large_print"):
                a = build(source, format_trim(fmt, source), customization=default)
                b = build(source, format_trim(fmt, source), customization=alt)
                with self.subTest(book=source["title"], format=fmt):
                    body_a = a.split("<body", 1)[1].split(">", 1)[1]
                    body_b = b.split("<body", 1)[1].split(">", 1)[1]
                    self.assertEqual(body_a, body_b)
            self.assertEqual(source_path.read_bytes(), original_source)


if __name__ == "__main__":
    unittest.main()
