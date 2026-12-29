"""Regressions for quantized two-receiver training, orientation and split isolation."""
import tempfile
import unittest
from pathlib import Path

import numpy as np

from audio_scene import RATE, digest, write_pcm
import audio_spatial as spatial


class SpatialMask(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        t = np.arange(RATE)/RATE
        left, right = np.sin(2*np.pi*750*t), np.sin(2*np.pi*1750*t)
        self.primary = left*.5 + right*.2
        self.secondary = right*.5 + left*.2
        self.clean = left*.5
        sources = dict(mic0_mix=self.primary, mic1_mix=self.secondary, mic0_target=left*.5,
                       mic1_target=left*.2, mic0_interferer=right*.2, mic1_interferer=right*.5)
        pins = {k: write_pcm(self.root/(k+".wav"), v*32000) for k, v in sources.items()}
        self.row = dict(split="train", scene={"receivers": True}, stems=pins, audio_path="mix.wav")

    def test_fit_recovers_known_sources_and_quantization_survives_export(self):
        # A dev row with no accessible stems must not reach the fitter.
        prohibited = dict(split="dev", scene={"receivers": True})
        models, pins = spatial.train(self.root, [self.row, prohibited])
        self.assertEqual((pins["float32"]["bytes"], pins["int8"]["bytes"]), (3084, 771))
        outputs = {}
        pair = self.primary, self.secondary
        for name in pins:
            y = spatial.observe(pair, 0, name, models)
            self.assertEqual(len(y), RATE)
            self.assertLess(np.std(y-self.clean), np.std(self.primary-self.clean)/3)
            np.testing.assert_array_equal(y, spatial.observe(pair[::-1], 1, name, models))
            outputs[name] = y
        self.assertLess(np.max(abs(outputs["float32"]-outputs["int8"])), .003)
        path = self.root/pins["int8"]["file"]
        path.write_bytes(bytes(771))
        with self.assertRaisesRegex(ValueError, "digest"):
            spatial.load(path, pins["int8"]["sha256"])

    def test_invalid_model_or_unsynchronized_input_cannot_score(self):
        path = self.root/"model.bin"
        for payload in (bytes(5), np.full(spatial.SHAPE, np.nan, dtype="<f4").tobytes()):
            path.write_bytes(payload)
            with self.assertRaises(ValueError):
                spatial.load(path, digest(payload))
        with self.assertRaisesRegex(ValueError, "synchronized"):
            spatial.features(self.primary[:-1], self.secondary)
        with self.assertRaisesRegex(ValueError, "empty"):
            spatial.fit([])

    def test_identity_gate_cannot_be_bypassed_by_a_better_filtered_score(self):
        models, _ = spatial.train(self.root, [self.row])
        mono = write_pcm(self.root/"mix.wav", self.clean*32000)
        row = dict(self.row, case_id="ad", audio_sha256=mono, requested_speaker_id="c", split="dev",
                   stems=dict(self.row["stems"], mix=mono))

        def decode(samples, vector, highpass):
            self.assertTrue(highpass)
            return dict(text="Go", verified=True, cost_ms=25, confidence=.9, score=.87)

        profile = {"c": np.array([1., 0.])}
        engine = (profile, lambda _: np.array([0., 1.]), decode)
        trace, = spatial.measure(self.root, [row], models, engine)
        for name in spatial.ARMS[1:]:
            value = trace["attempts"][name]
            self.assertFalse(value["verified"])
            self.assertGreaterEqual(value["cost_ms"], 25 + value["selection_ms"])

    def test_two_pass_uses_verified_confidence_and_charges_shared_work_once(self):
        first = dict(selection=[.7, .1], selection_ms=30, text="send", confidence=.98,
                     verified=False, cost_ms=110)
        second = dict(first, text="save", verified=True, confidence=.85, cost_ms=150)
        attempts = {"soft": first, "int8": second}
        arms = tuple(attempts)
        winner, result = spatial.select_two_pass(attempts, arms)
        self.assertEqual((winner, result["cost_ms"]), ("int8", 230))
        first["verified"] = True
        self.assertEqual(spatial.select_two_pass(attempts, arms)[0], "soft")
        second["selection_ms"] = 120
        with self.assertRaisesRegex(ValueError, "selection"):
            spatial.select_two_pass(attempts, arms)

    def test_opposed_receivers_preserve_timing_and_have_independent_sensor_noise(self):
        source = lambda k, pos: dict(path=k+".wav", sha256=self.row["stems"][k], speaker_id=k, position_m=pos)
        spec = dict(seed=91, room_m=[6, 5, 3], mic_m=[[2, 2, 1.5]]*2, reflection=.3, snr_db=12, sir_db=1,
                    target=source("mic0_target", [1, 2, 1.5]), interferer=source("mic1_interferer", [3, 2, 1.5]))
        def render():
            return spatial.render(spec, self.root, dict(max_yaw_deg=30))
        pcm, data = render()
        a, b = data["receivers"]
        np.testing.assert_allclose(np.add(a["axis"], b["axis"]), 0.)
        self.assertNotEqual(pcm["mic0_noise"].tobytes(), pcm["mic1_noise"].tobytes())
        repeat, _ = render()
        for index in (0, 1):
            key = f"mic{index}_"
            np.testing.assert_array_equal(pcm[key+"mix"], repeat[key+"mix"])
            np.testing.assert_array_equal(pcm[key+"mix"], sum(pcm[key+s] for s in ("target","noise","interferer")))

    def test_both_speakers_and_absence_are_required(self):
        row = dict(case_id="af", requested_speaker_id="a", speaker_id="a", reference="go", other="stay",
                   split="dev", scene=dict(receivers=[], spec=dict(interferer=dict(speaker_id="b"))))
        enrollment = {key: [dict(sha256=key)] for key in "abc"}
        a, b, c = spatial.requests(row, "abc", enrollment)
        self.assertEqual((a["reference"], b["reference"], c["reference"]), ("go", "stay", ""))
        self.assertEqual(b["requested_speaker_id"], "b")
        self.assertTrue(c["expected_abstain"])
        self.assertEqual(c["requested_speaker_id"], "c")
        with self.assertRaisesRegex(ValueError, "third"):
            list(spatial.requests(row, "ab", enrollment))


if __name__ == "__main__":
    unittest.main()
