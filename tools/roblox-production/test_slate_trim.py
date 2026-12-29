"""Exercise the slate detector with tiny H.264 clips and planted failures."""

import subprocess
import tempfile
import unittest
from pathlib import Path

DETECTOR = Path(__file__).with_name("slate-trim")


class SlateTrimTest(unittest.TestCase):
    def test_shifted_portrait_slate(self):
        with tempfile.TemporaryDirectory() as directory:
            take = Path(directory) / "shifted.mp4"
            video = (
                "color=black:s=300x500:r=10:d=2,"
                "drawbox=x=0:y=2:w=18:h=29:color=magenta:t=fill:enable='lt(t,1)',"
                "drawbox=x=18:y=2:w=18:h=29:color=cyan:t=fill:enable='lt(t,1)'"
            )
            subprocess.run(
                ["ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", video,
                 "-c:v", "libx264", "-pix_fmt", "yuv420p", take],
                check=True,
            )
            result = subprocess.run(
                [DETECTOR, take, "--sample-region", "34x8+1+18"],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.strip(), "1")

    def test_synthetic_takes(self):
        cases = (
            ("slate and brief dropout", "between(n,1,6)+between(n,8,9)", "1"),
            ("controls obscure upper tile", "between(n,4,9)", "1"),
            ("two-frame flash", "between(n,4,5)", None),
            ("slate never cleared", "gte(n,4)", None),
            ("single-color lookalike", "between(n,4,9)", None),
        )
        with tempfile.TemporaryDirectory() as directory:
            for index, (name, timing, expected) in enumerate(cases):
                with self.subTest(name=name):
                    take = Path(directory) / f"{index}.mp4"
                    enable = timing.replace(",", r"\,")
                    right = "white" if name == "single-color lookalike" else "cyan"
                    video = (
                        "color=black:s=300x500:r=10:d=2,"
                        f"drawbox=x=6:y=10:w=18:h=30:color=magenta:t=fill:enable={enable},"
                        f"drawbox=x=24:y=10:w=18:h=30:color={right}:t=fill:enable={enable}"
                    )
                    if name == "controls obscure upper tile":
                        video += ",drawbox=x=6:y=10:w=18:h=23:color=black:t=fill"
                    subprocess.run(
                        ["ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", video,
                         "-c:v", "libx264", "-pix_fmt", "yuv420p", take],
                        check=True,
                    )
                    result = subprocess.run([DETECTOR, take], capture_output=True, text=True)
                    if expected is not None:
                        self.assertEqual(result.returncode, 0, result.stderr)
                        self.assertEqual(result.stdout.strip(), expected)
                        limited = subprocess.run(
                            [DETECTOR, take, "--scan-seconds", "1"],
                            capture_output=True,
                            text=True,
                        )
                        self.assertEqual(limited.returncode, 1)
                        self.assertIn("within 1 seconds", limited.stderr)
                    else:
                        self.assertEqual(result.returncode, 1)
                        self.assertEqual(result.stdout, "")
                        self.assertIn("No complete slate transition", result.stderr)


if __name__ == "__main__":
    unittest.main()
