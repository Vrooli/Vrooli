import unittest
from audio_slots import changes, values, transcript_units
from audio_conflict import tokens


class SlotTests(unittest.TestCase):
    forms = {"time": ["six fifteen", "6:15"], "day": ["June 15"], "six": ["six", "6"]}

    def test_time_and_date(self):
        self.assertEqual(changes("at SIX  fifteen", "at 6:15.", self.forms),
                         {"missing": [], "unexpected": []})
        self.assertEqual(changes("at six fifteen", "June 15", self.forms),
                         {"missing": ["time"], "unexpected": ["day"]})

    def test_boundaries_repeat_and_abstention(self):
        self.assertFalse(values("16:15 sixteen 66", self.forms))
        self.assertEqual(changes("six", "6 6", self.forms)["unexpected"], ["six"])
        self.assertFalse(changes("six", " ", self.forms)["missing"])

    def test_ambiguous(self):
        for forms in [{}, {"one": [" "]}, {"a": ["A"], "b": ["a"]}]:
            with self.assertRaises(ValueError):
                values("a", forms)

    def test_equivalent_renderings_preserve_the_rest_of_the_sentence(self):
        def units(s):
            return transcript_units(s, self.forms, tokens)
        ref = units("Don't move it to six fifteen.")
        self.assertEqual(ref, units("Do not move it to 6:15"))
        for other in ("Move it to 6:15", "Don't move it to 6.15",
                      "Don't move it to time", "Don't move it to 6:15 tomorrow",
                      "Don't move 6:15 to it"):
            self.assertNotEqual(ref, units(other))

    def test_order_sensitive_versions_and_numeric_boundaries(self):
        aliases = {"old": ["4.9", "four point nine"], "new": ["5.4"]}
        ref = "From 4.9 to 5.4."
        self.assertTrue(changes(ref, "5.4 to four point nine", aliases, ordered=True)["reordered"])
        self.assertFalse(any(changes(ref, "four point nine to 5.4", aliases, ordered=True).values()))
        self.assertFalse(values("4.9.1 or 3.5.4", aliases))
        self.assertFalse(values("6:20 or 6,000 or 9:6", self.forms))


class ResidualTests(unittest.TestCase):
    def test_only_values_in_draft_and_complement_without_target_support(self):
        from audio_slots import residual_only
        forms = {"approve": ["approve"], "reject": ["reject"], "six": ["6", "six"]}
        self.assertEqual(residual_only("Approve six. Approve.", retained="6",
                                      residual="Approve six, reject.", aliases=forms),
                         ["approve", "approve"])
        self.assertEqual(residual_only("Approve", retained="", residual="disapprove",
                                      aliases=forms), [])
