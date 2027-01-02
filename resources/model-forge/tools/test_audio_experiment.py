"""End-to-end checks for speech experiment leakage, replay and policy safety."""
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import numpy as np

from audio_episode import Frame, Result, Episode
import audio_experiment as exp
from audio_scene import write_pcm, digest

try:
    import torch
except ImportError:
    torch = None
else:
    from audio_policy import acoustics, grade, traces, play, teacher, batch, imitate, improve


class Cohort(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.evidence = self.base / "rights.json"
        self.rights = dict(schema="model-forge-dataset-rights/v1", attribution="test author",
                           license="test", allowed_use=["local_model_training"])
        self.data = dict(schema="model-variant-dataset/v1", scrub=dict(license_reviewed=True), splits={},
                         rights=dict(classification="conditional", license="test",
                                     uses=["model_training"], ref=str(self.evidence)))
        self.source = self.base / "dataset.json"
        self.rows = {}
        gen = np.random.default_rng(72)
        for split in ("train", "dev"):
            rows = []
            self.rows[split] = rows
            files = []
            self.data["splits"][split] = dict(files=files)
            for n in range(8):
                name = split + str(n)
                path = self.base / (name + ".wav")
                samples = gen.normal(size=16000) * 2000
                pin = write_pcm(path, samples)
                files.append(dict(path=str(path), sha256=pin, bytes=path.stat().st_size))
                rows.append(dict(audio=str(path), speaker_id=split + str(n//4), environment_id=split,
                                 text=name, source_id=name, role="query" if n%4 == 0 else "enrollment"))
            files.append({})
        self.save()

    def save(self):
        for split, rows in self.rows.items():
            path = self.base / (split + ".jsonl")
            path.write_text("".join(map(exp.dump, rows)))
            self.data["splits"][split]["files"][-1] = dict(path=str(path), sha256=exp.sha(path),
                                                           bytes=path.stat().st_size)
        self.evidence.write_text(exp.dump(self.rights))
        self.data["rights"]["sha256"] = exp.sha(self.evidence)
        self.source.write_text(exp.dump(self.data))

    def test_identity_stems_and_withheld_query(self):
        queries, profiles, _ = exp.cohort(self.source)
        plan = dict(conditions={"dry": {}, "room": dict(reflection=.4, snr_db=12, sir_db=3),
                                "absent": dict(expected_abstain=True)}, seed=82)
        rows = list(exp.render(plan, queries, profiles, self.base))
        self.assertEqual(len(rows), 12)
        for row in rows:
            self.assertEqual(row["expected_abstain"], row["requested_speaker_id"] != row["speaker_id"])
            self.assertEqual(row["expected_abstain"], not row["reference"])
            if row["condition"] == "room":
                self.assertAlmostEqual(row["scene"]["metrics"]["sir_db"], 3., delta=.1)
                self.assertAlmostEqual(row["scene"]["metrics"]["snr_db"], 12., delta=.1)
            else:
                self.assertEqual(row["audio_sha256"], row["source_sha256"])

    def test_invalid_splits_and_roles_fail_before_render(self):
        for field in ("source_id", "speaker_id", "environment_id", "text"):
            with self.subTest(field):
                current = self.rows["dev"][0]
                original = current[field]
                current[field] = self.rows["train"][0][field]
                self.save()
                with self.assertRaises(ValueError):
                    exp.cohort(self.source)
                current[field] = original
        self.rows["train"][1]["text"] = self.rows["train"][0]["text"]
        self.save()
        with self.assertRaisesRegex(ValueError, "enrollment"):
            exp.cohort(self.source)

    def test_audio_repackaging_and_drift(self):
        row = self.rows["dev"][0]
        path = Path(row["audio"])
        a = Path(self.rows["train"][0]["audio"])
        scaled = exp.audio(a, exp.sha(a)) * 16384
        pin = write_pcm(path, scaled)
        with self.assertRaisesRegex(ValueError, "fingerprint"):
            exp.cohort(self.source)
        self.data["splits"]["dev"]["files"][0]["sha256"] = pin
        self.save()
        with self.assertRaisesRegex(ValueError, "similar"):
            exp.cohort(self.source)

    def test_review_and_evidence_are_required(self):
        self.evidence.write_text("{}")
        with self.assertRaisesRegex(ValueError, "digest"):
            exp.cohort(self.source)
        self.rights["allowed_use"] = ["evaluation"]
        self.save()
        with self.assertRaisesRegex(ValueError, "rights"):
            exp.cohort(self.source)

    def test_directional_pair_keeps_room_and_receiver_noise(self):
        queries, profiles, _ = exp.cohort(self.source)
        plan = dict(conditions={"omni": dict(reflection=.4, snr_db=12, sir_db=3),
                                "toward": dict(paired_with="omni", cardioid=[-1, 0, 0])}, seed=42)
        rows = iter(exp.render(plan, queries, profiles, self.base))
        omni, directed = next(rows), next(rows)
        self.assertEqual(omni["scene"]["spec"], directed["scene"]["spec"])
        self.assertEqual(omni["stems"]["noise"], directed["stems"]["noise"])
        self.assertNotEqual(omni["audio_sha256"], directed["audio_sha256"])

    def test_carried_receiver_and_paired_profile_share_one_capture(self):
        queries, profiles, _ = exp.cohort(self.source)
        run = dict(reflection=.3, travel_m=3., gait=dict(
            step_hz=3., mouth_amplitude_m=.05, mic_amplitude_m=.1, mic_phase_rad=2.2),
            wind=dict(velocity_mps=[-1., 0, 0], cutoff_hz=95, snr_db=-10),
            impact=dict(frequency_hz=110, decay_ms=45, snr_db=-6))
        plan = dict(conditions={"run": run, "absent": dict(paired_with="run", expected_abstain=True)}, seed=81)
        rows = list(exp.render(plan, queries, profiles, self.base))
        self.assertEqual(len(rows), 8)
        for first, control in zip(rows[::2], rows[1::2], strict=True):
            scene = first["scene"]
            self.assertEqual(scene["spec"]["mic_m"], [[2., 2., 1.4], [5., 2., 1.4]])
            self.assertGreater(scene["spec"]["room_m"][0], 5.)
            self.assertAlmostEqual(scene["speed_mps"], 3 * 16000 / (scene["frames"] - 1))
            self.assertAlmostEqual(scene["metrics"]["wind_snr_db"], -10, delta=.1)
            self.assertAlmostEqual(scene["metrics"]["impact_snr_db"], -6, delta=.1)
            for key in ("scene", "audio_path", "stems", "audio_sha256", "speaker_id", "split"):
                self.assertEqual(first[key], control[key])
            for key in ("case_id", "requested_speaker_id", "enrollment_sha256"):
                self.assertNotEqual(first[key], control[key])
            self.assertTrue(control["expected_abstain"])
            self.assertEqual((control["reference"], control["other"]), ("", first["reference"]))

    def test_invalid_distance_or_mismatched_controls(self):
        queries, profiles, _ = exp.cohort(self.source)
        bad = [{"x": dict(reflection=.2, travel_m=3)}]
        for distance in (-1, 93, float("nan"), "2", True):
            bad.append({"x": dict(reflection=.2, travel_m=distance, gait={})})
        absent = dict(paired_with="x", expected_abstain=True)
        bad.extend([{"a": absent}, {"a": absent, "x": dict(sir_db=0, reflection=.2)},
                    {"a": absent, "x": dict(expected_abstain=True)},
                    {"a": absent, "x": {}, "b": absent},
                    {"a": dict(absent, snr_db=5), "x": {}}])
        for index, conditions in enumerate(bad):
            with self.subTest(conditions=conditions), self.assertRaises(ValueError):
                list(exp.render(dict(conditions=conditions, seed=index), queries, profiles, self.base))

    def test_reuse_observations_without_sharing_speaker_decisions(self):
        queries, profiles, _ = exp.cohort(self.source)
        plan = dict(conditions={"dry": {}, "absent": dict(paired_with="dry", expected_abstain=True)}, seed=81)
        rows = list(exp.render(plan, {"train": queries["train"]}, profiles, self.base))
        model = Mock()
        model.recognize.return_value = SimpleNamespace(text="Test", logprobs=[-.2])
        onnx = Mock()
        onnx.load_model.return_value.with_timestamps.return_value = model
        # All four requests have equal duration. Only the two requests within each
        # pair can share measurements. Each must compare against its own profile.
        train = {k: v for k, v in profiles.items() if k.startswith("train")}
        e, f = np.eye(2)
        embed = Mock(side_effect=[e, e, e, f, f, f, e, e, f, f])
        profile = dict(prefix_ms=1000, verification_floor=.4)
        with patch.dict("sys.modules", {"onnx_asr": onnx, "onnxruntime": Mock()}), \
                patch.object(exp, "wespeaker", return_value=embed):
            results = list(exp.measure(("asr", "model"), profile, train, rows, self.base, {}))
        self.assertEqual(model.recognize.call_count, 4)
        self.assertEqual([r["frames"][0]["fast"]["verified"] for r in results], [True, False, True, False])
        self.assertEqual([r["stronger"]["verified"] for r in results], [True, False, True, False])

    @unittest.skipIf(torch is None, "requires PyTorch training runtime")
    def test_profile_threshold_does_not_learn_from_development_errors(self):
        queries, profiles, _ = exp.cohort(self.source)
        plan = dict(conditions={"dry": {}, "absent": dict(paired_with="dry", expected_abstain=True)}, seed=81)
        rows = list(exp.render(plan, queries, profiles, self.base))
        records = []
        for row in rows:
            pcm = exp.audio(self.base / row["audio_path"], row["audio_sha256"])
            negative = .5 if row["split"] == "train" else .8
            result = dict(text=row["reference"] or row["other"], cost_ms=50, confidence=.85,
                          verified=True, score=negative if row["expected_abstain"] else .9)
            frame = dict(samples=len(pcm), pcm_sha256=digest(pcm.tobytes()), fast=result)
            records.append(dict(case_id=row["case_id"], audio_sha256=row["audio_sha256"],
                                frames=[frame], stronger=result))
        exp.write_rows(self.base / "episodes.jsonl", rows)
        exp.write_rows(self.base / "traces.jsonl", records)
        profile = dict(prefix_ms=1000, verification_floor=.4, budget_ms=300, preview_holdback=0)
        report, _ = exp.calibrated_release(self.base, profile)
        self.assertEqual(report["floors"], {"fast": .7, "strong": None})
        self.assertEqual(report["absent_releases"], 2)
        replay, _ = exp.calibrated_release(self.base, profile, frozen={"fast": .85, "strong": None})
        self.assertEqual(replay["absent_releases"], 0)
        self.assertEqual(replay["exact"], 2)

    def test_trace_and_plan_tampering_fail_closed(self):
        plan = dict(schema="example")
        (self.base / "plan.json").write_text(exp.dump(plan))
        saved = dict(plan_sha256=exp.fingerprint(plan))
        for name in ("episodes", "traces"):
            path = self.base / f"{name}.jsonl"
            path.write_bytes(b"{}\n")
            saved[name + "_sha256"] = exp.sha(path)
        (self.base / "measurements.json").write_text(exp.dump(saved))
        self.assertEqual(exp.checked_capture(self.base), saved)
        path.write_bytes(b"")
        with self.assertRaisesRegex(ValueError, "traces"):
            exp.checked_capture(self.base)
        path.write_bytes(b"{}\n")
        (self.base / "plan.json").write_text("{}")
        with self.assertRaisesRegex(ValueError, "plan"):
            exp.checked_capture(self.base)

    @unittest.skipIf(torch is None, "requires PyTorch training runtime")
    def test_replay_cannot_change_prefix_or_omit_release(self):
        row = self.rows["train"][0]
        audio = Path(row["audio"])
        row.update(audio_path=str(audio), audio_sha256=exp.sha(audio), case_id="x", split="train")
        pcm = exp.audio(audio, row["audio_sha256"])
        result = dict(text="Hi", cost_ms=2, score=.8, verified=True, confidence=.9)
        record = dict(case_id="x", audio_sha256=row["audio_sha256"], stronger=result,
                      frames=[dict(samples=n, pcm_sha256=digest(pcm[:n].tobytes()), fast=result)
                              for n in (8000, 16000)])

        def load():
            return traces([row], [record], self.base, dict(prefix_ms=500))
        self.assertEqual(len(load()["train"]), 1)
        record["frames"][0]["pcm_sha256"] = record["frames"][-1]["pcm_sha256"]
        with self.assertRaisesRegex(ValueError, "prefix"):
            load()
        record["frames"] = []
        with self.assertRaises(ValueError):
            load()


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class Decisions(unittest.TestCase):
    def setUp(self):
        self.label = dict(case_id="one", condition="overlap", reference="Do not go", other="Send it now")
        self.budget = dict(budget_ms=300, preview_holdback=0)
        self.wrong = Result("Send it now", 110, .7, True, .6)
        self.final = Result("Do not go", 125, .8, True, .85)
        self.trace = ([Frame(800, self.wrong), Frame(1700, self.wrong)], self.final)

    def test_flagged_preview_cannot_be_saved_by_correct_final(self):
        env = Episode(**self.budget)
        env.reset(*self.trace)
        for action in ("fast", "preview", "wait", "strong", "finalize"):
            env.step(action)
        record = grade(env.outcome, self.label)
        self.assertTrue(record["exact"])
        self.assertIn("rival_span", record["flags"])
        self.assertIn("absent_release", grade(env.outcome, dict(self.label, reference=""))["flags"])

    def test_reject_silence_and_timeout(self):
        env = Episode(105)
        env.reset(*self.trace)
        env.step("wait")
        env.step("fast")
        self.assertIn("timeout", grade(env.outcome, self.label)["flags"])
        env.reset(*self.trace)
        env.step("wait")
        env.step("abstain")
        self.assertEqual(env.outcome.compute_ms, 0)
        self.assertEqual(grade(env.outcome, self.label)["edits"], 3)
        self.assertGreater(grade(env.outcome, dict(self.label, reference=""))["reward"], 0)

    def test_acoustic_measurements_use_the_captured_prefix(self):
        t = np.arange(16000) / 16000
        rumble = np.sin(2*np.pi*80*t)
        tone = np.sin(2*np.pi*500*t)
        self.assertGreater(acoustics(rumble)[0], .99)
        self.assertLess(acoustics(tone)[0], .01)
        self.assertEqual(acoustics(np.r_[tone, np.zeros(3200)])[1], 200)
        env = Episode(**self.budget)
        first = Frame(1000, self.final, *acoustics(rumble))
        obs = env.reset([first, Frame(2000, self.final, *acoustics(tone))], self.final)
        self.assertEqual(obs.low_band_fraction, first.low_band_fraction)
        self.assertLess(env.step("wait").low_band_fraction, .01)
        with self.assertRaisesRegex(ValueError, "confidence"):
            Result("unsafe", 30, .9, True, float("nan"))

    def test_controller_only_sees_observations_and_obeys_budget(self):
        torch.set_num_threads(1)
        absent = Result("", 130, .2, False, 0.)
        cases = [(self.trace, self.label), (([Frame(800, absent)], absent), dict(self.label, reference=""))]
        demos = batch([teacher(trace, label, self.budget) for trace, label in cases])
        controller = imitate(demos, 11)
        before = controller.actor.weight.detach().clone()
        improve(controller, cases, self.budget)
        self.assertFalse(torch.equal(before, controller.actor.weight))
        rows, _ = play(cases, self.budget, controller)
        swapped, _ = play([(trace, cases[1-i][1]) for i, (trace, _) in enumerate(cases)], self.budget, controller)
        for a, b in zip(rows, swapped):
            self.assertEqual(a["actions"], b["actions"])
            self.assertLessEqual(a["compute_ms"], self.budget["budget_ms"])
            self.assertNotIn("cancel", a["actions"])


if __name__ == "__main__":
    unittest.main()
