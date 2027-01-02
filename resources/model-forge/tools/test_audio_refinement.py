import unittest

from audio_refinement import choose
from audio_selection import Decision


class RefinementTests(unittest.TestCase):
    south = "Leave the spare keys at the south desk before the doors close tonight."
    north = "Leave the spare keys at the north desk before the door is closed tonight."

    def route(self, original, first, second, *, rival=None, decisions=None):
        return choose(decisions or [Decision(0, "verified")] * 3,
                      [(original, rival or self.north), (first, "other"), (second, "other")])

    def test_room_35_agreeing_copies_of_other_voice_still_fail(self):
        error = "Leave the spare keys of the north desk before the door."
        self.assertEqual(self.route(self.south, error, error), 0)
        self.assertEqual(self.route(self.south, error, self.south), 0)
        self.assertEqual(self.route(self.north, self.south, self.south, rival=self.south), 0)

    def test_requires_same_verified_channel_and_nonempty_agreement(self):
        ok, held, switch = Decision(0, "verified"), Decision(0, "identity"), Decision(1, "verified")
        for decisions in ([ok, held, ok], [ok, ok, switch]):
            self.assertEqual(self.route("a", "b", "b", decisions=decisions), 0)
        self.assertIsNone(self.route("a", "b", "b", decisions=[held, ok, ok]))
        for a, b in [("", ""), ("...", "..."), ("6:15", "6.15"), ("go", "stop")]:
            self.assertEqual(self.route("original", a, b), 0)

    def test_selects_whole_corroborated_draft_in_either_order(self):
        for i in range(2):
            pairs = [("bring it", "stay"), ("bring it back", "stay"), ("bring it back", "stay")]
            if i:
                pairs = [p[::-1] for p in pairs]
            self.assertEqual(choose([Decision(i, "verified")] * 3, pairs), 1)

    def test_malformed_evidence_fails(self):
        d = Decision(0, "verified")
        for decisions, drafts in [([d], [("a", "b")]), ([d]*3, [("a",)]*3),
                                  ([d]*2, [("a", "b")]*3), ([d]*3, [(None, "b")]*3)]:
            with self.assertRaises(ValueError):
                choose(decisions, drafts)

    def test_acoustic_support_needs_two_distinct_strict_preferences(self):
        import numpy as np
        from audio_refinement import acoustic_support
        labels = ["-", "|", "A", "B"]
        frames = np.log([[.1, .1, .2, .6]])
        data = {"one": frames, "two": frames, "other": frames[:, ::-1],
                "tie": np.log([[.25] * 4])}

        def supports(second, candidate="b"):
            return acoustic_support("a", candidate, ["one", second], labels, data.__getitem__)

        self.assertTrue(supports("two"))
        for second in ("one", "other", "tie"):
            self.assertFalse(supports(second))
        for candidate in ("", "a", "b b", "2"):
            self.assertFalse(supports("two", candidate))
