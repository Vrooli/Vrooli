import json
import unittest

from audio_writing import writing_report


class WritingReplay(unittest.TestCase):
    def setUp(self):
        self.case = dict(id="private", stage="writing", input={},
                         expect=dict(field="Pay $150.", insertions=1))
        self.plan = dict(defaults=dict(before=""), cases=[dict(stage="other"), self.case])
        self.row = dict(id="private", first="", final="Pay $150.", approval=True,
                        writes=1, undo=True, assisted=True, strict=True)

    def score(self, **changes):
        return writing_report(self.plan, [dict(self.row, **changes)])

    def test_approval_is_not_automatic_and_no_private_fields(self):
        result = self.score()
        self.assertEqual(result["cases"][0]["index"], 1)
        self.assertEqual(result["counts"]["passed"], 1)
        self.assertEqual(result["counts"]["unassisted"], 0)
        for value in ("private", "Pay", "150"):
            self.assertNotIn(value, json.dumps(result))
        self.assertEqual(self.score(approval=False, first="Pay $150.")["counts"]["unassisted"], 1)

    def test_untrusted_producer_labels_and_losses(self):
        for expected, wrong in [("Pay $150.", "Pay 150."), ("Don't stop.", "Don't. Stop."),
                                ("Call REST.", "Call rest."), ("a\nb", "a b"),
                                ("src/a.ts", "src a ts")]:
            self.case["expect"]["field"] = expected
            with self.subTest(expected=expected):
                report = self.score(final=wrong)
                self.assertEqual(report["counts"]["normalized_collision"], 1)
                self.assertTrue(report["rejections"])

    def test_correct_final_can_still_fail(self):
        for change in [dict(first="raw", writes=2), dict(first="Pay $150."),
                       dict(writes=2), dict(undo=False), dict(pending=True)]:
            self.assertTrue(self.score(**change)["rejections"])
        self.case["input"]["before"] = "selected"
        self.assertFalse(self.score(first="selected")["rejections"])

    def test_review_requires_the_exact_pending_draft_and_an_untouched_selection(self):
        before = "Move this."
        self.case["input"].update(before=before, selection=[5, 9])
        self.case["expect"] = dict(insertions=0, field=before, review="Send 60.")
        selection = dict(before=[5, 9], first=[5, 9], final=[5, 9])
        self.row.update(before=before, first=before, final=before, writes=0, approval=False,
                        pending=True, review="Send 60.", trace=[], selection=selection, undo=False)
        report = self.score()
        self.assertEqual(report["counts"]["passed"], 1)
        self.assertEqual(report["counts"]["held_for_review"], 1)
        self.assertEqual(report["counts"]["unassisted"], 0)
        self.assertNotIn("Send", json.dumps(report))
        for patch in (dict(pending=False), dict(review=None), dict(review="Send 16."), dict(approval=True),
                      dict(undo=True), dict(writes=2, trace=["Send 60.", before]),
                      dict(selection=dict(selection, first=[0, 0])), dict(selection=dict(selection, final=[0, 0])),
                      dict(first="Send 60.", final="Send 60.", writes=1, trace=["Send 60."])):
            with self.subTest(patch=patch):
                self.assertTrue(self.score(**patch)["rejections"])
        for field in ("pending", "trace", "selection"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                writing_report(self.plan, [{k: v for k, v in self.row.items() if k != field}])
        for patch in (dict(review=" "), dict(field="New"), dict(insertions=1), dict(approval=True)):
            self.case["expect"] = dict(dict(insertions=0, field=before, review="Send 60."), **patch)
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                self.score()

    def test_review_requires_the_declared_choices_without_duplicates_or_extras(self):
        choices = ["Open source-cache.js", "Open source/cache.js"]
        self.case["expect"] = dict(insertions=0, field="", review="open-source-cache.js", choices=choices)
        self.row.update(before="", final="", writes=0, approval=False, pending=True, trace=[], undo=False,
                        review="open-source-cache.js", selection=dict(before=[0, 0], first=[0, 0], final=[0, 0]))
        success = self.score(choices=choices[::-1])
        self.assertEqual(success["counts"]["held_for_review"], 1)
        self.assertNotIn("cache", json.dumps(success))
        self.assertTrue(self.score()["rejections"])
        for alternatives in (choices[:1], [choices[0]] * 2, choices + ["Other"], ["Other", choices[1]], "invalid"):
            with self.subTest(alternatives=alternatives):
                self.assertTrue(self.score(choices=alternatives)["rejections"])
        del self.case["expect"]["choices"]
        self.assertTrue(self.score(choices=choices)["rejections"])
        self.case["expect"]["choices"] = [choices[0]] * 2
        with self.assertRaises(ValueError):
            self.score(choices=choices)

    def test_required_approval_and_original_words_are_independent_of_final(self):
        self.case["expect"].update(approval=True, restored_words="Pay $50. Sorry, $150.")
        self.row.update(restoredWords="Pay $50. Sorry, $150.")
        self.assertEqual(self.score()["counts"]["passed"], 1)
        self.assertEqual(self.score(approval=False, first="Pay $150.")["counts"]["approval_mismatch"], 1)
        for value in (None, "Pay $150.", "Pay $50.\nSorry, $150."):
            self.assertEqual(self.score(restoredWords=value)["counts"]["restore_mismatch"], 1)
        self.case["expect"].update(approval=False)
        self.assertEqual(self.score()["counts"]["approval_mismatch"], 1)
        self.case["expect"].update(approval=1)
        with self.assertRaises(ValueError):
            self.score()

    def test_trace_must_agree_with_the_plan_and_primary_field(self):
        self.row.update(trace=["Pay $150."], before="")
        self.assertEqual(self.score()["counts"]["passed"], 1)
        for patch in (dict(trace=[]), dict(trace="Pay $150."), dict(trace=["other"]),
                      dict(before="wrong field"), dict(first="unseen", trace=["other", "Pay $150."], writes=2)):
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                self.score(**patch)

    def test_recorded_recovery_overrides_a_positive_undo_label(self):
        before = "🎙"
        self.case["input"]["before"] = before
        self.row.update(first=before, before=before, trace=["Pay $150."], afterUndo=before,
                        selection=dict(before=[2, 2], afterUndo=[2, 2]))
        self.assertEqual(self.score()["counts"]["passed"], 1)
        for patch in (dict(afterUndo=""), dict(afterUndo=None), dict(undo=False),
                      dict(selection=dict(before=[2, 2], afterUndo=[0, 2]))):
            self.assertEqual(self.score(**patch)["counts"]["undo_failed"], 1)
        self.case["input"]["selection"] = [0, 2]
        with self.assertRaises(ValueError):
            self.score()
        with self.assertRaises(ValueError):
            self.score(selection=dict(before=[False, 2], afterUndo=[0, 2]))
        self.assertEqual(self.score(selection=dict(before=[0, 2], afterUndo=[0, 2]))["counts"]["passed"], 1)

    def test_missing_extra_malformed_or_inconsistent(self):
        for rows in [[], [self.row]*2, [dict(self.row, id="other")]]:
            with self.assertRaises(ValueError):
                writing_report(self.plan, rows)
        for change in [dict(first="raw"), dict(writes=True), dict(writes=0),
                       dict(approval=1), dict(undo="true"), dict(final=None)]:
            with self.assertRaises(ValueError):
                self.score(**change)
        self.plan["cases"].append(self.case)
        with self.assertRaises(ValueError):
            self.score()
