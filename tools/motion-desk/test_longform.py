import json
import math
from pathlib import Path
import tempfile
import time
import unittest

from package_longform import metadata
from render_longform import RATE, timed_captions
from proof_visuals import frame, prime_plot
from render import stamp_render, utc_now


class LongFormTests(unittest.TestCase):
    def test_render_receipt_keeps_timing_and_adds_wall_time(self):
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory)
            timing = {"fps": 30, "frame_count": 90, "duration_s": 3.0, "scenes": [], "captions": []}
            started, clock = utc_now(), time.monotonic() - 2.5
            stamp_render(out, timing, "motion-desk/render.py", started, clock, ["landscape.mp4"])
            saved = json.loads((out / "timing.json").read_text())
            self.assertEqual({k: saved[k] for k in ("fps", "frame_count", "duration_s")},
                             {"fps": 30, "frame_count": 90, "duration_s": 3.0})
            stamp = saved["render"]
            self.assertEqual((stamp["tool"], stamp["started_at"], stamp["output_seconds"], stamp["outputs"]),
                             ("motion-desk/render.py", started, 3.0, ["landscape.mp4"]))
            self.assertGreaterEqual(stamp["wall_s"], 2.5)
            self.assertLessEqual(stamp["started_at"], stamp["finished_at"])

    def test_prime_power_staircase_counts_eight_as_another_log_two(self):
        curve = prime_plot()
        expected = math.log(2) * 3 + math.log(3) + math.log(5) + math.log(7)
        self.assertAlmostEqual(curve[8], expected)
        self.assertAlmostEqual(curve[9] - curve[8], math.log(3))
        self.assertEqual(curve[10], curve[9])

    def test_readable_captions_cover_entire_take_without_losing_words(self):
        text = "The sum grows at each prime power, and the log of the underlying prime gives the height of the step."
        cues = list(timed_captions("prime-count", text, RATE, 6*RATE))
        self.assertEqual(len(cues), 2)
        self.assertEqual(" ".join(cue["text"] for cue in cues), text)
        self.assertEqual(cues[0]["start_s"], 1)
        self.assertEqual(cues[0]["end_s"], cues[1]["start_s"])
        self.assertEqual(cues[-1]["end_s"], 7)

    def test_chapter_span_covers_adjacent_shots_sharing_one_chapter(self):
        project = {"title": "Area & volume", "chapter_titles": {"01": "Area = base × height"},
                   "scenes": [{"id": "opening", "chapter": "01 / setup"},
                              {"id": "payoff", "chapter": "01 / setup"},
                              {"id": "conclusion", "chapter": "02 / stop", "title": "Conclusion"}]}
        timing = {"fps": 30, "scenes": [
            {"id": "opening", "start_frame": 0, "end_frame": 15},
            {"id": "payoff", "start_frame": 15, "end_frame": 55},
            {"id": "conclusion", "start_frame": 55, "end_frame": 79},
        ]}
        result = metadata(project, timing)
        self.assertEqual(result.count("[CHAPTER]"), 2)
        self.assertIn("START=0\nEND=55", result)
        self.assertIn("title=Area \\= base × height", result)

    def test_squeeze_reveal_handles_very_narrow_first_frames(self):
        scene = {"kind": "squeeze", "chapter": "01 / The bound", "title": "Cancel h",
                 "rows": [["(n − D)h ≤ 0", "The unmatched copies can only help."]]}
        for sample in range(0, 101, 2):
            frame(scene, 0, sample/100, 0)
        frame(scene, 2, 1, 1)
