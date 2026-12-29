import hashlib
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace

import numpy as np

from audio_gap_replay import records, replay
from audio_pcm import model_wav


def response(tokens, timestamps):
    return SimpleNamespace(text="".join(tokens).lstrip(), tokens=tokens, timestamps=timestamps)


class ReplayTest(unittest.TestCase):
    def test_retries_share_initial_decode_and_charge_context(self):
        x = np.zeros(128000, dtype="f")
        x[80000:110000] = .1
        for percent, calls in [(62, 0), (63, 1)]:
            lengths = []

            def recognize(samples):
                lengths.append(len(samples))
                if len(lengths) == 1:
                    return response([" Stay", " here."], [1., 4.])
                return response([" Now."], [2.])

            (base, elapsed), (result, total) = replay(x, recognize, percent)
            self.assertEqual(base, "Stay here.")
            self.assertEqual(result.text, base + " Now." * calls)
            self.assertEqual(lengths, [128000] + [80000] * calls)
            self.assertEqual(result.samples, 80000 * calls)
            self.assertGreaterEqual(total, elapsed)

    def test_invalid_budget_and_inconsistent_text(self):
        x = np.zeros(16000)
        for percent in (-1, 101, .5, True):
            with self.assertRaises(ValueError):
                replay(x, None, percent)
        bad = response([], [])
        bad.text = "surprise"
        with self.assertRaises(ValueError):
            replay(x, lambda _: bad, 25)

    def test_no_target_preserved_and_pins_enforced(self):
        wav = model_wav(np.zeros(16000))
        pin = hashlib.sha256(wav).hexdigest()
        case = dict(audio_sha256=pin, condition="quiet", case_key="control",
                    no_target=True, reference_text="")
        plan = dict(cases=[case], platform="cpu", routes=dict(original="a", recovered="b"))
        with TemporaryDirectory() as d:
            path = Path(d) / (pin + ".wav")
            path.write_bytes(wav)

            def run():
                return list(records(plan, Path(d), lambda _: response([], []), 25))

            rows = run()
            self.assertEqual([r["route_id"] for r in rows], ["original", "recovered"])
            self.assertTrue(all(r["no_target"] and not r["hypothesis_text"] for r in rows))
            self.assertEqual(rows[1]["metadata"]["retry_calls"], 0)
            plan["cases"].append(case)
            with self.assertRaisesRegex(ValueError, "duplicate"):
                run()
            path.write_bytes(wav + b"x")
            with self.assertRaisesRegex(ValueError, "fingerprint"):
                run()
