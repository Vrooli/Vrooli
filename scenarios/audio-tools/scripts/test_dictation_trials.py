"""Exercise real comparison, batch ingestion, checkpointing and control decisions."""
import base64
import io
import json
import math
import sqlite3
import struct
import subprocess
import tempfile
import unittest
import wave
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import audio_tools_improve as improve
import dictation_trials as trials


def clip(n):
    stream = io.BytesIO()
    with wave.open(stream, "wb") as wav:
        wav.setparams((1, 2, 16000, 0, "NONE", ""))
        wav.writeframes(b"".join(struct.pack("<h", round(8000 * math.sin(math.tau * (220 + n) * j / 16000)))
                                 for j in range(12000)))
    return stream.getvalue()


def response(_binary, case, path, args, timeout):
    sequence = int(case["case_key"][-1])
    raw = {"provider_id": "whisper-stt", "provider_tier": "PROVIDER_TIER_LOCAL",
           "model_id": args.engine, "text": "Meet me tomorrow.", "latency_ms": 55 + sequence,
           "policy_details": {"managed_whisper_generation": "gen", "managed_whisper_sequence": str(sequence),
                              "managed_whisper_runtime_sha256": "a" * 64, "managed_whisper_mode": "vulkan",
                              "managed_whisper_selected_model_sha256": "b" * 64,
                              "evidence_platform": "linux/amd64", "evidence_condition": "gpu"}}
    return {"events": [{"event": raw}], "total_ms": 100, "exit_code": 0, "timed_out": False}


class ExperimentTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        build = tempfile.TemporaryDirectory()
        cls.addClassCleanup(build.cleanup)
        cls.binary = Path(build.name) / "evidence"
        subprocess.run(["go", "build", "-buildvcs=false", "-o", cls.binary, "./cmd/evidence"],
                       cwd=trials.HERE.parent / "api", check=True)

    def test_policy_score_drift_detects_offsetting_errors_and_rejects_false_inserts(self):
        path = self.base / "reward.jsonl"
        rows = [dict(case_id="a", edits=0, words=2), dict(case_id="b", edits=2, words=2)]
        path.write_text("".join(json.dumps(row) + "\n" for row in rows))
        result = dict(positive=2, exact=1, edits=2, words=4, disposition="keep", flagged=0,
                      missed=0, absent_releases=0, failed_conditions=[], mean_ms=7)
        values = dict(positive=2, normalized_exact=1, edits=2, words=4, false_insertions=1,
                      paired_cases=[dict(case_key="a", errors=2, words=2, no_target=False),
                                    dict(case_key="b", errors=0, words=2, no_target=False)])
        decision = trials.policy_decision(dict(records=path, result=result), [values])
        self.assertEqual(decision["decision"], "reject")
        self.assertEqual(decision["score_difference_cases"], ["a", "b"])
        self.assertEqual(decision["audio_tools"]["edits"], decision["forge_reward"]["edits"])

    def test_mixed_scene_keeps_distinct_enrollment_targets_in_one_split(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "episodes.jsonl"
            audio = path.with_name("mixed.wav")
            audio.write_bytes(clip(0))
            rows = [dict(source_id="source", speaker_id="left", requested_speaker_id=target,
                         split="dev", expected_abstain=not text, reference=text,
                         case_id=target, condition="overlap", audio_path=audio.name,
                         audio_sha256=improve.sha256_file(audio))
                    for target, text in [("left", "one"), ("right", "two"), ("missing", "")]]
            path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            cases = trials.cohort(path, "dev")["cases"]
            self.assertEqual(len({c["source_id"] for c in cases}), 3)
            with path.open("a") as stream:
                stream.write(json.dumps(dict(rows[0], speaker_id="right", split="train")))
            with self.assertRaisesRegex(ValueError, "speaker_id leaked"):
                trials.cohort(path, "dev")

    def test_spatial_pair_pins_both_masks_and_the_selected_policy(self):
        with tempfile.TemporaryDirectory() as root:
            report = {"plan_sha256": "a" * 64, "spatial_sha256": "b" * 64, "masks": {}}
            path = Path(root) / "report.json"
            for precision in ("int8", "float32"):
                weights = path.with_name(precision + ".bin")
                weights.write_bytes(precision.encode())
                report["masks"][precision] = dict(file=weights.name, bytes=weights.stat().st_size,
                                                   sha256=improve.sha256_file(weights))
            pinned = []
            recipe = trials.policy_recipe(path, report, "one", None, pinned)
            self.assertEqual(len(pinned), 2)
            self.assertNotEqual(recipe, trials.policy_recipe(path, report, "two", None, []))
            weights.write_bytes(b"0" * weights.stat().st_size)
            with self.assertRaisesRegex(ValueError, "spatial mask changed"):
                trials.policy_recipe(path, report, "one", None, [])

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = self.base / "trial"
        self.cases = []
        for n in range(1, 5):
            audio = self.base / f"file{n}.wav"
            audio.write_bytes(clip(n))
            self.cases.append(dict(case_key=f"clip{n}", reference="Meet me tomorrow.", condition="room",
                                   audio_path=audio.name, audio_sha256=improve.sha256_file(audio)))
        self.plan = dict(schema="audio-tools.experiment/v1", cohort="cases.json", tier="tier.json",
                         fixtures=str(trials.HERE / "testdata/writing-controls.json"), baseline="small",
                         decoders={"shared": {"model": "whisper-small"}},
                         routes={"small": dict(id="baseline-v1", decoder="shared"),
                                 "clean": dict(id="clean-v1", decoder="shared", transforms=["cleanup"])})
        improve.write_json(self.base / "tier.json", {"id": "tests", "items": [{"id": "one"}]})
        self.recognizer = self.enterContext(patch.object(trials, "run_unary", side_effect=response))
        self.cli = self.base / "audio-tools"
        self.cli.write_bytes(b"cli-v1")
        self.cli.chmod(0o700)
        self.enterContext(patch.object(trials.shutil, "which", return_value=str(self.cli)))
        self.enterContext(patch.object(trials.Path, "home", return_value=self.base))

    def execute(self, *options):
        improve.write_json(self.base / "plan.json", self.plan)
        improve.write_json(self.base / "cases.json", {"cases": self.cases})
        args = improve.build_parser().parse_args(["run", "--plan", str(self.base / "plan.json"), "--out-dir",
                                                 str(self.root), "--evidence-bin", str(self.binary), *options])
        return trials.execute(args)

    def test_resume_one_capture_per_clip_and_replay_every_arm_through_real_store(self):
        self.assertEqual(self.execute("--budget-seconds", "0")["completed"], 0)
        first = self.execute("--max-captures", "1")
        self.assertEqual((first["state"], first["completed"], first["next_capture"]), ("paused", 1, ["shared", "clip2"]))
        done = self.execute()
        self.assertEqual(done["state"], "complete")
        self.assertEqual((done["completed"], done["trials"], done["promoted"]), (4, 8, False))
        self.assertEqual(done["conditions"]["room"]["small"]["p95_latency_ms"], 59)
        self.assertEqual(done["decisions"]["clean"]["accepted"], 4)
        self.assertEqual(self.execute(), done)
        con = sqlite3.connect(self.root / "evidence.db")
        self.addCleanup(con.close)
        rows = con.execute("select condition,metadata_json from evidence_takes").fetchall()
        self.assertEqual(len(rows), 8)
        self.assertEqual({row[0] for row in rows}, {"gpu"})
        self.assertCountEqual([json.loads(row[1])["phase"] for row in rows], ["cold"] * 2 + ["warm"] * 6)
        self.assertFalse(self.recognizer.call_args.args[3].unidentified_speakers)
        self.plan["cohort"] = "trial/captures/shared/cases.json"
        self.plan["decoders"]["shared"]["captures"] = "trial/captures/shared"
        self.root = self.base / "replay"
        self.assertEqual(self.execute()["decisions"]["small"]["accepted"], 4)
        self.assertEqual(self.recognizer.call_count, 4)
        (self.root / "comparison.json").write_text("{}")
        stale = trials.status(self.root)
        self.assertEqual((stale["state"], stale["decisions"]), ("stale", {}))

    def test_upgrade_during_live_run_cannot_switch_cli_or_invalidate_completed_work(self):
        observed = []

        def upgrade(binary, *args):
            observed.append(Path(binary).read_bytes())
            self.cli.write_bytes(b"cli-v2")
            return response(binary, *args)

        self.recognizer.side_effect = upgrade
        done = self.execute()
        self.assertEqual(observed, [b"cli-v1"] * 4)
        self.assertEqual(trials.status(self.root), done)
        self.assertFalse(Path(self.recognizer.call_args.args[0]).exists())
        archived = self.root / "source/audio-tools"
        self.assertFalse(archived.stat().st_mode & 0o111)
        archived.write_bytes(b"different")
        self.assertEqual(trials.status(self.root)["state"], "stale")

    def test_catalog_changes_do_not_invalidate_frozen_trials_or_mix_versions(self):
        catalog = self.base / trials.CATALOG.name
        original = trials.CATALOG.read_bytes()
        catalog.write_bytes(original)
        with patch.object(trials, "CATALOG", catalog):
            paused = self.execute("--max-captures", "1")
            catalog.write_bytes(original + b"\n")
            self.assertEqual(trials.status(self.root), paused)
            with self.assertRaisesRegex(ValueError, "changed since pause"):
                self.execute()
            self.assertEqual(self.recognizer.call_count, 1)
            catalog.write_bytes(original)
            done = self.execute()
            catalog.unlink()
            self.assertEqual(trials.status(self.root), done)
            snapshot = self.root / "source" / catalog.name
            self.assertEqual(snapshot.read_bytes(), original)
            snapshot.write_bytes(b"{}")
            self.assertEqual(trials.status(self.root)["state"], "stale")

    def test_resuming_requires_the_original_trusted_cli_and_new_runs_do_not_mix_versions(self):
        paused = self.execute("--max-captures", "1")
        self.cli.write_bytes(b"cli-v2")
        self.assertEqual(trials.status(self.root), paused)
        with self.assertRaisesRegex(ValueError, "changed since pause"):
            self.execute()
        self.assertEqual(self.recognizer.call_count, 1)
        previous = self.root
        self.root = self.base / "new"
        self.assertEqual(self.execute("--reuse-captures-from", str(previous))["reused"], 0)
        self.assertEqual(self.recognizer.call_count, 5)
        self.root = previous
        self.cli.write_bytes(b"cli-v1")
        self.assertEqual(self.execute()["completed"], 4)
        self.assertEqual(self.recognizer.call_count, 8)

    def test_archive_preserves_unknown_placement_without_masking_device_changes(self):
        self.plan["decoders"]["shared"]["captures"] = "archive"
        for index, case in enumerate(self.cases):
            raw = response(None, case, None, SimpleNamespace(engine="whisper-small"), 0)["events"][0]["event"]
            if index == 0:
                del raw["policy_details"]["evidence_condition"]
            path = self.base / "archive" / (case["case_key"] + ".stt.json")
            improve.write_json(path, raw)
            case["raw_stt_sha256"] = improve.sha256_file(path)
        done = self.execute("--max-captures", "0")
        self.assertEqual((done["trials"], done["timing"]), (8, "not_comparable"))
        rows = [json.loads(line) for line in (self.root / "producers.jsonl").read_text().splitlines()]
        self.assertEqual({(r["platform"], r["condition"]) for r in rows}, {("unobserved", "unobserved")})
        self.assertCountEqual([r["metadata"]["observed_device"] for r in rows], ["unobserved"] * 2 + ["gpu"] * 6)
        self.root = self.base / "conflict"
        raw["policy_details"]["evidence_condition"] = "cpu"
        improve.write_json(path, raw)
        self.cases[-1]["raw_stt_sha256"] = improve.sha256_file(path)
        with self.assertRaisesRegex(ValueError, "platform or device changed"):
            self.execute("--max-captures", "0")
        self.recognizer.assert_not_called()

    def test_voicing_retry_uses_pinned_drafts_and_preserves_abstentions(self):
        folder = self.base / "archive"
        raw_texts = ["See the office.", "Meet me tomorrow.", "Thanks for watching.", "Meet me tomorrow."]
        for i, (case, text) in enumerate(zip(self.cases, raw_texts, strict=True)):
            raw = response(None, case, None, SimpleNamespace(engine="whisper-small"), 0)["events"][0]["event"]
            raw.update(text=text, filtered=i == 1, audio_sha256=case["audio_sha256"])
            path = folder / (case["case_key"] + ".stt.json")
            improve.write_json(path, raw)
            case["raw_stt_sha256"] = improve.sha256_file(path)
            if i in (1, 2):
                case.update(no_target=True, reference="")
        observations = self.base / "observations.jsonl"
        observations.write_text("".join(json.dumps({"sha": self.cases[i]["audio_sha256"], "text": text}) + "\n"
                                        for i, text in [(0, "Meet me tomorrow."), (3, "Thanks for watching.")]))
        retry = dict(model="second", threshold=1, files={observations.name: improve.sha256_file(observations)})
        self.plan["decoders"]["shared"]["captures"] = folder.name
        self.plan["routes"].pop("clean")
        for route, threshold in [("retry", 1), ("conservative", .01)]:
            self.plan["routes"][route] = dict(id=route+"-v1", decoder="shared",
                                               voicing_retry=dict(retry, threshold=threshold))
        done = self.execute("--max-captures", "0")
        self.recognizer.assert_not_called()
        self.assertEqual((done["completed"], done["trials"], done["timing"]), (4, 12, "not_comparable"))
        self.assertEqual(done["decisions"]["retry"], dict(decision="diagnostic_only", scope="voicing_replay",
                                                         requested=2, switched=1, false_insertions=0))
        self.assertEqual(done["decisions"]["conservative"]["requested"], 0)
        scores = done["conditions"]["room"]
        self.assertEqual([scores[k]["normalized_exact"] for k in ("small", "retry", "conservative")], [1, 2, 1])
        records = [json.loads(line) for line in (self.root / "producers.jsonl").read_text().splitlines()]
        self.assertTrue(all("latency_ms" not in r and r["metadata"]["origin"] == "archive" for r in records))
        self.assertTrue(all(r["hypothesis_text"] == "" for r in records if r["no_target"]))
        self.assertEqual(len({r["fingerprint"] for r in records}), 3)
        observations.write_text("")
        self.assertEqual(trials.status(self.root)["state"], "stale")
        self.root = self.base / "changed"
        with self.assertRaisesRegex(ValueError, "changed secondary observations"):
            self.execute()

    def test_voicing_replay_never_starts_a_decoder_or_mutates_the_baseline(self):
        recipe = dict(model="other", threshold=.45, files={})
        self.plan["routes"]["clean"] = dict(id="retry", decoder="shared", voicing_retry=recipe)
        with self.assertRaisesRegex(ValueError, "archived decoder"):
            self.execute()
        self.plan["decoders"]["shared"]["captures"] = "archive"
        self.plan["routes"]["small"]["voicing_retry"] = recipe
        with self.assertRaisesRegex(ValueError, "unchanged baseline"):
            self.execute()
        self.recognizer.assert_not_called()

    def test_audio_change_and_tampered_checkpoint_are_rejected(self):
        self.execute("--max-captures", "1")
        target = self.root / "captures/shared/clip1.stt.json"
        target.write_text("{}")
        with self.assertRaisesRegex(ValueError, "checkpoint"):
            self.execute()
        (self.base / "file3.wav").write_bytes(clip(9))
        with self.assertRaisesRegex(ValueError, "audio digest"):
            self.execute()

    def test_no_silent_failure_or_automatic_repeated_work(self):
        self.recognizer.side_effect = None
        self.recognizer.return_value = {"exit_code": 0, "timed_out": False, "events": [], "total_ms": 50, "stderr_tail": ""}
        self.assertEqual(self.execute()["reason"], "capture_failed")
        self.assertEqual(self.execute()["reason"], "retry_requires_flag")
        self.recognizer.side_effect = response
        self.assertEqual(self.execute("--retry-failed")["failed_attempts"], 1)
        self.assertEqual(self.recognizer.call_count, 5)

    def test_interruption_is_visible_and_worker_drift_cannot_be_pooled(self):
        self.execute("--max-captures", "1")

        def changed(*args):
            row = response(*args)
            row["events"][0]["event"]["policy_details"]["managed_whisper_runtime_sha256"] = "e" * 64
            return row

        self.recognizer.side_effect = changed
        with self.assertRaisesRegex(ValueError, "identity changed"):
            self.execute()
        self.assertEqual(trials.status(self.root)["state"], "interrupted")

    def test_silence_precedes_inference_and_seeded_replay_only_charges_for_missing_clips(self):
        self.cases[-1].update(no_target=True, reference="", condition="silence")
        self.execute("--max-captures", "3")
        seed = self.root
        self.root = self.base / "seeded"

        def filtered(*args):
            row = response(*args)
            row["events"][0]["event"].update(filtered=True, text="", policy_details={"raw_transcript_length": "0"})
            return row

        self.recognizer.side_effect = filtered
        result = self.execute("--reuse-captures-from", str(seed))
        self.assertEqual((result["reused"], result["completed"], self.recognizer.call_count), (3, 4, 4))
        self.assertEqual(result["timing"], "not_comparable")
        self.assertEqual(result["decisions"]["small"]["false_insertions"], 0)
        self.assertEqual(result["decisions"]["small"]["decision"], "diagnostic_only")

    def test_transient_error_retries_once_and_is_counted(self):
        failure = {"exit_code": 1, "timed_out": False, "events": [], "total_ms": 22, "stderr_tail": "unavailable"}
        self.recognizer.side_effect = [failure, failure]
        with patch.object(trials.time, "sleep"):
            result = self.execute()
        self.assertEqual((result["state"], result["reason"], result["failed_attempts"]), ("incomplete", "unavailable", 2))
        self.assertEqual(self.execute()["reason"], "retry_requires_flag")
        self.assertEqual(self.recognizer.call_count, 2)

    def test_isolated_generation_never_partially_spends_an_insufficient_budget(self):
        self.plan["decoders"]["shared"]["isolated_cpu"] = True
        controls = dict(scope="software_regression", cases=[dict(c, source_kind="first_party_control") for c in self.cases])
        improve.write_json(self.base / "controls.json", controls)
        self.plan["cohort"] = "controls.json"
        self.assertEqual(self.execute("--max-captures", "3")["reason"], "whole_generation_budget")
        self.recognizer.assert_not_called()

    def test_absent_speaker_is_a_hard_failure_even_with_all_positives_exact(self):
        self.cases[0].update(no_target=True, reference="", condition="absent")
        result = self.execute()["decisions"]["small"]
        self.assertEqual((result["decision"], result["false_insertions"]), ("reject", 1))

    def test_cannot_spend_on_remote_models_or_bypass_personal_speaker_identity(self):
        self.plan["unidentified_speakers"] = True
        with self.assertRaisesRegex(ValueError, "speaker verification"):
            self.execute()
        del self.plan["unidentified_speakers"]
        self.plan["decoders"]["shared"]["model"] = "openai-whisper"
        with self.assertRaisesRegex(ValueError, "local STT"):
            self.execute()
        self.recognizer.assert_not_called()

    def test_studio_digest_and_split_leakage(self):
        case = self.cases[0]
        path = self.base / "studio.json"
        record = dict(case, tags=["fixture"], audio_wav_base64=base64.b64encode(clip(1)).decode())
        improve.write_json(path, dict(schema="audio-tools.local-corpus/v1", cases=[record]))
        result = trials.import_corpus(path, self.root)
        self.assertEqual(trials.cohort(Path(result["cohort"]), None)["cases"][0]["reference"], case["reference"])
        episodes = self.base / "episodes.jsonl"
        rows = [dict(c, speaker_id="same", source_id=c["case_key"], case_id=c["case_key"], expected_abstain=False,
                     split=name) for c, name in zip(self.cases, ["train", "dev"])]
        episodes.write_text("".join(json.dumps(row) + "\n" for row in rows))
        with self.assertRaisesRegex(ValueError, "speaker_id leaked"):
            trials.cohort(episodes, "dev")
        record["audio_sha256"] = "0" * 64
        improve.write_json(path, dict(schema="audio-tools.local-corpus/v1", cases=[record]))
        with self.assertRaisesRegex(ValueError, "audio hash"):
            trials.import_corpus(path, self.base / "corrupt")
