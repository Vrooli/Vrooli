import unittest
from unittest.mock import Mock

from audio_corroboration import compare, consensus
from audio_selection import Decision


class LazyDecoding(unittest.TestCase):
    ok = Decision(0, "verified")
    held = Decision(0, "identity")
    pins = ("original", "reconstruction")

    def test_no_decoding_on_hold(self):
        result = compare(self.held, self.ok, self.pins, self.fail, self.fail)
        self.assertIsNone(result.chosen)
        self.assertIsNone(result.original)

    def test_only_original_when_proof_or_channel_differs(self):
        for other in (self.held, Decision(1, "verified")):
            primary = Mock(return_value="keep")
            result = compare(self.ok, other, self.pins, primary, self.fail)
            primary.assert_called_once_with("original")
            self.assertEqual(result.chosen, "keep")

    def test_same_pin_is_not_independent(self):
        primary = Mock(return_value="keep")
        result = compare(self.ok, self.ok, ("a", "a"), primary, self.fail)
        self.assertEqual(result.chosen, "keep")
        primary.assert_called_once_with("a")

    def test_skip_secondary_for_empty_or_unchanged_words(self):
        for new in ("", "...", "KEEP!"):
            result = compare(self.ok, self.ok, self.pins, Mock(side_effect=["Keep.", new]), self.fail)
            self.assertEqual(result.chosen, "Keep.")

    def test_first_disagreement_stops_and_both_must_agree(self):
        for checks, expected in [(["stay"], "Wait."), (["go", "stay"], "Wait."), (["go", "GO."], "Go!")]:
            secondary = Mock(side_effect=checks)
            result = compare(self.ok, self.ok, self.pins, Mock(side_effect=["Wait.", "Go!"]), secondary)
            self.assertEqual(secondary.call_count, len(checks))
            self.assertEqual(result.original, "Wait.")
            self.assertEqual(result.chosen, expected)

    def test_numeric_sign_and_decimal_are_not_cosmetic(self):
        for candidate, other in [("Set -12.", "Set 12."), ("Set 1.5", "Set 1 5")]:
            result = compare(self.ok, self.ok, self.pins, Mock(side_effect=["Wait.", candidate]),
                             Mock(return_value=other))
            self.assertEqual(result.chosen, "Wait.")

    def test_consensus_needs_two_verified_distinct_signals(self):
        for first, second, pins in [(self.held, self.ok, self.pins), (self.ok, self.held, self.pins),
                                    (self.ok, self.ok, ("same", "same"))]:
            self.assertIsNone(consensus(first, second, pins, self.fail).chosen)

    def test_consensus_uses_selected_pins_even_when_source_order_changes(self):
        for rival, expected in [("GO!", "Go."), ("Stop.", None), ("Go?", None)]:
            decode = Mock(side_effect=["Go.", rival])
            result = consensus(self.ok, Decision(1, "verified"), self.pins, decode)
            self.assertEqual(result.chosen, expected)

    def test_consensus_stops_on_empty_first_decode(self):
        decode = Mock(return_value="...")
        self.assertIsNone(consensus(self.ok, self.ok, self.pins, decode).chosen)
        decode.assert_called_once_with("original")
