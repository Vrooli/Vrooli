"""Exercise the local panel, comparison counts and redaction without ML packages."""

import contextlib
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

import measure_frame_stability as sweep
import speaker_panel as panel_tools


class MeasurementTest(unittest.TestCase):
    def test_phases_move_exactly_one_frame_of_silence_and_preserve_pcm(self):
        pcm = bytes.fromhex("0000 00ff 0000 0100 0000")
        shifted = list(sweep.silence_offsets(pcm))
        self.assertEqual(len(shifted), 8)
        for index, data in enumerate(shifted):
            left = 128 * index
            self.assertEqual(data, bytes(left) + pcm + bytes(1024 - left))

    def test_verified_flip_is_distinct_from_insufficient_or_inference_error(self):
        # One baseline, then eight offsets per probe.
        answers = ["match"] * 5 + ["reject"] * 3 + ["insufficient"]
        answers += ["reject"] * 6 + ["insufficient", "match", "error"]
        report = sweep.sweep({"target": [b"A"], "outside": [b"B"]}, Mock(side_effect=answers))
        self.assertFalse(report["passed"])
        self.assertEqual(report["errors"], 1)
        self.assertEqual(report["wrong_accepts"], 1)
        for key, retained in [("target", 4), ("outside", 5)]:
            stats = report[key]
            self.assertEqual(stats["correct_baseline_trials"], 8)
            self.assertEqual(stats["retained"], retained)
            self.assertEqual(stats["sufficiency_flips"], 1)
            self.assertEqual(stats["verified_identity_flips"], 1)
        self.assertEqual(report["outside"]["new_reviews_if_fallback"], 2)
        self.assertEqual(report["target"]["lost_reviews_if_fallback"], 3)

    def test_unanimous_wrong_or_missing_decisions_never_pass(self):
        panel = {"target": [b"A"], "outside": [b"B"]}
        for state in ("match", "reject", "insufficient", "error"):
            report = sweep.sweep(panel, lambda _: state)
            self.assertFalse(report["passed"])
            if state == "error":
                self.assertEqual(report["errors"], 18)
                self.assertEqual(report["target"]["agreements"], 0)
        report = sweep.sweep(panel, lambda x: "match" if b"A" in x else "reject")
        self.assertTrue(report["passed"])
        self.assertEqual(report["outside"]["review_if_fallback"], 0)

    def test_inference_failure_never_becomes_insufficient(self):
        server = Mock(DEFAULT_VERIFY_THRESHOLD=.5)
        server._voiced_embedding.side_effect = [([1.0], 4, 4), RuntimeError("private")]
        decide = panel_tools.decisions(server, panel_tools.enroll(server, [b"aa"]), .5)
        self.assertEqual(decide(b"bb"), "error")
        server._verification_result.assert_not_called()

    def test_centroid_combines_full_unit_embeddings_and_keeps_the_verifier(self):
        for centroid in (False, True):
            server = Mock(MIN_ENROLL_VOICED_SECONDS=3, MIN_VERIFY_VOICED_SECONDS=1,
                          DEFAULT_VERIFY_THRESHOLD=.50)
            server._voiced_embedding.side_effect = [
                ([1., 0.], 5., 4.), ([0., 1.], 5., 4.), (None, .7, .6),
            ]
            server._verification_result.return_value = {"sufficient": False, "matched": False}
            refs = panel_tools.enroll(server, [b"aa", b"bb"], centroid=centroid)
            decide = panel_tools.decisions(server, refs, .40 if centroid else .50)
            self.assertEqual(decide(b"cc"), "insufficient")
            self.assertEqual([c.args[1] for c in server._voiced_embedding.call_args_list], [3, 3, 1])
            _, clips, evidence, cutoff, _ = server._verification_result.call_args.args
            self.assertEqual(evidence, (None, .7, .6))
            self.assertEqual(cutoff, .40 if centroid else .50)
            if centroid:
                self.assertEqual(len(clips), 1)
                for value in clips[0]["embedding"]:
                    self.assertAlmostEqual(value, 2 ** -.5)
            else:
                self.assertEqual([c["embedding"] for c in clips], [[1., 0.], [0., 1.]])

    def test_degenerate_centroids_cannot_supply_enrollment_evidence(self):
        for vectors in ([[1.]], [[1.], [-1.]], [[float("nan")], [1.]]):
            server = Mock(DEFAULT_VERIFY_THRESHOLD=.50)
            server._voiced_embedding.side_effect = [(v, 5, 4) for v in vectors]
            with self.assertRaises(panel_tools.PanelError):
                panel_tools.enroll(server, [b"aa"] * len(vectors), centroid=True)
            server._verification_result.assert_not_called()


class PanelTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name) / "private-panel.json"

        def clip(name, pcm):
            raw = panel_tools.wav_bytes(pcm)
            (self.path.parent / name).write_bytes(raw)
            return {"path": name, "sha256": panel_tools.digest(raw)}

        self.enrollment = clip("private-reference.wav", b"1234")
        self.target = dict(clip("private-target.wav", b"5678"), expected="target", start_sample=1)
        self.outside = dict(clip("private-other.wav", b"abcd"), expected="outside")

    def write(self):
        self.path.write_text(json.dumps({
            "enrollment": [self.enrollment], "probes": [self.target, self.outside],
        }))

    def test_pinned_ranges_and_no_paths_in_pins(self):
        self.write()
        panel, pins = panel_tools.load_panel(self.path)
        self.assertEqual(panel, {"enrollment": [b"1234"], "target": [b"78"], "outside": [b"abcd"]})
        self.assertNotIn("private", json.dumps(pins))
        self.assertEqual(len(pins["wav_sha256"]), 3)

    def test_invalid_ranges_labels_or_enrollment_reuse_rejected(self):
        for change in [
            {"start_sample": -1}, {"samples": 2}, {"samples": False},
            {"expected": "outside"}, {"start_ms": 0}, self.enrollment, {"sha256": "stale"},
        ]:
            with self.subTest(keys=list(change)), patch.dict(self.target, change):
                self.write()
                with self.assertRaises(ValueError):
                    panel_tools.load_panel(self.path)

    def test_invalid_threshold_stops_before_import(self):
        self.write()
        for value in ("nan", "inf", "-0.01", "1.01"):
            args = ["measure", str(self.path), "--hf-home", "private-cache", "--threshold", value]
            with self.subTest(value=value), patch.object(sys, "argv", args), \
                    patch.object(panel_tools, "load_runtime") as load, contextlib.redirect_stdout(io.StringIO()) as out:
                self.assertEqual(panel_tools.run_panel("", __file__, sweep.configure, sweep.run), 2)
                load.assert_not_called()
                self.assertEqual(json.loads(out.getvalue())["reason"], "threshold")

    def test_wrong_thread_count_after_worker_warmup_stops_timing(self):
        server = Mock(_model_warm_error=None)
        server.torch.get_num_threads.return_value = 1
        with patch.dict(sys.modules, {"server": server}), patch.dict(os.environ), \
                patch.object(sys, "addaudithook"), patch.object(sys, "path", sys.path.copy()), \
                patch.object(panel_tools, "expose_snapshot"):
            with self.assertRaisesRegex(panel_tools.PanelError, "^worker_warmup$"):
                panel_tools.load_runtime(self.path.parent, self.path.parent, {})
        server._warm_models.assert_called_once_with()
        server._get_vad.assert_not_called()

    def test_bad_pin_stops_before_import_and_redacts_paths(self):
        self.target["sha256"] = "wrong"
        self.write()
        out = io.StringIO()
        args = ["measure", str(self.path), "--hf-home", "private-cache"]
        with patch.object(sys, "argv", args), patch.object(panel_tools, "load_runtime") as load:
            with contextlib.redirect_stdout(out):
                self.assertEqual(panel_tools.run_panel("", __file__, sweep.configure, sweep.run), 2)
            load.assert_not_called()
        self.assertNotIn("private", out.getvalue())
        self.assertEqual(json.loads(out.getvalue())["reason"], "digest")
        self.assertFalse(json.loads(out.getvalue())["passed"])


if __name__ == "__main__":
    unittest.main()
