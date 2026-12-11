#!/usr/bin/env python3
import importlib.util
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

SCRIPT = Path(__file__).with_name("evaluate-gold-ux-critic.py")
SPEC = importlib.util.spec_from_file_location("evaluate_gold_ux_critic", SCRIPT)
EVAL = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(EVAL)


def metadata():
    return {
        "schema": EVAL.EVALUATION_SCHEMA,
        "engine": {
            "name": "rules", "build": "ui-health-test-build", "profile": "static-default",
            "configuration_sha256": "a" * 64, "configuration_file": "engine-config.json",
        },
        "heldout_ids": ["defect-1", "clean-1", "clean-2", "defect-2", "uncertain-1"],
    }


def gold_rows():
    return [
        {"instance_id": "defect-1", "split": EVAL.SPLIT, "labels": ["spacing_layout"]},
        {"instance_id": "clean-1", "split": EVAL.SPLIT, "labels": ["no_observed_defect"]},
        {"instance_id": "clean-2", "split": EVAL.SPLIT, "labels": ["no_observed_defect"]},
        {"instance_id": "defect-2", "split": EVAL.SPLIT, "labels": ["touch_target"]},
        {"instance_id": "uncertain-1", "split": EVAL.SPLIT, "labels": ["uncertain"]},
    ]


def prediction(ident, page, evaluated, categories):
    return {"instance_id": ident, "split": EVAL.SPLIT, "page_key": page,
            "evaluated": evaluated, "evidence_ref": "private/evidence/opaque-capture" if evaluated else "",
            "evidence_sha256": "a" * 64 if evaluated else "",
            "categories": categories}


def tiny_png(pixel=(0, 0, 0, 255)):
    import struct
    import zlib

    def chunk(kind, data):
        payload = kind + data
        return struct.pack(">I", len(data)) + payload + struct.pack(">I", zlib.crc32(payload) & 0xffffffff)

    header = struct.pack(">IIBBBBB", 1, 1, 8, 6, 0, 0, 0)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header)
            + chunk(b"IDAT", zlib.compress(b"\x00" + bytes(pixel))) + chunk(b"IEND", b""))


