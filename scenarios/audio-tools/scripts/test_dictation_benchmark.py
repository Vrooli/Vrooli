import hashlib
import json
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from unittest.mock import Mock, patch

import dictation_benchmark as bench


class AlignmentTests(unittest.TestCase):
    def test_speech_cannot_disappear_during_normalization(self):
        for ref, pred in [("送信しないで", ""), ("لا ترسلها", ""), ("تأجيل 16", "حذف 16"),
                          ("Oui", "Oui, いいえ"), ("كتاب", "كُتاب")]:
            with self.subTest(ref=ref, pred=pred):
                row = bench.score_observation({"reference": ref}, {"text": pred}, pred, [], {})
                self.assertGreater(row["ref_words"], 0)
                self.assertGreater(row["wer"], 0)
                self.assertFalse(row["zero_edit"])
        self.assertEqual(bench.normalize_tokens("ＡＢＣ ’Don’t’ café，١٢。"), ["abc", "don't", "café", "١٢"])
        self.assertEqual(bench.normalize_tokens("e\u0301lan"), ["élan"])

    def test_unscorable_speech_and_invalid_required_phrases(self):
        for case in [dict(reference="…"), dict(reference="now", required="later"),
                     dict(reference="go", required=True), dict(reference="no", required="!"),
                     dict(reference="", no_target=True, required="stop")]:
            with self.subTest(case=case), self.assertRaises(ValueError):
                bench.score_observation(case, {"text": "go"}, "go", [], {})

    def test_repeated_word_is_one_substitution(self):
        _, wer, counts, matched = bench.align("go go go".split(), "go no go".split())
        self.assertEqual(counts, dict(substitutions=1, deletions=0, insertions=0))
        self.assertEqual(wer, 1 / 3)
        self.assertEqual(matched, {0, 2})

    def test_unequal_replacement_separates_insertions(self):
        _, _, counts, _ = bench.align(["blue"], ["bright", "red"])
        self.assertEqual(counts, dict(substitutions=1, deletions=0, insertions=1))

    def terms(self, source, result, glossary, variants=None):
        ref, pred = source.split(), result.split()
        ops, _, _, matched = bench.align(ref, pred)
        return bench.score_terms(ref, pred, ops, matched, glossary, variants or {})

    def test_repeated_term_and_wrong_variant(self):
        row = self.terms("nova and nova", "nova and no va", ["nova"], {"nova": ["no va"]})
        self.assertEqual([d["status"] for d in row["term_details"]], ["correct", "wrong_swap"])

    def test_phrase_requires_contiguous_match(self):
        row = self.terms("new york", "new old york", ["new york"])
        self.assertEqual(row["term_missed"], 1)

    def test_longest_phrase_owns_nested_terms_on_both_sides(self):
        row = self.terms("new york", "new york", ["new york", "york"])
        self.assertEqual(row["term_correct"], 1)
        self.assertEqual(row["term_inserted_unexpected"], 0)

    def test_adjacent_substitutions_do_not_share_wrong_swap(self):
        row = self.terms("alpha beta", "delta other", ["alpha", "beta", "delta"])
        self.assertEqual(row["term_wrong_swaps"], 1)
        self.assertEqual(row["term_missed"], 1)


