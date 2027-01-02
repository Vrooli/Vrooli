import unittest

from check_voice_joins import check_joins


class JoinTests(unittest.TestCase):
    def test_reversal(self):
        clips = [{"id": "wait", "at": 13.55, "duration": 2.12},
                 {"id": "left", "at": 15.58, "duration": 1.14}]
        self.assertEqual(check_joins(clips)[0]["gap_s"], -0.09)
        clips[1]["at"] = 15.74
        self.assertEqual(check_joins(clips)[0]["gap_s"], 0.07)

    def test_bad_placement(self):
        with self.assertRaises(ValueError):
            check_joins([{"id": "bad", "at": 0, "duration": float("nan")}])
