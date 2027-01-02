from pathlib import Path
import tempfile
import unittest

from PIL import Image

from native_crop import verify


class NativeCropTests(unittest.TestCase):
    def test_no_upscale_accounts_for_worst_camera_zoom(self):
        with tempfile.TemporaryDirectory() as directory:
            sources = Path(directory)
            Image.new("RGB", (540, 360)).save(sources / "still.png")
            shot = dict(source="still.png", oriented_pixels=[540, 360],
                        crop_pixels=[12, 20, 500, 300], max_zoom=1.25)
            self.assertEqual(verify([shot], sources, (400, 240))[0]["minimum_crop_pixels"], [400, 240])
            with self.assertRaisesRegex(ValueError, "upscales"):
                verify([shot], sources, (480, 240))
