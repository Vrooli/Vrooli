"""Offline separator measurement, including timing and disclosure boundaries."""

from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import measure_separation as bench


class SeparationTest(unittest.TestCase):
    def test_ranked_audio_needs_its_own_proof_before_the_deadline(self):
        server = Mock(EXTRACTION_MATCH_THRESHOLD=.25)
        server._decode_to_waveform.return_value = ("wave", 1.5)
        server._extract_target.return_value = (b"bb", .25)
        for seconds, decision, wanted in [
            (.50, "match", True), (.5000001, "match", False),
            (.20, "insufficient", False), (.20, "reject", False),
        ]:
            check = Mock(side_effect=[decision, "match"])
            with self.subTest(seconds=seconds, decision=decision), \
                    patch.object(bench, "clock", side_effect=[0, seconds]):
                row = bench.probe(server, [], check, b"aa", "target", 500)
                self.assertEqual([c.args[0] for c in check.call_args_list], [b"bb", b"aa"])
                self.assertEqual(row["passed"], wanted)
                self.assertEqual(row["original"], "match")

    def test_rejected_source_cannot_hide_bystander_acceptance_on_original(self):
        server = Mock(EXTRACTION_MATCH_THRESHOLD=.25)
        server._decode_to_waveform.return_value = ("wave", 1.5)
        for score, separated, original, passed in [
            (.1, None, "reject", True), (.1, None, "match", False),
            (.1, None, "insufficient", False), (.3, "match", "reject", False),
            (.3, "reject", "reject", True), (.3, "insufficient", "reject", True),
            (.3, "reject", "insufficient", False),
        ]:
            server._extract_target.return_value = (b"bb", score)
            check = Mock(side_effect=[v for v in (separated, original) if v])
            with self.subTest(score=score, separated=separated, original=original):
                row = bench.probe(server, [], check, b"aa", "outside", 500)
                self.assertEqual(row["passed"], passed)
                self.assertEqual(row["separated"], separated)

    def test_late_outside_match_fails_even_when_original_would_block(self):
        server = Mock(EXTRACTION_MATCH_THRESHOLD=.25)
        server._decode_to_waveform.return_value = ("wave", 1.5)
        server._extract_target.return_value = (b"bb", .7)
        with patch.object(bench, "clock", side_effect=[0, 1]):
            row = bench.probe(server, [], Mock(side_effect=["match", "reject"]), b"aa", "outside", 500)
        self.assertFalse(row["passed"])
        self.assertTrue(row["over_budget"])

    def test_cold_probe_and_errors_remain_visible_without_private_details(self):
        server = Mock(EXTRACTION_MATCH_THRESHOLD=.25)
        server._decode_to_waveform.return_value = ("wave", 1.5)
        server._extract_target.side_effect = [(b"bb", .9), ValueError("private"),
                                              (b"bb", .9), (b"bb", .9)]
        panel = {"target": [b"aa", b"cc"], "outside": [b"dd"]}
        check = Mock(side_effect=["match", "match", "error", "match", "reject", "reject"])
        result = bench.measure(server, panel, [], check, 500)
        self.assertTrue(result["cold"]["passed"])
        self.assertEqual(len(result["rows"]), 3)
        self.assertEqual(result["errors"], 2)
        self.assertFalse(result["passed"])
        self.assertNotIn("private", str(result))

    def test_reject_changed_checkpoint_before_loading(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "private.pt"
            path.write_bytes(b"invalid")
            server = Mock()
            with self.assertRaisesRegex(bench.PanelError, "^checkpoint_digest$"):
                bench.conv_tasnet(server, path)
            server.torch.load.assert_not_called()


if __name__ == "__main__":
    unittest.main()
