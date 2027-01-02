import unittest

from audio_profile_changes import compare_profiles


class ProfileChanges(unittest.TestCase):
    def setUp(self):
        self.targets = {"first": ["a"], "second": ["b"]}
        self.old = {("first", "a"): 1, ("first", "b"): 1,
                    ("second", "a"): 0, ("second", "b"): 0}
        self.new = {key: 1 - value for key, value in self.old.items()}

    def compare(self):
        return compare_profiles(self.targets, ["a", "b"], self.old, self.new)

    def test_unchanged_totals_can_hide_a_double_regression(self):
        result = self.compare()
        self.assertEqual(result["regressed_profiles"], ["a"])
        self.assertEqual(result["profiles"]["a"], dict(
            targets=1, absent=1, retained=0, false_accepts=1,
            lost=["first"], gained=[], introduced=["second"], removed=[]))
        self.assertEqual(result["profiles"]["b"]["removed"], ["first"])
        self.assertEqual(result["profiles"]["b"]["gained"], ["second"])
        self.assertEqual(result["totals"]["introduced"], 1)
        self.assertFalse(result["no_regressions"])

    def test_unchanged_leak_still_fails_zero_false_accepts(self):
        self.new = self.old.copy()
        result = self.compare()
        self.assertTrue(result["no_regressions"])
        self.assertFalse(result["zero_false_accepts"])

    def test_tie_is_rejected(self):
        self.new["second", "a"] = 0
        self.assertTrue(self.compare()["zero_false_accepts"])

    def test_missing_duplicate_or_unscored_profile(self):
        for profiles in [["a"], ["a", "b", "a"], ["a", "b", "c"]]:
            with self.assertRaises(ValueError):
                compare_profiles(self.targets, profiles, self.old, self.new)
        self.targets["second"] = ["a"]
        with self.assertRaises(ValueError):
            self.compare()

    def test_invalid_arm_or_margin(self):
        for arm in (self.new, self.old):
            original = arm.copy()
            for value in [float("inf"), float("nan"), True, None]:
                arm["first", "b"] = value
                with self.assertRaises(ValueError):
                    self.compare()
            del arm["first", "b"]
            with self.assertRaises(ValueError):
                self.compare()
            arm.update(original)

    def test_multi_speaker_target_and_net_gain_with_one_loss(self):
        targets = {"x": ["a", "b"], "y": ["c"], "z": ["a"]}
        old = {(h, p): 0 for h in targets for p in "abc"}
        old["x", "a"] = 1
        new = {**old, ("x", "a"): 0, ("x", "b"): 1, ("y", "c"): 1}
        result = compare_profiles(targets, list("abc"), old, new)
        self.assertEqual(result["totals"]["gained"], 2)
        self.assertEqual(result["totals"]["lost"], 1)
        self.assertEqual(result["regressed_profiles"], ["a"])

    def test_invalid_labels_and_unexpected_trials(self):
        for labels in [[], ["a", "a"], ["c"], ["a", "b"], "a"]:
            self.targets["first"] = labels
            with self.assertRaises(ValueError):
                self.compare()
        self.targets["first"] = ["a"]
        self.new["unexpected", "a"] = 1
        with self.assertRaises(ValueError):
            self.compare()


class ProfileReplay(unittest.TestCase):
    def setUp(self):
        self.plan = dict(present={"x": ["a"], "y": ["b"]},
                         profiles=["a", "b", "c"], absent_only=["c"])
        self.old = {h: dict.fromkeys("abc", 0) for h in "xy"}
        self.new = {h: row.copy() for h, row in self.old.items()}
        self.new["x"]["a"] = 1
        self.margins = dict(baseline=self.old, candidate=self.new)

    def test_unenrolled_rooms_require_all_profiles_and_count_failures(self):
        from audio_profile_changes import replay
        plan = dict(self.plan, unenrolled_recordings=["bar"])
        with self.assertRaises(ValueError):
            replay(plan, self.margins)
        self.old["bar"] = dict.fromkeys("abc", 0)
        self.new["bar"] = dict(self.old["bar"], a=.2)
        result = replay(plan, self.margins)
        self.assertEqual(result["totals"]["absent"], 7)
        self.assertEqual(result["profiles"]["a"]["introduced"], ["bar"])
        self.assertFalse(result["passed"])
        for names in (["bar", "bar"], ["bar", "x"], "bar", None):
            with self.assertRaises(ValueError):
                replay(dict(plan, unenrolled_recordings=names), self.margins)
        del self.new["bar"]["b"]
        with self.assertRaises(ValueError):
            replay(plan, self.margins)

    def test_declared_controls_are_exhaustive(self):
        from audio_profile_changes import replay
        result = replay(self.plan, self.margins)
        self.assertTrue(result["passed"])
        self.assertEqual(result["totals"]["absent"], 4)
        for controls in ([], ["c", "c"], ["a", "c"], ["c", "d"], "c", None):
            with self.assertRaises(ValueError):
                replay(dict(self.plan, absent_only=controls), self.margins)
        del self.new["x"]["c"]
        with self.assertRaises(ValueError):
            replay(self.plan, self.margins)

    def test_gain_cannot_hide_wrong_controls_or_lost_targets(self):
        from audio_profile_changes import replay
        self.new["y"]["c"] = .1
        result = replay(self.plan, self.margins)
        self.assertFalse(result["passed"])
        self.assertEqual(result["profiles"]["c"]["introduced"], ["y"])
        self.old["y"]["c"] = .1
        self.assertFalse(replay(self.plan, self.margins)["passed"])
        self.old["y"]["c"] = self.new["y"]["c"] = 0
        self.old["y"]["b"] = .5
        self.assertFalse(replay(self.plan, self.margins)["passed"])
        self.new["y"]["b"] = .5
        self.old["x"]["a"] = 1
        self.assertFalse(replay(self.plan, self.margins)["passed"])

    def test_cli_exit_codes_and_duplicate_fields(self):
        import contextlib
        import hashlib
        import io
        import json
        from pathlib import Path
        import tempfile
        from audio_profile_changes import main

        with tempfile.TemporaryDirectory() as tmp:
            plan, scores = Path(tmp, "plan"), Path(tmp, "scores")
            plan.write_text(json.dumps(self.plan))
            for value, status in [(0, 0), (1, 1)]:
                self.new["x"]["c"] = value
                scores.write_text(json.dumps(self.margins))
                with contextlib.redirect_stdout(io.StringIO()) as output:
                    self.assertEqual(main([str(plan), str(scores)]), status)
                report = json.loads(output.getvalue())
                self.assertEqual(report["plan_sha256"], hashlib.sha256(plan.read_bytes()).hexdigest())
                self.assertEqual(report["margins_sha256"], hashlib.sha256(scores.read_bytes()).hexdigest())
            scores.write_text('{"baseline": {}, "baseline": {}}')
            with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as error:
                main([str(plan), str(scores)])
            self.assertEqual(error.exception.code, 2)
