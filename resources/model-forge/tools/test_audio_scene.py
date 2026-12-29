import json
import tempfile
import unittest
import wave
from pathlib import Path

import numpy as np

import audio_scene as scene
from audio_ctc_lora_train import read_manifest_rows


class Paths(unittest.TestCase):
    def test_direct_pressure_and_delay(self):
        dry = np.zeros(100)
        dry[10] = 1
        mic = np.array([1., 1., 1.])
        for distance in (1, 2):
            x, paths = scene.propagate(dry, mic + [distance, 0, 0], (mic, mic),
                                       np.array([6., 5., 3.]), 0, 256)
            self.assertEqual(len(paths), 1)
            self.assertAlmostEqual(x.sum(), 1 / distance)
            self.assertAlmostEqual(np.average(np.arange(256), weights=x), 10 + distance * 16000 / 343)

    def test_reflected_paths_and_motion(self):
        start = np.array([1., 1., 1.])
        _, paths = scene.propagate(np.ones(100), np.array([2., 1., 1.]),
                                   (start, start + [0, 1, 0]), np.array([5., 6., 4.]), .7, 3200)
        self.assertEqual(len(paths), 7)
        self.assertAlmostEqual(paths[0]["delay_samples"][1], 2**.5 * 16000 / 343)
        self.assertAlmostEqual(paths[1]["delay_samples"][0], 3 * 16000 / 343)
        self.assertAlmostEqual(paths[2]["delay_samples"][0], 7 * 16000 / 343)


    def test_translation_uses_emission_position(self):
        # Receiver is 1 m ahead of the speaker, both moving at 3 m/s.
        room = np.array([10., 4., 3.])
        start = np.array([2., 1., 1.])
        mic = (start, start + [3, 0, 0])
        target = start - [1, 0, 0]
        params = dict(step_hz=3, mouth_amplitude_m=0, mic_amplitude_m=0, mic_phase_rad=0)
        motion = scene.gait_motion(params, room, mic, target, scene.RATE + 1)
        _, paths = scene.propagate(np.ones(scene.RATE), target, mic, room, 0.5,
                                   scene.RATE + 1, motion, True)
        self.assertAlmostEqual(paths[0]["delay_samples"][1], scene.RATE / (scene.SPEED - 3))
        # The x=0 wall image travels away from the receiver.
        self.assertAlmostEqual(paths[1]["delay_samples"][1], 9 * scene.RATE / (scene.SPEED + 3))

    def test_gait_reflected_height_uses_delayed_phase(self):
        room = np.array([10., 4., 3.])
        start = np.array([2., 1., 1.])
        target = start + [0, 0, .4]
        mic = (start, start)
        params = dict(step_hz=2.25, mouth_amplitude_m=.04, mic_amplitude_m=.09, mic_phase_rad=.3)
        motion = scene.gait_motion(params, room, mic, target, scene.RATE + 1)
        _, paths = scene.propagate(np.ones(scene.RATE), target, mic, room, .7,
                                   scene.RATE + 1, motion, True)
        delay = paths[5]["delay_samples"][1] / scene.RATE
        phase = 2 * np.pi * params["step_hz"]
        expected = 2.4 + .09 * np.sin(phase + .3) + .04 * np.sin(phase * (1 - delay))
        self.assertAlmostEqual(delay * scene.SPEED, expected, places=8)


