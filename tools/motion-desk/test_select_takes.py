import json
from pathlib import Path
import tempfile
import unittest

from select_takes import pick


class TakeSelectionTests(unittest.TestCase):
    def test_revised_line_uses_exact_text_from_retake(self):
        with tempfile.TemporaryDirectory() as directory:
            d=Path(directory)
            original, retake = d / "original", d / "retake"
            for path, words in ((original, "An earlier claim."), (retake, "A more precise claim.")):
                path.mkdir()
                (path / "takes.json").write_text(json.dumps([{"segments": [
                    {"line": "scope-01", "text": words}
                ]}]))
            recipe={"lines": [{"id": "scope-01", "text": "A more precise claim."}]}
            self.assertEqual(pick(recipe, [original, retake])[0][0], retake / "scope-01.wav")
            with self.assertRaisesRegex(ValueError, "No exact-text performance"):
                pick(recipe, [original])