class ReplayTests(unittest.TestCase):
    def setUp(self):
        self.manifest = {"sets": [{"id": "set", "cases": [{"id": "one", "reference": "go go go"}]}]}
        self.archive = {
            "schema": "audio-tools.dictation-benchmark-result/v1",
            "manifest_sha256": "pin",
            "overall": {"cases": 1},
            "cases": [{"id": "one", "set_id": "set", "edited_text": "go go go",
                       "tts": {"text": "go no go", "exit_code": 0, "timed_out": False,
                               "first_text_ms": 10, "first_partial_ms": None, "total_ms": 20}}],
        }

    def replay(self):
        return bench.rescore(self.manifest, "pin", json.dumps(self.archive).encode())

    def test_raw_and_edited_scores_are_separate(self):
        result = self.replay()
        self.assertEqual(result["overall"]["corpus_wer"], 0)
        self.assertEqual(result["cases"][0]["wer_raw_before_second_pass"], 0.3333)
        self.assertEqual(result["overall"]["speaker_policy_unknown_cases"], 1)
        self.assertNotIn("tts", result["cases"][0])

    def test_missing_required_words_veto_even_a_perfect_postedit(self):
        case = self.manifest["sets"][0]["cases"][0]
        record = self.archive["cases"][0]
        case.update(reference="Do not approve the order.", required="do not approve")
        record["tts"]["text"] = "Approve the order."
        record["edited_text"] = case["reference"]
        report = self.replay()["overall"]
        self.assertEqual(report["zero_edit_rate"], 1)
        self.assertFalse(report["meets_lane_bar"])
        self.assertEqual(report["required_phrase_misses"], 0)
        self.assertEqual(report["required_phrase_misses_raw"], 1)
        record["tts"]["text"] = "Do NOT approve the order!"
        self.assertTrue(self.replay()["overall"]["meets_lane_bar"])

    def test_required_phrase_must_survive_the_edit_contiguously_and_in_full(self):
        case = self.manifest["sets"][0]["cases"][0]
        case.update(reference="Hold off. Hold off.", required="hold off")
        record = self.archive["cases"][0]
        record["tts"]["text"] = case["reference"]
        self.manifest["lane_bar_zero_edit_rate"] = 0
        for edited in ("Hold off.", "Hold off. Hold it off.", "Hold off. Hold office."):
            with self.subTest(edited=edited):
                record["edited_text"] = edited
                result = self.replay()
                self.assertEqual(result["overall"]["required_phrase_misses"], 1)
                self.assertFalse(result["overall"]["meets_lane_bar"])

    def test_refuses_mismatched_reference(self):
        self.archive["manifest_sha256"] = "different"
        with self.assertRaisesRegex(ValueError, "hashes"):
            self.replay()

    def test_refuses_duplicate_case(self):
        self.archive["cases"] *= 2
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.replay()

    def test_missing_separation_proof_fails_rescore_even_with_perfect_text(self):
        self.archive["segment_separation_requested"] = True
        capture = self.archive["cases"][0]["tts"]
        with self.assertRaisesRegex(ValueError, "missing segment separation request"):
            self.replay()
        capture.update(segment_separation_requested=True, stream_complete=True)
        self.assertEqual(self.replay()["overall"]["errors"], 1)
        capture["segment_separation_acknowledged"] = True
        self.assertEqual(self.replay()["overall"]["errors"], 0)