class Scene(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.spec = dict(schema="model-forge.audio-scene/v1", environment_id="room",
                         room_m=[6, 5, 4], mic_m=[[1, 1, 1], [1, 2, 1]], seed=3,
                         reflection=.5, sir_db=-3, snr_db=10)
        for key, rate, pos in [("target", 16000, [2, 1, 1]), ("interferer", 24000, [3, 1, 1])]:
            path = self.root / (key + ".wav")
            with wave.open(str(path), "wb") as writer:
                writer.setparams((1, 2, rate, 0, "NONE", ""))
                samples = np.zeros(rate)
                samples[:rate // 2] = 8000 * np.sin(2 * np.pi * 440 * np.arange(rate // 2) / rate)
                writer.writeframes(samples.astype("<i2").tobytes())
            self.spec[key] = dict(path=path.name, sha256=scene.digest(path.read_bytes()),
                                  speaker_id=key, text="fixture", position_m=pos)

    def test_match_noise_to_either_active_speaker(self):
        from audio_scene_levels import active_snr, match_active_snr
        self.spec.pop("sir_db")
        self.spec["interferer"]["start_sample"] = 12000
        self.spec["speaker_level_db"] = 12
        for role in ("target", "interferer"):
            adjusted = match_active_snr(self.spec, self.root, role, 5)
            self.assertEqual(self.spec["snr_db"], 10)
            self.assertEqual(adjusted, dict(self.spec, snr_db=adjusted["snr_db"]))
            pcm, report = scene.render(adjusted, self.root)
            self.assertAlmostEqual(report["metrics"]["speaker_level_db"], 12, delta=.1)
            self.assertAlmostEqual(active_snr(pcm, role), 5, delta=.05)
            other = "target" if role == "interferer" else "interferer"
            self.assertGreater(abs(active_snr(pcm, other) - 5), 11)

    def test_noise_matching_uses_the_delayed_background_window(self):
        from audio_scene_levels import active_snr, match_active_snr
        self.spec.pop("sir_db")
        self.spec["speaker_level_db"] = 0
        self.spec["interferer"]["start_sample"] = 16000
        path = self.root / "rising.wav"
        noise = np.tile([100, -100], 24000)
        noise[16000:] *= 10
        with wave.open(str(path), "wb") as writer:
            writer.setparams((1, 2, 16000, 0, "NONE", ""))
            writer.writeframes(noise.astype("<i2").tobytes())
        self.spec["background"] = dict(path=path.name, sha256=scene.digest(path.read_bytes()),
                                       start_sample=0)
        adjusted = match_active_snr(self.spec, self.root, "interferer", 5)
        pcm, _ = scene.render(adjusted, self.root)
        self.assertAlmostEqual(active_snr(pcm, "interferer"), 5, delta=.05)
        self.assertAlmostEqual(active_snr(pcm, "target"), 25, delta=.1)

    def test_noise_matching_rejects_ambiguous_levels(self):
        from audio_scene_levels import match_active_snr
        with self.assertRaisesRegex(ValueError, "two speakers"):
            match_active_snr(self.spec, self.root, "target", 5)
        self.spec.pop("sir_db")
        self.spec["speaker_level_db"] = 3
        for bad in (True, float("nan"), 61):
            with self.assertRaises(ValueError):
                match_active_snr(self.spec, self.root, "target", bad)
        with self.assertRaisesRegex(ValueError, "additional noise"):
            match_active_snr(dict(self.spec, wind={}), self.root, "target", 5)

    def test_cardioid_changes_pressure_without_rebalancing(self):
        from audio_array import render_cardioid
        self.spec.update(mic_m=[[1, 1, 1]] * 2, reflection=0)
        self.spec["interferer"]["position_m"] = [.5, 1, 1]
        for axis, target, rival in (([2, 0, 0], 1, 0), ([0, 1, 0], .5, .5), ([-1, 0, 0], 0, 1)):
            ref, alt, report = render_cardioid(self.spec, self.root, axis)
            for key, level in (("target", target), ("interferer", rival), ("noise", 1)):
                np.testing.assert_allclose(alt[key], ref[key] * level, atol=.5)
            np.testing.assert_array_equal(alt["mix"], alt["target"] + alt["interferer"] + ref["noise"])
            self.assertEqual(report["paths"]["target"][0]["pressure_range"], [target, target])

    def test_cardioid_tracks_reflected_and_moving_sources(self):
        from audio_array import render_cardioid
        self.spec.update(gait=dict(step_hz=3, mouth_amplitude_m=0, mic_amplitude_m=0, mic_phase_rad=0))
        _, _, report = render_cardioid(self.spec, self.root, [1, 0, 0])
        paths = report["paths"]["target"]
        self.assertEqual(paths[0]["pressure_range"][1], 1)
        self.assertAlmostEqual(paths[1]["pressure_range"][0], 0)
        self.assertGreater(paths[0]["pressure_range"][0], .9999)
        # The stationary interferer moves off axis as the receiver travels.
        lo, hi = report["paths"]["interferer"][0]["pressure_range"]
        self.assertAlmostEqual(lo, (1 + 2 / np.sqrt(5)) / 2)
        self.assertEqual(hi, 1)

    def test_cardioid_turn_uses_receiver_time(self):
        from audio_array import render_cardioid
        self.spec.update(mic_m=[[1, 1, 1]] * 2, reflection=0)
        turn = dict(axis=[0, 0, 2], radians=np.pi, start_sample=1200, end_sample=5200)
        for gait in (False, True):
            if gait:
                self.spec["gait"] = dict(step_hz=3, mouth_amplitude_m=0,
                                         mic_amplitude_m=0, mic_phase_rad=0)
            ref, alt, report = render_cardioid(self.spec, self.root, [1, 0, 0], turn=turn)
            self.assertEqual(report["turn"]["axis"], [0, 0, 1])
            samples = np.arange(len(ref["target"]))
            response = (1 + np.cos(np.pi * np.clip((samples - 1200) / 4000, 0, 1))) / 2
            np.testing.assert_allclose(alt["target"], ref["target"] * response, atol=1)
            np.testing.assert_array_equal(alt["noise"], ref["noise"])

    def test_opposed_turns_reconstruct_omni_speech_with_gait_and_reflections(self):
        from audio_array import render_cardioid
        self.spec["gait"] = dict(step_hz=2, mouth_amplitude_m=.05,
                                 mic_amplitude_m=.1, mic_phase_rad=.5)
        turn = dict(axis=[1, 0, 2], radians=-np.pi, start_sample=200, end_sample=16010)
        ref, a, _ = render_cardioid(self.spec, self.root, [1, 1, 0], turn=turn)
        _, b, _ = render_cardioid(self.spec, self.root, [-1, -1, 0], turn=turn)
        for k in ("target", "interferer"):
            np.testing.assert_allclose(a[k] + b[k], ref[k], atol=1)

    def test_invalid_turns(self):
        from audio_array import render_cardioid
        valid = dict(axis=[0, 0, 1], radians=np.pi, start_sample=100, end_sample=400)
        for patch in (dict(axis=[0, 0, 0]), dict(radians=np.nan), dict(radians=7),
                      dict(start_sample=True), dict(start_sample=-1), dict(end_sample=100),
                      dict(end_sample=99999), dict(speed=2)):
            with self.assertRaises(ValueError):
                render_cardioid(self.spec, self.root, [1, 0, 0], turn=dict(valid, **patch))

    def test_cardioid_rejects_invalid_direction(self):
        from audio_array import render_cardioid
        for axis in (None, [], [0, 0, 0], [True, 0, 0], [np.nan, 1, 0], [0, 0, np.inf]):
            with self.assertRaises(ValueError):
                render_cardioid(self.spec, self.root, axis)

    def test_recorded_background_uses_pinned_offset_and_preserves_sum(self):
        from audio_array import render_pair
        noise = np.random.default_rng(53).integers(-5000, 5000, 32000, dtype="<i2")
        path = self.root / "cafe.wav"
        with wave.open(str(path), "wb") as writer:
            writer.setparams((1, 2, scene.RATE, 0, "NONE", ""))
            writer.writeframes(noise.tobytes())
        entry = dict(path=path.name, sha256=scene.digest(path.read_bytes()), start_sample=237)
        self.spec["background"] = entry
        pcm, report = scene.render(self.spec, self.root)
        metrics = report["metrics"]
        self.assertAlmostEqual(metrics["snr_db"], 10, delta=.1)
        window = noise[237:237 + report["frames"]]
        expected = np.rint(window * metrics["noise_gain"] * metrics["capture_gain"])
        np.testing.assert_array_equal(pcm["noise"], expected)
        np.testing.assert_array_equal(pcm["mix"], pcm["target"] + pcm["interferer"] + pcm["noise"])
        with self.assertRaisesRegex(ValueError, "unsupported array"):
            render_pair(self.spec, self.root, [.04, 0, 0])
        for bad in [dict(start_sample=-1), dict(start_sample=True), dict(start_sample=31999),
                    dict(sha256="0" * 64), dict(loop=True)]:
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                scene.render(dict(self.spec, background=dict(entry, **bad)), self.root)
        del self.spec["snr_db"]
        with self.assertRaisesRegex(ValueError, "snr_db"):
            scene.render(self.spec, self.root)

    def test_noise_excitation_changes_periodicity_without_changing_level(self):
        plain = scene.source_signal(self.spec, "target", self.root)
        self.spec["target"].update(excitation="noise-v1", start_sample=320)
        dry = scene.source_signal(self.spec, "target", self.root)
        self.assertFalse(dry[:320].any())
        self.assertEqual(len(dry), len(plain) + 320)
        self.assertAlmostEqual(scene.rms(dry[320:]), scene.rms(plain))
        # The fixture repeats exactly every 400 samples (11 periods).
        self.assertLess(abs(np.corrcoef(dry[640:7040], dry[1040:7440])[0, 1]), .3)
        np.testing.assert_array_equal(dry, scene.source_signal(self.spec, "target", self.root))
        self.spec["seed"] += 1
        self.assertFalse(np.array_equal(dry, scene.source_signal(self.spec, "target", self.root)))
        self.spec["target"]["excitation"] = "whisper"
        with self.assertRaisesRegex(ValueError, "excitation"):
            scene.render(self.spec, self.root)

    def test_receiver_pair_shares_excitation_before_propagation(self):
        from audio_array import render_pair
        self.spec.update(reflection=0, mic_m=[[1, .75, 1]] * 2)
        self.spec["target"]["excitation"] = "noise-v1"
        first, second, _ = render_pair(self.spec, self.root, [0, .5, 0])
        np.testing.assert_array_equal(first["target"], second["target"])

    def build(self, name):
        path = self.root / "input.json"
        path.write_text(json.dumps(self.spec))
        return scene.build(path, self.root / name)

    def test_synchronous_pair_preserves_reference_and_pressure(self):
        from audio_array import render_pair
        self.spec.update(reflection=0, mic_m=[[1, 1, 1]] * 2)
        original, _ = scene.render(self.spec, self.root)
        a, b, report = render_pair(self.spec, self.root, [-.5, 0, 0])
        for name in original:
            np.testing.assert_array_equal(original[name], a[name])
        np.testing.assert_array_equal(b["mix"], b["target"] + b["interferer"] + b["noise"])
        self.assertFalse(np.array_equal(a["noise"], b["noise"]))
        for name, distance in (("target", 1.5), ("interferer", 2.5)):
            delay = report["paths"][name][0]["delay_samples"][0]
            self.assertAlmostEqual(delay, distance * scene.RATE / scene.SPEED)
            self.assertAlmostEqual(scene.rms(b[name].astype(float)) / scene.rms(a[name].astype(float)),
                                   (distance - .5) / distance, delta=.01)

    def test_pair_rejects_invalid_geometry_and_unmodeled_noise(self):
        from audio_array import render_pair
        for offset in ([0, 0, 0], [1, 2], [0, np.nan, 0], [-2, 0, 0]):
            with self.assertRaises(ValueError):
                render_pair(self.spec, self.root, offset)
        with self.assertRaisesRegex(ValueError, "wind"):
            render_pair(dict(self.spec, wind={}), self.root, [.04, 0, 0])

    def test_tracking_overlap_preserves_edges_and_short_tail(self):
        from audio_tracking import steer_pair
        from unittest.mock import patch
        rng = np.random.default_rng(710)
        for length in (1024, 16000, 32001, 48500):
            pair = rng.normal(size=(2, length))
            with patch("audio_tracking._steer", side_effect=lambda x, d: x[0]):
                out = steer_pair(pair, tracking=True)
            np.testing.assert_allclose(out, pair[0], atol=1e-12)

    def test_tracking_input_and_silence(self):
        from audio_tracking import steer_pair
        for tracking in (False, True):
            silence = np.zeros((2, 32150))
            np.testing.assert_array_equal(steer_pair(silence, tracking=tracking), silence[0])
            with self.assertRaisesRegex(ValueError, "independent"):
                steer_pair(np.ones_like(silence), tracking=tracking)
        for distance in (0, True, np.nan, np.inf):
            with self.assertRaises(ValueError):
                steer_pair(silence, distance_m=distance)

    def test_central_delay_sign_and_silence(self):
        from audio_array import near_center_lag
        x = np.random.default_rng(112).normal(size=16001)
        pair = np.stack([x, np.roll(x, 1)])
        self.assertAlmostEqual(near_center_lag(pair), -1, delta=.03)
        self.assertAlmostEqual(near_center_lag(pair[::-1]), 1, delta=.03)
        self.assertIsNone(near_center_lag(np.zeros_like(pair)))

    def test_off_axis_cancellation(self):
        from audio_array import cancel_off_axis
        rng = np.random.default_rng(72)
        target, other = rng.normal(size=(2, 32771))
        pair = np.stack([target + other, target + np.roll(other, 2)])
        result = cancel_off_axis(pair)
        self.assertEqual(result.shape, target.shape)
        self.assertLess(np.linalg.norm(result - target),
                        .6 * np.linalg.norm(pair.mean(axis=0) - target))
        np.testing.assert_allclose(cancel_off_axis(pair[::-1]), result, atol=1e-10)
        np.testing.assert_array_equal(cancel_off_axis(np.zeros_like(pair)), np.zeros_like(target))
        for invalid in (pair[:1], pair[:, :30], np.stack([target, target])):
            with self.assertRaises(ValueError):
                cancel_off_axis(invalid)

    def test_unusable_receiver_pair_fails_before_separation(self):
        from audio_array import separate_pair
        rng = np.random.default_rng(373)
        for window, length in [(128, 257), (1024, 25600)]:
            x = rng.choice([-1., .99], size=length)
            for gain in (1., -1., .37, 0.):
                for pair in (np.stack([x, x * gain]), np.stack([x * gain, x])):
                    with self.subTest(window=window, gain=gain):
                        with self.assertRaisesRegex(ValueError, "independent"):
                            separate_pair(pair, window=window)

    def test_gain_copy_after_float32_rounding(self):
        from audio_array import separate_pair
        x = np.random.default_rng(19).normal(size=4096).astype("f")
        pair = np.stack([x, x * .37])
        for samples in (pair, pair.astype(float)):
            with self.assertRaisesRegex(ValueError, "independent"):
                separate_pair(samples)

    def test_quiet_independent_receiver_preserves_reference(self):
        from audio_array import separate_pair
        pair = np.random.default_rng(72).normal(size=(2, 4096))
        pair[1] *= .001
        separated = separate_pair(pair)
        np.testing.assert_allclose(separated.sum(axis=0), pair[0], atol=1e-8)

    def test_speech_weighting_keeps_full_band_projection(self):
        from audio_array import separate_pair
        rng = np.random.default_rng(44)
        pair = rng.normal(size=(2, 4097))
        pair += 4 * np.sin(2 * np.pi * 90 * np.arange(pair.shape[1]) / 16000)
        baseline = separate_pair(pair, window=256, iterations=3)
        weighted = separate_pair(pair, window=256, iterations=3, speech_weighting=True)
        self.assertFalse(np.allclose(baseline, weighted))
        np.testing.assert_allclose(weighted.sum(0), pair[0], atol=1e-8)
        with self.assertRaises(ValueError):
            separate_pair(pair, speech_weighting="false")

    def test_blind_projection_conserves_reference(self):
        from audio_array import separate_pair
        rng = np.random.default_rng(42)
        for x in (rng.normal(size=(2, 4127)), np.zeros((2, 4127))):
            y = separate_pair(x, window=256, iterations=3)
            self.assertEqual(y.shape, x.shape)
            np.testing.assert_allclose(y.sum(axis=0), x[0], atol=1e-8)
        for x in (np.zeros((3, 2048)), np.ones((2, 12)), np.full((2, 2048), np.nan)):
            with self.assertRaises(ValueError):
                separate_pair(x)

    def test_capture_origins_share_one_receiver_timeline(self):
        for speaker in ("target", "interferer"):
            self.spec[speaker]["start_sample"] = 640
        baseline = self.build("baseline")
        self.spec["capture_origins"] = [0, 71, 171, 320]
        report = self.build("views")
        folder = self.root / "views"
        for name, pin in baseline["files"].items():
            self.assertEqual(report["files"][name], pin)
        rows = list(map(json.loads, (folder / "captures.jsonl").read_text().splitlines()))
        self.assertEqual(len(rows), 4)
        with wave.open(str(folder / "mix.wav")) as reader:
            mix = reader.readframes(reader.getnframes())
        for row, start in zip(rows, self.spec["capture_origins"]):
            self.assertEqual(row["audio"], f"capture-{start}.wav")
            self.assertEqual(row["environment_id"], self.spec["environment_id"])
            path = folder / row["audio"]
            self.assertEqual(report["files"][path.name], scene.digest(path.read_bytes()))
            with wave.open(str(path)) as reader:
                self.assertEqual(reader.getnframes(), report["frames"] - 320)
                raw = reader.readframes(report["capture_frames"])
                self.assertEqual(raw, mix[2 * start:2 * (start + report["capture_frames"])])
                self.assertTrue(any(raw[:128]))

    def test_capture_origins_require_complete_speech_and_valid_clock(self):
        for origins in (None, [], [0], [1, 2], [0, 1, 1], [0, 2, 1],
                        [0, True], [0, 1.5], [0, 16001], list(range(65))):
            with self.subTest(origins=origins), self.assertRaisesRegex(ValueError, "capture origins"):
                self.spec["capture_origins"] = origins
                self.build("invalid")
            self.assertFalse((self.root / "invalid").exists())
        pcm = {k: np.zeros(100) for k in ("target", "interferer", "mix")}
        for key in ("target", "interferer"):
            for index in (4, -5):
                pcm[key][index] = 1
                with self.assertRaisesRegex(ValueError, "truncate " + key):
                    scene.capture_views(pcm, [0, 5])
                pcm[key][index] = 0

    def carrier(self):
        self.spec.update(
            gait=dict(step_hz=4, mouth_amplitude_m=.03, mic_amplitude_m=.1, mic_phase_rad=0),
            impact=dict(frequency_hz=100, decay_ms=50, snr_db=2),
            wind=dict(velocity_mps=[2, 0, 0], cutoff_hz=150, snr_db=5))

    def test_pair_advects_wind_and_shares_rigid_contact(self):
        from audio_array import render_pair
        self.carrier()
        self.spec.update(mic_m=[[1, 1, 1]] * 2)
        self.spec["gait"]["mic_amplitude_m"] = 0
        reference, _ = scene.render(self.spec, self.root)
        for sign in (1, -1):
            first, second, report = render_pair(self.spec, self.root, [sign * .04, 0, 0])
            for key in reference:
                np.testing.assert_array_equal(first[key], reference[key])
            np.testing.assert_array_equal(first["impact"], second["impact"])
            # Four centimetres at two metres per second is 320 samples.
            upstream, downstream = (first, second) if sign == 1 else (second, first)
            np.testing.assert_array_equal(upstream["wind"][:-320], downstream["wind"][320:])
            self.assertAlmostEqual(report["wind"]["delay_samples"][0], sign * 320)
            np.testing.assert_array_equal(second["mix"], sum(
                second[k] for k in ("target", "interferer", "wind", "impact", "noise")))

    def test_moving_crosswind_is_seeded_and_decorrelates(self):
        from audio_array import render_pair
        self.carrier()
        first, second, report = render_pair(self.spec, self.root, [0, .2, 0])
        _, repeat, _ = render_pair(self.spec, self.root, [0, .2, 0])
        np.testing.assert_array_equal(second["wind"], repeat["wind"])
        self.assertLess(abs(np.corrcoef(first["wind"], second["wind"])[0, 1]), .25)
        self.assertLess(report["wind"]["delay_samples"][0], report["wind"]["delay_samples"][1])

    def test_receiver_noise_timing_decay_and_level(self):
        self.carrier()
        pcm, report = scene.render(self.spec, self.root)
        metrics = report["metrics"]
        self.assertEqual(metrics["impact_samples"], [3000, 7000, 11000, 15000])
        self.assertFalse(pcm["impact"][:3001].any())
        # Same oscillator phase one 10 ms cycle later.
        self.assertAlmostEqual(pcm["impact"][3200] / pcm["impact"][3040], np.exp(-.2), places=3)
        for field, level in (("impact_snr_db", 2), ("wind_snr_db", 5), ("snr_db", 10), ("sir_db", -3)):
            self.assertAlmostEqual(metrics[field], level, delta=.1)
        self.assertTrue(np.array_equal(pcm["mix"], sum(pcm[k] for k in
            ("target", "interferer", "noise", "impact", "wind"))))
        speed = scene.RATE / (report["frames"] - 1)
        low, high = metrics["air_speed_mps"]
        self.assertAlmostEqual(low, np.hypot(2, speed))
        self.assertAlmostEqual(high, np.sqrt(low**2 + (.8 * np.pi)**2))

    def test_wind_is_seeded_independent_and_low_frequency(self):
        self.carrier()
        a, b = self.build("one"), self.build("two")
        self.assertEqual(a["files"], b["files"])
        first, _ = scene.render(self.spec, self.root)
        self.spec["seed"] += 1
        second, _ = scene.render(self.spec, self.root)
        self.assertFalse(np.array_equal(first["wind"], second["wind"]))
        self.assertLess(abs(np.corrcoef(first["wind"], first["noise"])[0, 1]), .05)
        power = abs(np.fft.rfft(first["wind"]))**2
        freq = np.fft.rfftfreq(len(first["wind"]), 1 / scene.RATE)
        self.assertGreater(power[freq < 500].sum() / power.sum(), .95)

    def test_rejects_invalid_receiver_noise(self):
        self.carrier()
        for key, change in [("wind", {"velocity_mps": [0, False, 0]}),
                            ("wind", {"cutoff_hz": 0}), ("wind", {"snr_db": float("nan")}),
                            ("impact", {"frequency_hz": 4000}), ("impact", {"decay_ms": 0}),
                            ("impact", {"extra": True})]:
            with self.subTest(change=change), self.assertRaises(ValueError):
                scene.render({**self.spec, key: {**self.spec[key], **change}}, self.root)
        self.spec["mic_m"][1] = self.spec["mic_m"][0]
        self.spec["gait"]["mic_amplitude_m"] = 0
        self.spec["wind"]["velocity_mps"] = [0, 0, 0]
        with self.assertRaisesRegex(ValueError, "relative airflow"):
            scene.render(self.spec, self.root)
        del self.spec["gait"]
        with self.assertRaisesRegex(ValueError, "missing gait"):
            scene.render(self.spec, self.root)

    def test_shared_gait_and_stationary_interferer(self):
        self.spec["gait"] = dict(step_hz=3, mouth_amplitude_m=.03, mic_amplitude_m=.11, mic_phase_rad=1.5)
        pcm, report = scene.render(self.spec, self.root)
        target = report["paths"]["target"][0]
        other = report["paths"]["interferer"][0]
        self.assertTrue(target["follows_receiver"])
        self.assertFalse(other["follows_receiver"])
        self.assertGreater(np.ptp(target["delay_range_samples"]), .1)
        self.assertGreater(np.ptp(other["delay_range_samples"]), 8)
        np.testing.assert_array_equal(pcm["mix"], pcm["target"] + pcm["interferer"] + pcm["noise"])
        self.assertAlmostEqual(report["metrics"]["sir_db"], -3, places=2)
        self.assertAlmostEqual(report["metrics"]["snr_db"], 10, places=2)
        repeated, _ = scene.render(self.spec, self.root)
        np.testing.assert_array_equal(pcm["mix"], repeated["mix"])

    def test_gait_rejects_unphysical_trajectories(self):
        for patch in ({"step_hz": True}, {"mic_phase_rad": float("nan")}, {"step_hz": 0},
                      {"step_hz": 6, "mic_amplitude_m": .4}, {"extra": 1}, {"mouth_amplitude_m": -.1}):
            self.spec["gait"] = dict(step_hz=3, mouth_amplitude_m=.03, mic_amplitude_m=.1,
                                     mic_phase_rad=0) | patch
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                scene.render(self.spec, self.root)
        self.spec["gait"]["mouth_amplitude_m"] = .03
        self.spec["target"]["position_m"] = [2, 4.5, 1]
        with self.assertRaisesRegex(ValueError, "inside"):
            scene.render(self.spec, self.root)
        self.spec["target"]["position_m"] = [1, 1, 1.1]
        with self.assertRaisesRegex(ValueError, "too close"):
            scene.render(self.spec, self.root)

    def test_staggered_emission_after_resampling(self):
        self.spec["mic_m"][1] = self.spec["mic_m"][0]
        self.spec["reflection"] = 0
        original, _ = scene.render(self.spec, self.root)
        self.spec["interferer"]["start_sample"] = 3200
        delayed, report = scene.render(self.spec, self.root)
        self.assertEqual(len(delayed["mix"]), len(original["mix"]) + 3200)
        def onset(signal):
            return np.flatnonzero(signal)[0]
        self.assertEqual(onset(delayed["interferer"]) - onset(original["interferer"]), 3200)
        self.assertEqual(onset(delayed["target"]), onset(original["target"]))
        self.assertLess(report["metrics"]["overlap"], .7)
        self.assertAlmostEqual(report["metrics"]["sir_db"], -3, delta=.1)
        np.testing.assert_array_equal(delayed["mix"], delayed["target"] + delayed["noise"] + delayed["interferer"])

    def test_sequential_levels_are_independent_of_target_activity(self):
        del self.spec["sir_db"]
        self.spec["speaker_level_db"] = 4
        self.spec["interferer"]["start_sample"] = 2 * scene.RATE
        pcm, report = scene.render(self.spec, self.root)
        self.assertEqual(report["metrics"]["overlap"], 0)
        self.assertNotIn("sir_db", report["metrics"])
        self.assertAlmostEqual(report["metrics"]["snr_db"], 10, delta=.1)
        a, b = (pcm[k].astype(float) for k in ("target", "interferer"))
        self.assertFalse(np.any((a != 0) & (b != 0)))
        measured = 20*np.log10(scene.rms(a[scene.active(a)]) / scene.rms(b[scene.active(b)]))
        self.assertAlmostEqual(measured, 4, delta=.1)
        self.assertAlmostEqual(self.build("turns")["metrics"]["speaker_level_db"], 4, delta=.1)

    def test_speaker_level_contract(self):
        self.spec["speaker_level_db"] = 3
        with self.assertRaises(ValueError):
            scene.render(self.spec, self.root)
        del self.spec["sir_db"]
        for value in (True, "4", 61, float("nan")):
            self.spec["speaker_level_db"] = value
            with self.assertRaises(ValueError):
                scene.render(self.spec, self.root)
        self.spec["speaker_level_db"] = 0
        del self.spec["interferer"]
        with self.assertRaises(ValueError):
            scene.render(self.spec, self.root)

    def test_invalid_offsets_and_no_active_overlap(self):
        for offset in (-1, True, 1.5, 60 * scene.RATE + 1):
            self.spec["target"]["start_sample"] = offset
            with self.assertRaisesRegex(ValueError, "start_sample"):
                scene.render(self.spec, self.root)
        self.spec["target"]["start_sample"] = 2 * scene.RATE
        with self.assertRaisesRegex(ValueError, "active overlap"):
            scene.render(self.spec, self.root)

    def test_replay_calibration_and_training_input(self):
        report = self.build("one")
        self.assertEqual(report, self.build("two"))
        folder = self.root / "one"
        manifest = folder / "samples.jsonl"
        rows = read_manifest_rows([manifest], [manifest, folder / "mix.wav"])
        self.assertEqual(rows[0].speaker_id, "target")
        self.assertEqual(rows[0].environment_id, "room")
        tracks = {}
        for name in ("target", "interferer", "noise", "mix"):
            with wave.open(str(folder / (name + ".wav")), "rb") as w:
                self.assertEqual(w.getframerate(), 16000)
                tracks[name] = np.frombuffer(w.readframes(w.getnframes()), "<i2").astype(float)
        np.testing.assert_array_equal(tracks.pop("mix"), sum(tracks.values()))
        # Reconstruct active 20 ms windows from the saved quantized target.
        starts = range(0, len(tracks["target"]), 320)
        power = [np.sum(tracks["target"][i:i+320] ** 2) for i in starts]
        indices = np.concatenate([np.arange(i, min(i+320, len(tracks["target"])))
                                  for i, p in zip(starts, power) if p > max(power) / 10**3.5])
        self.assertEqual(len(indices), report["metrics"]["active_samples"])
        self.assertLess(len(indices), 9000)
        energy = {k: np.mean(v[indices]**2) for k, v in tracks.items()}
        for key, expected in (("noise", 10), ("interferer", -3)):
            self.assertAlmostEqual(10 * np.log10(energy["target"] / energy[key]), expected, delta=.01)
        self.spec["seed"] += 1
        self.assertNotEqual(self.build("three")["files"]["noise.wav"], report["files"]["noise.wav"])

    def test_unmixed_integer_delay_preserves_every_sample(self):
        for key in ("interferer", "snr_db", "sir_db"):
            del self.spec[key]
        self.spec.update(reflection=0, mic_m=[[1, 1, 1]] * 2)
        # 343 samples at 16 kHz yields exactly 343/16000 seconds of travel.
        distance = 343 * 343 / 16000
        self.spec["room_m"][0] = 10
        self.spec["target"]["position_m"] = [1 + distance, 1, 1]
        pcm, report = scene.render(self.spec, self.root)
        with wave.open(str(self.root / "target.wav"), "rb") as w:
            dry = np.frombuffer(w.readframes(w.getnframes()), "<i2")
        expected = np.zeros(report["frames"])
        expected[343:343+len(dry)] = np.rint(dry / distance)
        np.testing.assert_array_equal(pcm["mix"], expected)
        self.assertEqual(report["metrics"]["capture_gain"], 1)

    def test_rejects_substitution_and_preserves_previous_output(self):
        report = self.build("one")
        with self.assertRaises(FileExistsError):
            self.build("one")
        (self.root / "target.wav").write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "hash mismatch"):
            self.build("two")
        self.assertFalse((self.root / "two").exists())
        self.assertEqual(scene.digest((self.root / "one" / "mix.wav").read_bytes()), report["files"]["mix.wav"])

    def test_refuse_invalid_scenes_before_publication(self):
        for change in (dict(seed=None), dict(reflection=2), dict(mic_m=[[1, 1, 1], [3, 1, 1]]),
                       dict(unknown=1), dict(target=dict(self.spec["target"], sha256="0"*64))):
            with self.subTest(change=change), self.assertRaises(ValueError):
                scene.render(self.spec | change, self.root)

