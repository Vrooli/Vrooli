"""Adversarial contract tests for the private EX1 terminal disposition trace."""
from __future__ import annotations

import importlib.util
import hashlib
import json
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("validate-correction-dispositions.py")
spec = importlib.util.spec_from_file_location("correction_dispositions", SCRIPT)
assert spec and spec.loader
validator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(validator)


class DispositionTraceTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.private = self.root / "private"
        self.private.mkdir()
        self.private.chmod(0o700)
        (self.root / "rules").mkdir()
        (self.root / "tests").mkdir()
        (self.root / "rules/spacing.go").write_text('const rule = "ux_spacing_crowded"\n')
        (self.root / "tests/spacing_test.go").write_text('func TestSpacing() { if got.Code != "ux_spacing_crowded" { t.Fatal("missing") } }\n')
        corpus_rows = [
            {"instance_id": "opaque-a", "split": "train"},
            {"instance_id": "opaque-b", "split": "heldout_latest_30pct"},
            {"instance_id": "opaque-c", "split": "heldout_latest_30pct"},
            {"instance_id": "opaque-d", "split": "train"},
        ]
        self.corpus_path = self.private / "frozen-corpus.jsonl"
        corpus_bytes = "".join(json.dumps(row, sort_keys=True) + "\n" for row in corpus_rows).encode()
        self.corpus_path.write_bytes(corpus_bytes)
        self.corpus_path.chmod(0o600)
        self.freeze_path = self.private / "freeze-manifest.json"
        self.freeze_path.write_text(json.dumps({
            "schema": validator.GOLD_SCHEMA,
            "freeze_sha256": hashlib.sha256(corpus_bytes).hexdigest(),
            "source_sha256": hashlib.sha256(corpus_bytes).hexdigest(),
            "rows": 4,
            "split_counts": {"train": 2, "heldout_latest_30pct": 2},
        }))
        self.freeze_path.chmod(0o600)
        self.gold_path = self.private / "gold-labels.jsonl"
        self.write_gold([
            {"instance_id": "opaque-a", "labels": ["touch_target"], "basis": "independent_agreement", "reviewers": ["reviewer-a", "reviewer-b"]},
            {"instance_id": "opaque-b", "labels": ["spacing_layout"], "basis": "adjudicated", "reviewers": ["reviewer-a", "reviewer-b"], "adjudicator": "operator"},
            {"instance_id": "opaque-c", "labels": ["no_observed_defect"], "basis": "independent_agreement", "reviewers": ["reviewer-a", "reviewer-b"]},
            {"instance_id": "opaque-d", "labels": ["uncertain"], "basis": "adjudicated", "reviewers": ["reviewer-a", "reviewer-b"], "adjudicator": "operator"},
        ])
        self.base = {
            "schema": validator.SCHEMA,
            "freeze_manifest": "freeze-manifest.json",
            "frozen_corpus": "frozen-corpus.jsonl",
            "gold_labels": "gold-labels.jsonl",
            "gold_labels_sha256": hashlib.sha256(self.gold_path.read_bytes()).hexdigest(),
            "human_reviewers": ["reviewer-a", "reviewer-b"],
            "human_adjudicator": "operator",
            "dispositions": [
                {"correction_id": "opaque-a", "kind": "enforced", "checks": [
                    {"rule_id": "ux_spacing_crowded", "source": "rules/spacing.go", "test": "tests/spacing_test.go", "test_name": "TestSpacing"}
                ]},
                {"correction_id": "opaque-b", "kind": "declined", "owner": "ui-health", "reviewed_on": "2026-11-15",
                 "rationale": "This request conflicts with the documented one-row action layout contract."},
            ],
        }

    def tearDown(self):
        self.temp.cleanup()

    def write_gold(self, rows):
        self.gold_path.write_text("".join(json.dumps(row, sort_keys=True) + "\n" for row in rows))
        self.gold_path.chmod(0o600)

    def validate(self):
        return validator.validate(self.base, self.root, self.private)

    def test_enforced_and_reasoned_decline_are_terminal(self):
        self.assertEqual(self.validate(),
                         {"status": "complete_for_confirmed", "confirmed": 2, "enforced": 1, "declined": 1, "excluded": 1, "deferred": 1})

    def test_missing_correction_is_not_silently_accepted(self):
        self.base["dispositions"].pop()
        with self.assertRaisesRegex(validator.InvalidManifest, "every confirmed"):
            self.validate()

    def test_duplicate_dispositions_are_rejected(self):
        self.base["dispositions"].append(dict(self.base["dispositions"][0]))
        with self.assertRaisesRegex(validator.InvalidManifest, "exactly one"):
            self.validate()

    def test_proposal_is_not_a_terminal_state(self):
        self.base["dispositions"][1]["kind"] = "proposed"
        with self.assertRaisesRegex(validator.InvalidManifest, "must be enforced or declined"):
            self.validate()

    def test_check_without_live_rule_reference_is_rejected(self):
        self.base["dispositions"][0]["checks"][0]["rule_id"] = "ux_missing_rule"
        with self.assertRaisesRegex(validator.InvalidManifest, "absent from its declared live source"):
            self.validate()

    def test_check_without_regression_test_is_rejected(self):
        self.base["dispositions"][0]["checks"][0]["test"] = "rules/spacing.go"
        with self.assertRaisesRegex(validator.InvalidManifest, "recognized test-file suffix"):
            self.validate()

    def test_test_name_must_be_an_actual_asserting_test_case(self):
        (self.root / "tests/spacing_test.go").write_text('func TestOther() { _ = "ux_spacing_crowded" }\n')
        with self.assertRaisesRegex(validator.InvalidManifest, "named Go regression test is absent"):
            self.validate()

    def test_rule_id_in_test_comment_does_not_count_as_regression_coverage(self):
        (self.root / "tests/spacing_test.go").write_text('func TestSpacing() { // ux_spacing_crowded\n t.Fatal("unrelated") }\n')
        with self.assertRaisesRegex(validator.InvalidManifest, "absent from its declared regression test"):
            self.validate()

    def test_unrelated_assertion_and_rule_string_do_not_count_as_enforced_check(self):
        (self.root / "tests/spacing_test.go").write_text(
            'func TestSpacing() { if "ux_spacing_crowded" == "" { t.Fatal("unrelated assertion") } }\n')
        with self.assertRaisesRegex(validator.InvalidManifest, "must assert the exact finding Code"):
            self.validate()

    def test_rule_id_in_source_comments_does_not_prove_a_live_rule(self):
        (self.root / "rules/spacing.go").write_text('/* Documentation\nID: ux_spacing_crowded\n*/\n')
        with self.assertRaisesRegex(validator.InvalidManifest, "absent from its declared live source"):
            self.validate()

    def test_vague_decline_is_rejected(self):
        self.base["dispositions"][1]["rationale"] = "needs more work"
        with self.assertRaisesRegex(validator.InvalidManifest, "specific rationale"):
            self.validate()

    def test_excluded_correction_cannot_receive_a_disposition(self):
        self.base["dispositions"][0]["correction_id"] = "opaque-c"
        with self.assertRaisesRegex(validator.InvalidManifest, "unknown or excluded"):
            self.validate()

    def test_missing_gold_label_for_a_frozen_row_cannot_be_omitted(self):
        gold = [json.loads(line) for line in self.gold_path.read_text().splitlines()]
        self.write_gold(gold[:-1])
        self.base["gold_labels_sha256"] = hashlib.sha256(self.gold_path.read_bytes()).hexdigest()
        with self.assertRaisesRegex(validator.InvalidManifest, "cover every frozen corpus row"):
            self.validate()

    def test_empty_gold_or_unreviewed_corpus_cannot_pass(self):
        self.write_gold([])
        self.base["gold_labels_sha256"] = hashlib.sha256(self.gold_path.read_bytes()).hexdigest()
        with self.assertRaisesRegex(validator.InvalidManifest, "cover every frozen corpus row"):
            self.validate()

    def test_gold_from_other_reviewer_identities_is_rejected(self):
        gold = [json.loads(line) for line in self.gold_path.read_text().splitlines()]
        gold[0]["reviewers"] = ["agent-one", "agent-two"]
        self.write_gold(gold)
        self.base["gold_labels_sha256"] = hashlib.sha256(self.gold_path.read_bytes()).hexdigest()
        with self.assertRaisesRegex(validator.InvalidManifest, "reviewer identities"):
            self.validate()

    def test_frozen_corpus_cannot_change_after_freeze(self):
        self.corpus_path.write_text(self.corpus_path.read_text() + '{"instance_id":"new","split":"train"}\n')
        with self.assertRaisesRegex(validator.InvalidManifest, "digest does not match"):
            self.validate()

    def test_private_input_symlink_is_rejected(self):
        link = self.private / "linked-gold.jsonl"
        link.symlink_to(self.gold_path)
        self.base["gold_labels"] = link.name
        with self.assertRaisesRegex(validator.InvalidManifest, "cannot traverse symlinks"):
            self.validate()

    def test_world_readable_private_input_is_rejected(self):
        self.gold_path.chmod(0o644)
        with self.assertRaisesRegex(validator.InvalidManifest, "group/world accessible"):
            self.validate()

    def test_live_source_or_test_symlink_is_rejected(self):
        outside = self.root / "rules/outside.go"
        outside.write_text('const rule = "ux_spacing_crowded"\n')
        link = self.root / "rules/linked.go"
        link.symlink_to(outside)
        self.base["dispositions"][0]["checks"][0]["source"] = "rules/linked.go"
        with self.assertRaisesRegex(validator.InvalidManifest, "cannot traverse symlinks"):
            self.validate()


if __name__ == "__main__":
    unittest.main()