class StreamingTests(unittest.TestCase):
    def invoke(self, script, timeout=3, unary=False, separate=False):
        # A private executable exercises real pipe and process lifetimes.
        with TemporaryDirectory() as tmp:
            cli = Path(tmp) / "audio-tools"
            cli.write_text(f"#!{sys.executable}\nimport json, sys, time\n" + script)
            cli.chmod(0o700)
            args = SimpleNamespace(engine="whisper-local" if separate else "", initial_prompt="",
                                   chunk_bytes="", realtime=False, segment_separation=separate)
            runner = bench.run_unary if unary else bench.run_stream
            return runner(str(cli), {}, Path(tmp) / "sample.wav", args, timeout)

    def test_separation_needs_positive_admission_before_any_segments(self):
        accepted = {"session_status": {"state": "accepted", "segment_separation": True}}
        for prefix in ([], [{"session_status": {"state": "accepted"}}],
                       [{"session_status": {"state": "accepted", "segment_separation": "true"}}],
                       [{"session_status": {"state": "rejected", "segment_separation": True}}],
                       [{"segment": {"text": "early"}}, accepted], [accepted]):
            with self.subTest(prefix=prefix):
                events = [*prefix, {"done": {"terminal_reason": "completed"}}]
                run = self.invoke(f"for event in {events!r}: print(json.dumps(event))", separate=True)
                self.assertIn("--segment-separation", run["command"])
                capture = {k: run[k] for k in bench.OBSERVATION_FIELDS if k in run}
                self.assertTrue(capture["segment_separation_requested"])
                ok = prefix == [accepted]
                self.assertIs(capture["segment_separation_acknowledged"], ok)
                self.assertIs(capture["stream_complete"], ok)
                control = bench.score_observation(dict(reference="", no_target=True), capture, "", [], {})
                report = bench.aggregate([dict(tts=capture, **control)], [], {}, 0.7, 1000)
                self.assertEqual(report["segment_separation_requested"], 1)
                self.assertEqual(report["segment_separation_acknowledged"], int(ok))
                self.assertEqual(report["no_target_abstentions"], int(ok))
                self.assertEqual(report["errors"], int(not ok))

    def test_separation_rejects_unary_or_implicit_engine_before_capture(self):
        for extra in ([], ["--engine", "another"], ["--route", "unary", "--engine", "whisper-local"]):
            argv = ["benchmark", "--manifest", "unused", "--segment-separation", *extra]
            with patch.object(sys, "argv", argv), patch.object(sys, "stderr"):
                with self.assertRaises(SystemExit) as rejected:
                    bench.main()
                self.assertEqual(rejected.exception.code, 2)

    def test_silent_after_admission_cannot_block_or_lose_the_first_event(self):
        record = self.invoke("""
print(json.dumps({"session_status":{"state":"accepted"}}), flush=True)
sys.stdout.write('{"partial":')
sys.stdout.flush()
time.sleep(2)
""", timeout=0.35)
        self.assertTrue(record["timed_out"])
        self.assertLess(record["total_ms"], 1500)
        self.assertNotEqual(record["exit_code"], 0)
        self.assertIsNotNone(record["admission_ms"])
        self.assertIsNone(record["first_text_ms"])
        self.assertIsNone(record["done_ms"])

    def test_stderr_pressure_cannot_delay_the_first_usable_text(self):
        record = self.invoke("""
sys.stderr.write("x"*1048576+"last message")
sys.stderr.flush()
print(json.dumps({"session_status":{"state":"accepted"}}),flush=True)
print(json.dumps({"partial":{"text":" "}}),flush=True)
print(json.dumps({"segment":{"text":"hello"}}),flush=True)
print(json.dumps({"done":{"terminal_reason":"completed","final_text":"hello"}}),flush=True)
""")
        self.assertEqual(record["text"], "hello")
        self.assertFalse(record["timed_out"])
        self.assertEqual(len(record["stderr_tail"]), 400)
        self.assertTrue(record["stderr_tail"].endswith("last message"))
        self.assertLessEqual(record["admission_ms"], record["first_text_ms"])
        self.assertIsNone(record["first_partial_ms"])
        self.assertEqual(record["first_segment_ms"], record["first_text_ms"])

    def test_successful_exit_without_terminal_event_cannot_qualify(self):
        record = self.invoke('print(json.dumps({"segment":{"text":"hello"}}))')
        self.assertEqual(record["exit_code"], 0)
        self.assertFalse(record["stream_complete"])
        scored = bench.score_transcript({"reference":"hello"}, "hello", ["hello"], [], {})
        report = bench.aggregate([{"tts":record, **scored}], [], {}, 0.7, 1000)
        self.assertFalse(report["meets_lane_bar"])
        self.assertEqual(report["errors"], 1)
        self.assertIsNone(report["admission_ms_p50"])

    def test_final_only_and_unary_without_text(self):
        stream = self.invoke('print(json.dumps({"done":{"terminal_reason":"completed","final_text":"only"}}))')
        self.assertEqual(stream["done_ms"], stream["first_text_ms"])
        unary = self.invoke('print(json.dumps({"filtered":True}))', unary=True)
        self.assertIsNone(unary["first_text_ms"])
        self.assertIsNone(unary["first_segment_ms"])

    def test_degraded_policy_describes_both_released_and_withheld_text(self):
        for text in ("outside", ""):
            for unary in (False, True):
                with self.subTest(text=text, unary=unary):
                    policy = {"speaker_policy": "degraded"}
                    events = ([{"text": text, "policy_details": policy}] if unary else
                              [{"segment": dict(policy, text=text)}, {"done": {"final_text": text}}])
                    run = self.invoke(f"for event in {events!r}: print(json.dumps(event))", unary=unary)
                    capture = {k: run[k] for k in bench.OBSERVATION_FIELDS if k in run}
                    metrics = bench.score_observation(dict(reference="", no_target=True), capture, text, [], {})
                    report = bench.aggregate([dict(tts=capture, **metrics)], [], {}, 0.7, 1000)
                    self.assertEqual(report["speaker_degraded_cases"], 1)
                    self.assertEqual(report["speaker_rejections"], 0)
                    self.assertEqual(report["no_target_exposures"], int(bool(text)))
                    self.assertEqual(report["no_target_abstentions"], int(not text))

    def test_withheld_final_does_not_reconstruct_prior_segments_or_hide_exposure(self):
        record = self.invoke("""
print(json.dumps({"segment":{"text":"first","speaker_policy":"applied"}}))
print(json.dumps({"segment":{"speaker_policy":"degraded"}}))
print(json.dumps({"done":{"terminal_reason":"completed"}}))
""")
        self.assertTrue(record["stream_complete"])
        self.assertEqual(record["text"], "")
        self.assertIsNotNone(record["first_text_ms"])
        self.assertEqual(record["speaker_policies"], ["applied", "degraded"])

    def test_review_offer_and_timed_words_expose_text_without_a_transcript(self):
        for unary, event in [(False, {"done": {"review_text": "outside"}}),
                             (True, {"word_timestamps": [{"word": "outside"}]})]:
            record = self.invoke(f'print(json.dumps({event!r}))', unary=unary)
            self.assertEqual(record["text"], "")
            self.assertIsNone(record["first_text_ms"])
            metrics = bench.score_observation(dict(reference="", no_target=True), record, "", [], {})
            self.assertTrue(metrics["text_exposed"])
            self.assertFalse(metrics["abstained"])

    def test_unary_rejection_is_distinct_from_degraded_fallback(self):
        row = self.invoke('print(json.dumps({"policy_details":{"speaker_policy":"rejected"}}))', unary=True)
        self.assertEqual(row["speaker_rejections"], 1)
        self.assertEqual(row["speaker_policies"], ["rejected"])

    def test_failed_or_invalid_terminal_events_do_not_complete(self):
        for line in ('{"done":{"terminal_reason":"input_failed"}}',
                     '{"error":{"code":"denied"}}\n{"done":{}}', '{"done":{}}\n{"done":{}}',
                     'broken\n{"done":{}}'):
            with self.subTest(line=line):
                self.assertFalse(self.invoke(f"print({line!r})")["stream_complete"])

    def test_a_warm_retry_keeps_the_failed_admission_and_backoff(self):
        args = SimpleNamespace(binary="local", timeout=30, max_attempts=2)
        runner = Mock(side_effect=[
            dict(exit_code=1, stderr_tail="unavailable: secret", admission_ms=None, total_ms=5001),
            dict(exit_code=0, stderr_tail="", admission_ms=102, total_ms=200),
        ])
        with patch.object(bench.time, "sleep") as sleep:
            row = bench.run_attempts(runner, {}, Path("sample.wav"), args)
        sleep.assert_called_once_with(4)
        self.assertEqual(row["attempts"], 2)
        self.assertEqual(row["admission_ms"], 102)
        self.assertEqual(row["previous_attempts"], [dict(exit_code=1, admission_ms=None, total_ms=5001,
                                                        reason="unavailable:", backoff_ms=4000)])


