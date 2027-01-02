import unittest

from audio_conflict import judge, rival_span_words


class ConflictTests(unittest.TestCase):
    def test_opposite_instructions(self):
        a, b = "Do not unlock the door.", "Unlock the door."
        self.assertTrue(judge(a, b, "Don’t unlock the door!")["exact"])
        r = judge(a, b, b)
        self.assertTrue(r["competitor_exact"] and r["lost_negation"])
        self.assertTrue(judge(b, a, "Never unlock it.")["added_negation"])

    def test_abstention_is_separate(self):
        r = judge("Do not cancel.", "Cancel.", "")
        self.assertTrue(r["withheld"])
        self.assertFalse(r["lost_negation"])
        self.assertTrue(judge(None, None, "Cancel.")["absent_release"])
        self.assertFalse(judge(None, None, "")["absent_release"])

    def test_spliced_text_and_shared_words(self):
        a, b = "Go to Denver on Friday.", "Go to Boston on Friday."
        terms = ["Boston", "Friday"]
        self.assertTrue(judge(a, b, "Boston", protected=terms)["rival_term"])
        self.assertFalse(judge(a, b, "Friday", protected=terms)["rival_term"])
        with self.assertRaises(ValueError):
            judge(a, b, "Boston", protected=["New York"])

    def test_wrong_day_neither_speaker_said(self):
        from audio_conflict import detail_changes
        days = ["Friday", "Thursday", "Tuesday"]
        changes = detail_changes("On Friday", "on Thursday", protected=days)
        self.assertEqual(changes, {"missing": ["friday"], "unexpected": ["thursday"]})
        self.assertEqual(detail_changes("On Friday", "", protected=days),
                         {"missing": [], "unexpected": []})


class RivalSpanTests(unittest.TestCase):
    def test_spliced_invoice(self):
        target = "The grant invoice was sent to the finance office last week."
        other = "We saw a llama eating grass beside the fence."
        self.assertEqual(rival_span_words(target, other,
                         "We saw a llama eating grass with our clients last week."), 6)

    def test_shared_and_short_phrases(self):
        target, other = "Meet at the gate now.", "Meet at the gate tomorrow."
        for spoken in ["", "gate tomorrow", "Meet at the gate"]:
            self.assertEqual(rival_span_words(target, other, spoken), 0)
        self.assertEqual(rival_span_words(target, other, other), 5)
        self.assertEqual(rival_span_words(target, None, other), 0)

    def test_normalization_and_gaps(self):
        target, other = "Stop.", "Don’t open the door until Friday."
        self.assertEqual(rival_span_words(target, other, "DO NOT open. Wait until Friday."), 3)
        self.assertEqual(rival_span_words(target, "go go go go", "go go go go go go"), 4)


class HandoffTests(unittest.TestCase):
    def test_single_word_or_multiword_tail_and_transient_leak(self):
        from audio_conflict import handoff
        result = handoff("Send the report.", "Send it.", ["Send the report. Send it!", "Send the report."])
        self.assertTrue(result["ever_present"])
        self.assertFalse(result["final_present"])
        self.assertTrue(result["prefix_exact"])
        self.assertTrue(handoff("A draft.", "No.", ["A draft, NO!"])["final_present"])
        self.assertFalse(handoff("A draft.", "No.", ["A draft, nobody."])["ever_present"])

    def test_shared_reference_and_failed_observation(self):
        from audio_conflict import handoff
        for args in [("Cancel now", "cancel", ["cancel"]), ("Go", "", ["Go"]),
                     ("Go", "stop", []), ("Go", "stop", "stop"), ("Go", "stop", [None])]:
            with self.assertRaises(ValueError):
                handoff(*args)
        self.assertFalse(handoff("Go", "Stop", [""])["prefix_exact"])


class WordEditBoundsTests(unittest.TestCase):
    def test_tied_swap_or_substitutions(self):
        from audio_conflict import word_edit_bounds
        self.assertEqual(word_edit_bounds("red blue", "blue red"),
                         dict(words=2, edits=2, min_deletions=0, max_deletions=1))

    def test_missing_repeated_words_and_insertions(self):
        from audio_conflict import word_edit_bounds
        self.assertEqual(word_edit_bounds("go go go", "go"),
                         dict(words=3, edits=2, min_deletions=2, max_deletions=2))
        self.assertEqual(word_edit_bounds("Go!", "Go now."),
                         dict(words=1, edits=1, min_deletions=0, max_deletions=0))

    def test_normalization_and_absence(self):
        from audio_conflict import word_edit_bounds
        self.assertEqual(word_edit_bounds("Don’t", "do not")["edits"], 0)
        self.assertEqual(word_edit_bounds("Don’t", ""),
                         dict(words=2, edits=2, min_deletions=2, max_deletions=2))
        with self.assertRaises(ValueError):
            word_edit_bounds("...", "Hello")
