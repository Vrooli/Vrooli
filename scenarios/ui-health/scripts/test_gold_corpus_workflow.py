"""Synthetic adversarial tests for EX1 private freeze and independent gold labels."""
from __future__ import annotations

import importlib.util
import json
import sys
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

SCRIPT = Path(__file__).with_name("gold-corpus-workflow.py")
spec = importlib.util.spec_from_file_location("gold_corpus_workflow", SCRIPT)
assert spec and spec.loader
workflow = importlib.util.module_from_spec(spec)
spec.loader.exec_module(workflow)


class GoldWorkflowTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.runs_root = self.root / ".vrooli/research/topics/experience-engineering/runs"
        self.private = self.runs_root / "synthetic/private"
        self.source = self.root / "source.jsonl"
        self.rows = [
            {"instance_id": "opaque-train", "split": "train", "text": "synthetic train correction", "suggested_labels": ["touch_target"]},
            {"instance_id": "opaque-held", "split": "heldout_latest_30pct", "text": "synthetic heldout correction", "suggested_labels": ["spacing_layout"]},
        ]
        self.source.write_text("".join(json.dumps(row) + "\n" for row in self.rows))
        workflow.freeze(self.source, self.private)

    def tearDown(self):
        self.temp.cleanup()

    def packets_and_reviews(self):
        workflow.make_packets(self.private / "frozen-corpus.jsonl", self.private, "reviewer-a", "reviewer-b")
        files = sorted(self.private.glob("blind-*.jsonl"))
        packets = [list(map(json.loads, p.read_text().splitlines())) for p in files]
        ids = [x["case_id"] for x in packets[0]]
        self.assertEqual(ids, [x["case_id"] for x in packets[1]])
        self.assertNotIn("instance_id", packets[0][0])
        self.assertNotIn("split", packets[0][0])
        self.assertNotIn("suggested_labels", packets[0][0])
        reviews = []
        for index, reviewer in enumerate(("reviewer-a", "reviewer-b")):
            labels = ["touch_target"] if index == 0 else ["spacing_layout"]
            reviews.append({"reviewer_id": reviewer, "labels": [
                {"case_id": case, "labels": [labels[0]]} for case in ids
            ]})
        paths = [self.root / "a.json", self.root / "b.json"]
        for path, doc in zip(paths, reviews):
            path.write_text(json.dumps(doc))
        return ids, paths

    def test_freeze_keeps_split_and_emits_only_aggregate_receipt(self):
        manifest = json.loads((self.private / "freeze-manifest.json").read_text())
        self.assertEqual(manifest["split_counts"], {"train": 1, "heldout_latest_30pct": 1})
        self.assertEqual(manifest["freeze_sha256"], workflow.hashlib.sha256(self.source.read_bytes()).hexdigest())
        self.assertEqual((self.private / "frozen-corpus.jsonl").stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.private.stat().st_mode & 0o777, 0o700)

    def test_freeze_rejects_duplicate_ids_unknown_splits_and_rewrite(self):
        duplicate = self.root / "duplicate.jsonl"
        duplicate.write_text(json.dumps(self.rows[0]) + "\n" + json.dumps(self.rows[0]) + "\n")
        with self.assertRaisesRegex(workflow.WorkflowError, "unique"):
            workflow.freeze(duplicate, self.root / "another/private")
        bad_split = self.root / "split.jsonl"
        bad_split.write_text(json.dumps({**self.rows[0], "split": "test"}) + "\n" + json.dumps(self.rows[1]) + "\n")
        with self.assertRaisesRegex(workflow.WorkflowError, "split"):
            workflow.freeze(bad_split, self.root / "third/private")
        with self.assertRaisesRegex(workflow.WorkflowError, "immutable"):
            workflow.freeze(self.source, self.private)

    def test_two_reviewers_must_be_distinct(self):
        with self.assertRaisesRegex(workflow.WorkflowError, "distinct"):
            workflow.make_packets(self.private / "frozen-corpus.jsonl", self.private, "same", "same")

    def test_every_disagreement_requires_separate_reasoned_adjudication(self):
        ids, reviews = self.packets_and_reviews()
        decisions = self.root / "decisions.json"
        decisions.write_text(json.dumps({"adjudications": []}))
        with self.assertRaisesRegex(workflow.WorkflowError, "every disagreement"):
            workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "adjudicator", self.private / "gold.jsonl")
        key = json.loads((self.private / "blind-key.json").read_text())
        decisions.write_text(json.dumps({"adjudications": [
            {"case_id": case, "labels": ["touch_target"], "rationale": "Synthetic disagreement resolution rationale."}
            for case in ids
        ]}))
        result = workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "adjudicator", self.private / "gold.jsonl")
        self.assertEqual(result, {"gold_rows": 2, "agreements": 0, "adjudicated": 2})
        gold = [json.loads(line) for line in (self.private / "gold.jsonl").read_text().splitlines()]
        self.assertTrue(all(row["basis"] == "adjudicated" for row in gold))
        self.assertTrue(all(row["adjudicator"] == "adjudicator" for row in gold))

    def test_agreement_needs_no_adjudication_but_partial_review_fails(self):
        ids, reviews = self.packets_and_reviews()
        b = json.loads(reviews[1].read_text())
        a = json.loads(reviews[0].read_text())
        b["labels"] = a["labels"]
        reviews[1].write_text(json.dumps(b))
        decisions = self.root / "decisions.json"
        decisions.write_text('{"adjudications": []}')
        result = workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "adjudicator", self.private / "gold.jsonl")
        self.assertEqual(result, {"gold_rows": 2, "agreements": 2, "adjudicated": 0})
        a["labels"].pop()
        reviews[0].write_text(json.dumps(a))
        with self.assertRaisesRegex(workflow.WorkflowError, "cover every"):
            workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "adjudicator", self.private / "again.jsonl")

    def test_invalid_class_adjudicator_identity_and_stray_decision_fail(self):
        ids, reviews = self.packets_and_reviews()
        decisions = self.root / "decisions.json"
        decisions.write_text(json.dumps({"adjudications": [
            {"case_id": case, "labels": ["made_up"], "rationale": "Synthetic disagreement resolution rationale."}
            for case in ids
        ]}))
        with self.assertRaisesRegex(workflow.WorkflowError, "valid labels"):
            workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "adjudicator", self.private / "gold.jsonl")
        decisions.write_text('{"adjudications": []}')
        with self.assertRaisesRegex(workflow.WorkflowError, "distinct"):
            workflow.adjudicate(self.private / "blind-key.json", *reviews, decisions, "reviewer-a", self.private / "gold.jsonl")

    def test_cli_allows_source_and_destination_in_separate_private_runs(self):
        old_private = self.runs_root / "older-exe-run/private"
        old_private.mkdir(parents=True)
        source = old_private / "curated.jsonl"
        source.write_text(self.source.read_text())
        new_private = self.runs_root / "current-ex1-run/private"
        with patch.object(workflow, "PRIVATE_RUNS_ROOT", self.runs_root), patch.object(sys, "argv", [
            "gold-corpus-workflow.py", "freeze", str(source), "--private-dir", str(new_private)
        ]):
            workflow.main()
        self.assertTrue((new_private / "frozen-corpus.jsonl").exists())

    def test_cli_rejects_symlinks_and_non_private_packet_or_gold_destinations(self):
        runs = self.runs_root
        private = runs / "current/private"
        with patch.object(workflow, "PRIVATE_RUNS_ROOT", runs):
            self.assertTrue(workflow._is_private_run_path(private / "new.json"))
            self.assertFalse(workflow._is_private_run_path(Path("/tmp/ex1-packet.json")))
            link = runs / "linked"
            link.symlink_to(runs / "current", target_is_directory=True)
            self.assertFalse(workflow._is_private_run_path(link / "private/packet.json"))

        external_dir = self.root / "external-private"
        external_dir.mkdir()
        external_source = external_dir / "corpus.jsonl"
        external_source.write_text(self.source.read_text())
        external_packet_dir = self.root / "external-packets"
        with patch.object(workflow, "PRIVATE_RUNS_ROOT", runs), patch.object(sys, "argv", [
            "gold-corpus-workflow.py", "packets", "--corpus", str(self.private / "frozen-corpus.jsonl"),
            "--private-dir", str(external_packet_dir), "--reviewer-a", "a", "--reviewer-b", "b"
        ]):
            with self.assertRaisesRegex(workflow.WorkflowError, "private run tree"):
                workflow.main()
        self.assertFalse(external_packet_dir.exists())

        # Gold output may not escape even when the private key and review inputs are valid paths.
        with patch.object(workflow, "PRIVATE_RUNS_ROOT", runs), patch.object(sys, "argv", [
            "gold-corpus-workflow.py", "adjudicate", "--private-dir", str(self.private),
            "--review-a", str(self.private / "review-a.json"), "--review-b", str(self.private / "review-b.json"),
            "--decisions", str(self.private / "decisions.json"), "--adjudicator", "third",
            "--output", str(Path.cwd() / "repo-gold-labels.jsonl")
        ]):
            with self.assertRaisesRegex(workflow.WorkflowError, "private run tree"):
                workflow.main()
        self.assertFalse((Path.cwd() / "repo-gold-labels.jsonl").exists())


if __name__ == "__main__":
    unittest.main()
