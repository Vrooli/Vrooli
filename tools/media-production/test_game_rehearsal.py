import subprocess
import tempfile
import unittest
import wave
from pathlib import Path

from PIL import Image

from game_rehearsal import cadence, compare, pauses


class RehearsalTest(unittest.TestCase):
    def test_static_video_has_no_motion_despite_high_frame_rate(self):
        with tempfile.TemporaryDirectory() as directory:
            take = Path(directory) / "still.mkv"
            subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i",
                            "color=blue:s=160x90:r=30:d=1", "-c:v", "ffv1", str(take)], check=True)
            result = cadence(take)
            self.assertAlmostEqual(result["decoded_fps"], 30, delta=.1)
            self.assertEqual(result["changes_per_second"], 0)
            self.assertEqual(result["inspect"][0]["start"], 0)

    def test_pause_and_tail(self):
        with tempfile.TemporaryDirectory() as directory:
            stem = Path(directory) / "voice.wav"
            with wave.open(str(stem), "wb") as audio:
                audio.setparams((1, 2, 8000, 0, "NONE", ""))
                tone = b"\x00\x40" * 800
                audio.writeframes(tone + bytes(4800) + tone + bytes(3200))
            self.assertEqual(pauses(stem), [
                dict(start=0.1, end=0.4, duration=0.3),
                dict(start=0.5, end=0.7, duration=0.2),
            ])

    def test_reference_and_take_order(self):
        with tempfile.TemporaryDirectory() as directory:
            reference, take = [Path(directory) / name for name in ("a.png", "b.png")]
            Image.new("RGB", (20, 20), "red").save(reference)
            Image.new("RGB", (20, 20), "blue").save(take)
            sheet = compare(reference, take, [0])
            self.assertEqual(sheet.getpixel((160, 250)), (255, 0, 0))
            self.assertEqual(sheet.getpixel((480, 250)), (0, 0, 255))
            with self.assertRaises(ValueError):
                compare(reference, take, [-1])