class GoldCriticEvaluationTests(unittest.TestCase):
    def test_malformed_png_with_valid_signature_is_not_a_screenshot(self):
        self.assertFalse(EVAL._is_raster_screenshot(Path("fake.png"), b"\x89PNG\r\n\x1a\nnot-an-image"))

    def test_reports_recall_false_alarms_per_page_and_abstentions_without_ids(self):
        report = EVAL.score(gold_rows(), [
            prediction("defect-1", "opaque-page-a", True, ["spacing_layout"]),
            prediction("clean-1", "opaque-page-a", True, ["visual_polish"]),
            prediction("clean-2", "opaque-page-a", True, ["visual_polish"]),
            prediction("defect-2", "opaque-page-b", False, []),
        ], metadata())
        self.assertEqual(report["status"], "measured_with_abstentions")
        self.assertEqual(report["heldout"]["scorable_rows"], 4)
        self.assertEqual(report["heldout"]["abstentions"], 1)
        self.assertEqual(report["heldout"]["instance_detection_recall"], 1.0)
        self.assertEqual(report["aggregate"]["fp_instances"], 2)
        self.assertEqual(report["aggregate"]["false_alarm_category_page_pairs"], 1)
        self.assertEqual(report["aggregate"]["false_alarm_findings_per_page"], 1.0)
        self.assertEqual(report["aggregate"]["pages_with_false_alarm_rate"], 1.0)
        rendered = str(report)
        self.assertNotIn("defect-1", rendered)
        self.assertNotIn("opaque-page-a", rendered)

    def test_requires_exact_scoring_coverage_and_explicit_abstentions(self):
        rows = [prediction("defect-1", "page-a", True, ["spacing_layout"])]
        with self.assertRaisesRegex(EVAL.EvaluationError, "cover every scorable"):
            EVAL.score(gold_rows(), rows, metadata())

    def test_one_page_key_cannot_mix_screenshot_evidence(self):
        rows = [
            prediction("defect-1", "page-a", True, ["spacing_layout"]),
            prediction("clean-1", "page-a", True, []),
            prediction("clean-2", "page-a", True, []),
            prediction("defect-2", "page-b", True, ["touch_target"]),
        ]
        rows[1]["evidence_ref"] = "private/evidence/other-capture.png"
        with self.assertRaisesRegex(EVAL.EvaluationError, "one page_key cannot"):
            EVAL.score(gold_rows(), rows, metadata())

    def test_rejects_unknown_categories_and_categories_on_abstentions(self):
        rows = [
            prediction("defect-1", "page-a", True, ["spacing_layout"]),
            prediction("clean-1", "page-a", True, []),
            prediction("clean-2", "page-a", True, []),
            prediction("defect-2", "page-b", False, ["touch_target"]),
        ]
        with self.assertRaisesRegex(EVAL.EvaluationError, "abstentions cannot"):
            EVAL.score(gold_rows(), rows, metadata())

    def test_requires_exact_vision_provenance(self):
        meta = metadata()
        meta["engine"] = {**meta["engine"], "name": "vision"}
        rows = [
            prediction("defect-1", "page-a", True, ["spacing_layout"]),
            prediction("clean-1", "page-a", True, []),
            prediction("clean-2", "page-a", True, []),
            prediction("defect-2", "page-b", True, ["touch_target"]),
        ]
        with self.assertRaisesRegex(EVAL.EvaluationError, "model and prompt"):
            EVAL.score(gold_rows(), rows, meta)

    def test_rejects_ambiguous_gold(self):
        rows = gold_rows()
        rows[0]["labels"] = ["uncertain", "spacing_layout"]
        predictions = [
            prediction("defect-1", "page-a", True, ["spacing_layout"]),
            prediction("clean-1", "page-a", True, []),
            prediction("defect-2", "page-b", True, ["touch_target"]),
        ]
        with self.assertRaisesRegex(EVAL.EvaluationError, "uncertain cannot be combined"):
            EVAL.score(rows, predictions, metadata())

    def test_private_runner_verifies_complete_hashed_inputs_and_emits_only_aggregates(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp) / "experience-engineering" / "runs"
            private = root / "fixture-run" / "private" / "EX1"
            private.mkdir(parents=True)
            for directory in [private, private.parent, private.parent.parent]:
                directory.chmod(0o700)
            original_root = EVAL.PRIVATE_RUNS_ROOT
            EVAL.PRIVATE_RUNS_ROOT = root
            try:
                corpus = [
                    {"instance_id": "train-1", "split": "train"},
                    {"instance_id": "heldout-1", "split": EVAL.SPLIT},
                    {"instance_id": "heldout-2", "split": EVAL.SPLIT},
                    {"instance_id": "heldout-3", "split": EVAL.SPLIT},
                    {"instance_id": "heldout-4", "split": EVAL.SPLIT},
                ]
                corpus_bytes = b"".join((json.dumps(row, sort_keys=True) + "\n").encode() for row in corpus)
                (private / "corpus.jsonl").write_bytes(corpus_bytes)
                (private / "corpus.jsonl").chmod(0o600)
                freeze = {"schema": EVAL.SCHEMA, "freeze_sha256": hashlib.sha256(corpus_bytes).hexdigest(),
                          "rows": 5, "split_counts": {"train": 1, EVAL.SPLIT: 4}}
                (private / "freeze.json").write_text(json.dumps(freeze))
                (private / "freeze.json").chmod(0o600)
                labels = [
                    {"instance_id": "train-1", "labels": ["visual_polish"], "basis": "independent_agreement", "reviewers": ["r1", "r2"]},
                    {"instance_id": "heldout-1", "labels": ["spacing_layout"], "basis": "independent_agreement", "reviewers": ["r1", "r2"]},
                    {"instance_id": "heldout-2", "labels": ["no_observed_defect"], "basis": "independent_agreement", "reviewers": ["r1", "r2"]},
                    {"instance_id": "heldout-3", "labels": ["no_observed_defect"], "basis": "independent_agreement", "reviewers": ["r1", "r2"]},
                    {"instance_id": "heldout-4", "labels": ["touch_target"], "basis": "adjudicated", "reviewers": ["r1", "r2"], "adjudicator": "r3"},
                ]
                gold_bytes = b"".join((json.dumps(row, sort_keys=True) + "\n").encode() for row in labels)
                (private / "gold.jsonl").write_bytes(gold_bytes)
                (private / "gold.jsonl").chmod(0o600)
                capture = private / "capture.png"
                capture_bytes = tiny_png()
                capture.write_bytes(capture_bytes)
                capture.chmod(0o600)
                capture_digest = hashlib.sha256(capture_bytes).hexdigest()
                predictions = [
                    prediction("heldout-1", "page-a", True, ["spacing_layout"]),
                    prediction("heldout-2", "page-a", True, ["visual_polish"]),
                    prediction("heldout-3", "page-a", True, ["visual_polish"]),
                    prediction("heldout-4", "page-b", False, []),
                ]
                for row in predictions:
                    if row["evaluated"]:
                        row["evidence_ref"] = "capture.png"
                        row["evidence_sha256"] = capture_digest
                predictions_bytes = b"".join((json.dumps(row, sort_keys=True) + "\n").encode() for row in predictions)
                (private / "predictions.jsonl").write_bytes(predictions_bytes)
                (private / "predictions.jsonl").chmod(0o600)
                manifest = {
                    "schema": EVAL.EVALUATION_SCHEMA, "prediction_schema": EVAL.PREDICTION_SCHEMA,
                    "frozen_corpus": "corpus.jsonl", "freeze_manifest": "freeze.json", "gold_labels": "gold.jsonl",
                    "gold_labels_sha256": hashlib.sha256(gold_bytes).hexdigest(), "predictions": "predictions.jsonl",
                    "predictions_sha256": hashlib.sha256(predictions_bytes).hexdigest(),
                    "human_reviewers": ["r1", "r2"], "human_adjudicator": "r3",
                    "engine": {"name": "rules", "build": "fixture-build", "profile": "static-default", "configuration_sha256": "b" * 64},
                }
                config_bytes = b'{"threshold":0.65,"ruleSet":"fixture"}\n'
                (private / "engine-config.json").write_bytes(config_bytes)
                (private / "engine-config.json").chmod(0o600)
                manifest["engine"]["configuration_file"] = "engine-config.json"
                manifest["engine"]["configuration_sha256"] = hashlib.sha256(config_bytes).hexdigest()
                (private / "evaluation.json").write_text(json.dumps(manifest))
                (private / "evaluation.json").chmod(0o600)
                report = EVAL.run(private / "evaluation.json")
                self.assertEqual(report["heldout"]["gold_rows"], 4)
                self.assertEqual(report["heldout"]["abstentions"], 1)
                self.assertNotIn("heldout-1", json.dumps(report))
                original_predictions = predictions_bytes
                unsafe_predictions = [dict(row) for row in predictions]
                unsafe_predictions[0]["evidence_ref"] = "../escape.png"
                unsafe_bytes = b"".join((json.dumps(row, sort_keys=True) + "\n").encode() for row in unsafe_predictions)
                (private / "predictions.jsonl").write_bytes(unsafe_bytes)
                manifest["predictions_sha256"] = hashlib.sha256(unsafe_bytes).hexdigest()
                (private / "evaluation.json").write_text(json.dumps(manifest))
                with self.assertRaisesRegex(EVAL.EvaluationError, "stay inside the private run"):
                    EVAL.run(private / "evaluation.json")
                (private / "predictions.jsonl").write_bytes(original_predictions)
                manifest["predictions_sha256"] = hashlib.sha256(original_predictions).hexdigest()
                (private / "evaluation.json").write_text(json.dumps(manifest))
                capture_bytes = capture.read_bytes()
                capture.write_bytes(tiny_png((255, 0, 0, 255)))
                with self.assertRaisesRegex(EVAL.EvaluationError, "screenshot evidence digest"):
                    EVAL.run(private / "evaluation.json")
                capture.write_bytes(capture_bytes)
                config_path = private / "engine-config.json"
                config_path.write_text('{"threshold":0.5}\n')
                with self.assertRaisesRegex(EVAL.EvaluationError, "configuration digest"):
                    EVAL.run(private / "evaluation.json")
                config_path.write_bytes(b'{"threshold":0.65,"ruleSet":"fixture"}\n')
                (private / "predictions.jsonl").write_text("{}\n")
                with self.assertRaisesRegex(EVAL.EvaluationError, "prediction digest"):
                    EVAL.run(private / "evaluation.json")
            finally:
                EVAL.PRIVATE_RUNS_ROOT = original_root


if __name__ == "__main__":
    unittest.main()