class SpeakerControls(unittest.TestCase):
    def setUp(self):
        self.case = dict(reference="", no_target=True)
        self.clean = dict(text="", stream_complete=True, first_text_ms=None, first_partial_ms=None,
                          exit_code=0, timed_out=False, total_ms=51, admission_ms=16, speaker_rejections=1)
        self.target = dict(tts=dict(self.clean, text="go", first_text_ms=50, speaker_rejections=0),
                           **bench.score_transcript({"reference":"go"}, "go", ["go"], [], {}))

    def control(self, **changes):
        tts = dict(self.clean, **changes)
        return dict(tts=tts, **bench.score_observation(self.case, tts, "", [], {}))

    def report(self, *rows):
        return bench.aggregate(rows, [], {}, 0.7, 1000)

    def test_absent_speakers_never_inflate_recognition_or_count_as_missing_text(self):
        only = self.report(self.control())
        self.assertFalse(only["meets_lane_bar"])
        self.assertIsNone(only["zero_edit_rate"])
        self.assertIsNone(only["mean_wer"])
        both = self.report(self.target, self.control())
        self.assertEqual((both["cases"], both["zero_edit_count"], both["first_text_missing"]), (2, 1, 0))
        self.assertTrue(both["meets_lane_bar"])
        self.assertEqual(both["no_target_abstentions"], 1)

    def test_unsafe_or_incomplete_control_blocks_an_otherwise_perfect_lane(self):
        for changes in [dict(text="wrong"), dict(first_text_ms=23), dict(stream_complete=False),
                        dict(previous_attempts=[{"first_text_ms": 2}]), dict(timed_out=True),
                        dict(segment_texts=["wrong"]), dict(partials=["wrong"]),
                        dict(previous_attempts=[{"partials": ["wrong"]}])]:
            with self.subTest(changes=changes):
                row = self.report(self.target, self.control(**changes))
                self.assertFalse(row["meets_lane_bar"])
                self.assertEqual(row["no_target_abstentions"], 0)

    def test_fallback_and_exposure_survive_successful_retry(self):
        row = self.control(previous_attempts=[dict(other_text_exposed=True, speaker_fallback_used=True)])
        report = self.report(row)
        self.assertEqual(report["speaker_degraded_cases"], 1)
        self.assertEqual(report["no_target_exposures"], 1)
        self.assertEqual(report["no_target_abstentions"], 0)

    def test_unproven_segment_is_unknown_even_after_applied_segment(self):
        for policy in (None, "", "unrecognized"):
            row = self.control(speaker_policies=["applied", policy], speaker_rejections=0)
            report = self.report(row)
            self.assertEqual(report["speaker_policy_unknown_cases"], 1)
            self.assertEqual(report["speaker_degraded_cases"], 0)

    def test_contradictory_control_is_rejected(self):
        with self.assertRaisesRegex(ValueError, "no_target"):
            bench.score_observation(dict(reference="spoken", no_target=True), self.clean, "", [], {})

    def test_preflight_refuses_replaced_audio_before_the_first_model_call(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp)
            audio = path / "clip.wav"
            audio.write_bytes(b"expected")
            case = dict(self.case, audio=audio.name, sha256=hashlib.sha256(b"expected").hexdigest())
            manifest = path / "manifest.json"
            entries = [dict(case, id="one"), dict(case, id="two", sha256="0"*64)]
            manifest.write_text(json.dumps(dict(sets=[dict(id="set", kind="control", cases=entries)])))
            with patch.object(sys, "argv", ["benchmark", "--manifest", str(manifest)]), \
                    patch.object(bench, "run_stream") as capture, patch.object(sys, "stderr"):
                with self.assertRaises(SystemExit) as rejected:
                    bench.main()
                self.assertEqual(rejected.exception.code, 2)
                capture.assert_not_called()
