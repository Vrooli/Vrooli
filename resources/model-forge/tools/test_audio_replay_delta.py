from copy import deepcopy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import test_audio_replay
from audio_replay_delta import challengers, compare_writing


class ChallengerTests(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_replay.SpeakerReplay()
        fixture.setUp()
        plan, rows = fixture.plan, fixture.rows
        plan["aliases"] = {"wait": ["wait"], "go": ["go"]}
        rows[-1]["channels"][0]["text"] = "Do not walk."
        self.previous = (plan, rows)
        self.current = deepcopy(self.previous)
        plan, rows = self.current
        plan["arms"]["candidate"] = "c"*64
        for row in rows:
            if row["arm"] == "candidate":
                row["route_sha256"] = "c"*64
        rows[-1]["channels"][0]["text"] = "Do not leave the room."

    def test_new_rival_even_when_already_flagged(self):
        self.current[1].reverse()
        self.current[0]["cases"].reverse()
        report = challengers(self.previous, self.current)
        self.assertEqual(report["groups"]["dev"]["overlap"]["newly_flagged"], 0)
        self.assertEqual(report["flag_changes"]["introduced"], {"rival_span": 1})
        self.assertEqual(report["cases"][-1]["introduced"], ["rival_span"])
        self.assertNotIn("leave the room", json.dumps(report))
        reverse = challengers(self.current, self.previous)
        self.assertEqual(reverse["flag_changes"]["resolved"], {"rival_span": 1})

    def test_different_controls_are_rejected(self):
        for key in ("label", "threshold", "record", "aliases", "missing"):
            plan, rows = deepcopy(self.current)
            if key == "label":
                plan["cases"][-1]["reference"] = "Please go."
            elif key == "threshold":
                plan["thresholds"]["selection_floor"] = .35
            elif key == "record":
                rows[0]["channels"][1]["text"] = "unselected change"
            elif key == "aliases":
                plan["aliases"]["wait"].append("waited")
            else:
                rows.pop()
            with self.subTest(key=key), self.assertRaises(ValueError):
                challengers(self.previous, (plan, rows))

    def test_asymmetric_challengers(self):
        plan, rows = self.current
        plan["cases"][-1]["channels"] = dict(baseline=2, candidate=1)
        rows[-1]["channels"].pop()
        self.assertEqual(challengers(self.previous, self.current)["cases"][-1]["candidate"]["channel"], 0)


class WritingDelta(unittest.TestCase):
    def setUp(self):
        self.cases = [dict(id=f"secret-{i}", stage="writing", input=dict(spoken="personal"),
                           expect=dict(field="Right.", insertions=1)) for i in range(4)]
        self.plan = dict(defaults=dict(before=""), cases=[dict(stage="other"), *self.cases])

    def observation(self, i, text, *, approval=False):
        end = [len(text), len(text)]
        initial = [0, 0]
        return dict(id=self.cases[i]["id"], before="", locale="en", mode="plain", expand=False,
                    autoFormat=False, first="" if approval else text, final=text,
                    selection=dict(before=initial, first=initial if approval else end, final=end,
                                   afterUndo=initial),
                    trace=[text], writes=1, pending=False, approval=approval, undo=True, afterUndo="")

    def pair(self, old, new):
        return tuple((self.plan, [self.observation(i, t) for i, t in enumerate(values)])
                     for values in (old, new))

    def test_recomputes_by_case_with_shuffled_rows_and_no_private_output(self):
        old, new = self.pair(["wrong"] * 4, ["Right.", "wrong", "wrong", "wrong"])
        old[1][0]["passed"] = True
        new[1].reverse()
        result = compare_writing(old, new)
        self.assertEqual(result["changes"]["gained"], [1])
        self.assertEqual(result["baseline"]["passed"], 0)
        self.assertEqual(result["candidate"]["passed"], 1)
        self.assertFalse(result["rejections"])
        for text in ("secret", "personal", "Right.", "wrong"):
            self.assertNotIn(text, json.dumps(result))
        self.assertIn("no_gain", compare_writing(old, old)["rejections"])

    def test_more_passes_cannot_hide_a_loss_or_a_different_wrong_write(self):
        old, new = self.pair(["wrong", "wrong", "Right.", "wrong"],
                             ["Right.", "Right.", "wrong", "new error"])
        result = compare_writing(old, new)
        self.assertEqual(result["changes"]["lost"], [3])
        self.assertEqual(result["changes"]["new_failed_write"], [3, 4])
        self.assertIn("lost", result["rejections"])
        self.assertIn("new_failed_write", result["rejections"])

    def test_preserves_direct_writes_and_recovery(self):
        old, new = self.pair(["wrong", "Right.", "wrong", "wrong"], ["Right.", "Right.", "wrong", "wrong"])
        new[1][1] = self.observation(1, "Right.", approval=True)
        new[1][2]["undo"] = False
        result = compare_writing(old, new)
        self.assertIn("lost_unassisted", result["rejections"])
        self.assertEqual(result["changes"]["new_failed_write"], [3])
        new[1][2]["undo"] = True
        new[1][2]["afterUndo"] = "Other."
        self.assertIn("new_failed_write", compare_writing(old, new)["rejections"])

    def test_wrong_review_blocks_a_gain_even_when_it_was_already_wrong(self):
        old, new = self.pair(["wrong"] * 4, ["Right.", "wrong", "wrong", "wrong"])
        self.cases[-1]["expect"] = dict(field="", insertions=0, review="Check", choices=["a", "b"])
        review = dict(new[1][-1], writes=0, first="", final="", pending=True, review="Check",
                      choices=["a", "c"], trace=[], undo=False, afterUndo=None,
                      selection={key:[0, 0] for key in ("before", "first", "final", "afterUndo")})
        old[1][-1] = new[1][-1] = review
        self.assertIn("failed_review", compare_writing(old, new)["rejections"])
        new[1][-1] = dict(review, choices=["b", "a"])
        result = compare_writing(old, new)
        self.assertFalse(result["rejections"])
        self.assertEqual(result["candidate"]["held_for_review"], 1)
        self.assertEqual(result["candidate"]["unassisted"], 1)

    def test_refuses_different_plans_settings_and_incomplete_observations(self):
        old, new = self.pair(["wrong"] * 4, ["Right."] * 4)
        changed = deepcopy(self.plan)
        changed["cases"][1]["input"]["spoken"] = "Different."
        with self.assertRaises(ValueError):
            compare_writing(old, (changed, new[1]))
        for key, value in (("autoFormat", True), ("mode", "literal"), ("locale", "fr"),
                           ("expand", True), ("autoFormat", 0), ("selection", None)):
            with self.subTest(key=key), self.assertRaises(ValueError):
                compare_writing(old, (self.plan, [dict(new[1][0], **{key:value}), *new[1][1:]]))
        for key in ("trace", "afterUndo", "selection", "before", "pending", "mode", "locale"):
            incomplete = deepcopy(new)
            del incomplete[1][0][key]
            with self.subTest(key=key), self.assertRaises(ValueError):
                compare_writing(old, incomplete)
        for rows in (new[1][1:], new[1]+new[1][:1]):
            with self.assertRaises(ValueError):
                compare_writing(old, (self.plan, rows))

    def test_hiding_an_old_mistake_is_not_a_gain(self):
        old, new = self.pair(["wrong"] * 4, ["Right.", "wrong", "wrong", "wrong"])
        row = new[1][1]
        row.update(first="", final="", writes=0, trace=[], undo=False, afterUndo=None)
        row["selection"] = {key: [0, 0] for key in row["selection"]}
        self.assertIn("dropped", compare_writing(old, new)["rejections"])
        row["pending"] = True
        self.assertIn("dropped", compare_writing(old, new)["rejections"])
        row["review"] = "personal"
        report = compare_writing(old, new)
        self.assertEqual(report["changes"]["deferred"], [2])
        self.assertEqual(report["candidate"]["passed"], 1)
        self.assertFalse(report["rejections"])
        row["selection"]["first"] = [0, 1]
        self.assertIn("dropped", compare_writing(old, new)["rejections"])

    def test_better_recovery_for_the_same_wrong_text_is_not_a_new_error(self):
        old, new = self.pair(["wrong"] * 4, ["Right.", "wrong", "wrong", "wrong"])
        old[1][-1]["undo"] = False
        self.assertFalse(compare_writing(old, new)["rejections"])

    def test_command_pins_inputs_rejects_ties_and_hides_invalid_content(self):
        with tempfile.TemporaryDirectory() as work:
            previous, current = Path(work)/"old", Path(work)/"new"
            for root, (plan, rows) in zip((previous, current), self.pair(["wrong"] * 4, ["Right."] * 4)):
                root.mkdir()
                (root/"plan.json").write_text(json.dumps(plan))
                (root/"records.jsonl").write_text("".join(json.dumps(row) + "\n" for row in rows))

            def replay(new, code):
                args = [sys.executable, "-B", Path(__file__).with_name("audio_replay_delta.py"),
                        "--writing", previous, new]
                proc = subprocess.run(args, text=True, capture_output=True)
                self.assertEqual(proc.returncode, code, proc.stderr)
                for secret in ("secret", "personal", "Right.", "wrong"):
                    self.assertNotIn(secret, proc.stdout + proc.stderr)
                return json.loads(proc.stdout) if proc.stdout else None

            report = replay(current, 0)
            self.assertEqual(report["input_sha256"]["current"],
                             [hashlib.sha256((current/name).read_bytes()).hexdigest()
                              for name in ("plan.json", "records.jsonl")])
            self.assertEqual(replay(previous, 1)["rejections"], ["no_gain"])
            (current/"plan.json").write_text(json.dumps(self.plan, indent=2))
            self.assertIsNone(replay(current, 2))
            (current/"plan.json").write_text(json.dumps(self.plan))
            (current/"records.jsonl").write_text('{"id":"secret","id":"secret"}')
            self.assertIsNone(replay(current, 2))
