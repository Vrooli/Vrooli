from pathlib import Path
import tempfile
import unittest

from PIL import Image

from feature_art import frame
from spatial import Stage


class SpatialTests(unittest.TestCase):
    def test_camera_projects_aim_at_stage_center_and_clips_behind_eye(self):
        picture = Image.new("RGB", (1280, 720))
        stage = Stage(picture, (0,-5,2), (0,0,0))
        points, depth = stage.projected([(0,0,0)])
        self.assertAlmostEqual(points[0][0], stage.center[0])
        self.assertAlmostEqual(points[0][1], stage.center[1])
        self.assertGreater(depth, 0)
        points, _ = stage.projected([(0,-7,3)])
        self.assertIsNone(points)

    def test_ruler_and_box_reveal_frames_change(self):
        from PIL import ImageChops
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "plate.png"
            Image.new("RGB", (1440,810), "#335066").save(path)
            for scene in ({"kind":"sealed","plate":str(path),"reveal":True},
                          {"kind":"ruler","stage":"translate"}):
                a, b = (frame(scene,0,progress,0) for progress in (.05,.92))
                self.assertIsNotNone(ImageChops.difference(a,b).getbbox())
