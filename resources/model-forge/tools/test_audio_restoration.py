import unittest

from audio_restoration import RestorationCheck, check_restoration
from audio_selection import Decision


def proof(score, duration=2):
    return {"duration": duration, "score": {"target": score}}


def check(source, enhanced):
    return check_restoration(
        [.4, .6], [proof(.99), source], [proof(.99), enhanced], "target",
        selection_floor=.25, verification_floor=.4, min_seconds=1,
    )


class RestorationTests(unittest.TestCase):
    def test_restoration_cannot_override_source(self):
        for invalid in (proof(.39), proof(.9, .99)):
            result = check(invalid, proof(.99))
            self.assertTrue(result.restored.allowed)
            self.assertIsNone(result.release)

    def test_only_verified_waveform_can_be_returned(self):
        self.assertEqual(check(proof(.4, 1), proof(.5)).release, "restored")
        result = check(proof(.5), proof(.2))
        self.assertEqual(result.release, "separated")
        self.assertEqual(result.separated.channel, 1)

    def test_unaligned_or_corrupt_proof_fails(self):
        with self.assertRaises(ValueError):
            RestorationCheck(Decision(0, "verified"), Decision(1, "verified"))
        with self.assertRaises(ValueError):
            check(proof(.5), proof(float("nan")))
