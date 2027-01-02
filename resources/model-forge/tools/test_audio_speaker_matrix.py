import unittest

from audio_speaker_matrix import compare


class MatchedStyles(unittest.TestCase):
    def setUp(self):
        self.plan = dict(profiles=["a", "b"], outsiders=["c"], scripts=["one"],
                         styles=["plain", "proxy"], arms=["old", "new"], baseline="old")
        self.rows = []
        for voice in "abc":
            for style in self.plan["styles"]:
                old = {"a": voice == "a", "b": False}
                new = {"a": voice == "a" or style == "proxy", "b": voice != "c"}
                self.rows.append(dict(voice=voice, style=style, script="one",
                                      sha256=f"{len(self.rows):064x}",
                                      decisions={"old": old, "new": new}))

    def test_ambiguous_hits_and_outsiders(self):
        result = compare(reversed(self.rows), **self.plan)
        self.assertEqual(result["proxy"]["new"], dict(
            enrolled=2, outsiders=1, correct=2, exclusive=0, outsider_accepts=1,
            wrong_profiles=3, new_wrong_profiles=3, lost=0, recovered=1))
        self.assertEqual(result["plain"]["new"]["exclusive"], 1)
        self.assertEqual(result["plain"]["new"]["outsider_accepts"], 0)

    def test_missing_outside_style_or_duplicate(self):
        for rows in (self.rows[:-1], self.rows + self.rows[:1]):
            with self.assertRaises(ValueError):
                compare(rows, **self.plan)
        self.rows[-1]["sha256"] = self.rows[0]["sha256"]
        with self.assertRaisesRegex(ValueError, "distinct"):
            compare(self.rows, **self.plan)

    def test_partial_or_invalid_decisions(self):
        for invalid in ({"a": True}, {"a": True, "b": 1}, None):
            self.rows[0]["decisions"]["new"] = invalid
            with self.assertRaisesRegex(ValueError, "profile"):
                compare(self.rows, **self.plan)
        del self.rows[0]["decisions"]["new"]
        with self.assertRaisesRegex(ValueError, "rules"):
            compare(self.rows, **self.plan)

    def test_wrong_profiles_cannot_cancel(self):
        self.rows[-1]["decisions"] = {"old": {"a": False, "b": True},
                                     "new": {"a": True, "b": False}}
        report = compare(self.rows, **self.plan)["proxy"]
        self.assertEqual(report["old"]["outsider_accepts"], 1)
        self.assertEqual(report["new"]["outsider_accepts"], 1)
        self.assertEqual(report["new"]["new_wrong_profiles"], 3)
