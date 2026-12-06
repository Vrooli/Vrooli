"""Exercise the thumbnail export receipt."""

import json
from pathlib import Path
import tempfile
import unittest

from PIL import Image

from thumbnails import export


class ThumbnailExportTests(unittest.TestCase):
    def test_each_export_records_its_render_wall_time(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            Image.new("RGB", (64, 36), "#335577").save(root / "still.png")
            manifest = root / "thumbs.json"
            manifest.write_text(json.dumps({"variants": [
                {"id": "plain", "profile": "youtube-video", "hypothesis": "A flat plate.",
                 "plates": [{"source": "still.png"}]}]}))
            export(manifest, root / "out", None)
            [receipt] = json.loads((root / "out/exports.json").read_text())
            self.assertEqual(receipt["file"], "plain.jpg")
            stamp = receipt["render"]
            self.assertEqual((stamp["tool"], stamp["outputs"]), ("media-production/thumbnails.py", ["plain.jpg"]))
            self.assertGreater(stamp["wall_s"], 0)
            self.assertLessEqual(stamp["started_at"], stamp["finished_at"])


if __name__ == "__main__":
    unittest.main()
