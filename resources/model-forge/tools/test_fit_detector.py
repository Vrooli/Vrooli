#!/usr/bin/env python3
"""Unit and integration tests for the prosedetect calibration fitter."""

from __future__ import annotations

import json
import math
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import fit_detector

TOOLS_DIR = Path(__file__).resolve().parent
REPO_ROOT = TOOLS_DIR.parents[2]
PACKAGE_DIR = REPO_ROOT / "packages" / "prosedetect"


def synthetic_corpus() -> list[dict]:
    rows = []
    for i in range(90):
        topic = f"topic{i}"
        rows.append({
            "id": f"ai-{i}", "group": f"ai-group-{i}", "label": "ai",
            "text": (
                f"In today's fast-paced world, it is important to note that {topic} is a game-changer. "
                f"As an AI, I hope this helps. It is important to note that when it comes to {topic}, "
                f"you should delve into the complexities of your workflow. Furthermore, it is important to note "
                f"that unlocking the power of {topic} is essential. In conclusion, I hope that helps, and let's dive in."
            ),
        })
        rows.append({
            "id": f"human-{i}", "group": f"human-group-{i}", "label": "human",
            "text": (
                f"I fixed the {topic} leak on Tuesday and it didn't hold. Honestly, I should have known. "
                f"The seal was old, the pipe was crooked, and by the time I found the shutoff valve the floor "
                f"was already wet. Lesson learned: shut the water off first."
            ),
        })
    return rows


class MetricTests(unittest.TestCase):
    def test_auroc_perfect_and_chance(self):
        self.assertEqual(fit_detector.auroc([0.1, 0.2, 0.8, 0.9], [0, 0, 1, 1]), 1.0)
        self.assertEqual(fit_detector.auroc([0.1, 0.2, 0.3, 0.4], [0, 1, 1, 0]), 0.5)
        self.assertIsNone(fit_detector.auroc([0.5, 0.5], [1, 1]))

    def test_auroc_handles_ties(self):
        # Two negatives and two positives all at the same score is chance.
        self.assertEqual(fit_detector.auroc([0.5, 0.5, 0.5, 0.5], [0, 0, 1, 1]), 0.5)

    def test_threshold_at_fpr_flags_within_budget(self):
        negatives = [0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3, 0.2, 0.1, 0.05]
        threshold = fit_detector.threshold_at_fpr(negatives, 0.2)
        flagged = sum(1 for score in negatives if score >= threshold)
        self.assertLessEqual(flagged, 2)

    def test_threshold_zero_fpr_abstains(self):
        negatives = [0.9, 0.8, 0.7]
        threshold = fit_detector.threshold_at_fpr(negatives, 0.0)
        self.assertGreater(threshold, max(negatives))

    def test_fit_logistic_separates_and_is_deterministic(self):
        design = [[-2.0], [-1.0], [1.0], [2.0]]
        labels = [0, 0, 1, 1]
        first = fit_detector.fit_logistic(design, labels, l2=0.0, lr=0.5, iters=500)
        second = fit_detector.fit_logistic(design, labels, l2=0.0, lr=0.5, iters=500)
        self.assertEqual(first, second)
        weights, intercept = first
        self.assertGreater(weights[0], 0)
        self.assertLess(fit_detector.sigmoid(intercept + weights[0] * -2), 0.5)
        self.assertGreater(fit_detector.sigmoid(intercept + weights[0] * 2), 0.5)

    def test_standardize_zeros_constant_features(self):
        rows = [[1.0, 5.0], [1.0, 7.0], [1.0, 9.0]]
        means, scales, design = fit_detector.standardize(rows)
        self.assertEqual(scales[0], 1.0)
        self.assertTrue(all(abs(row[0]) < 1e-12 for row in design))
        self.assertEqual(means[1], 7.0)

    def test_assign_partitions_is_group_disjoint(self):
        rows = [{"id": f"r{i}", "group": f"g{i % 10}"} for i in range(30)]
        assignment = fit_detector.assign_partitions(rows, "salt", (0.7, 0.15, 0.15), use_field=False)
        by_group: dict[str, set[str]] = {}
        for row in rows:
            by_group.setdefault(row["group"], set()).add(assignment[row["id"]])
        self.assertTrue(all(len(partitions) == 1 for partitions in by_group.values()))

    def test_validate_row_rejects_bad_labels(self):
        with self.assertRaises(fit_detector.FitError):
            fit_detector.validate_row({"id": "a", "text": "hi", "label": "maybe"}, "here")
        with self.assertRaises(fit_detector.FitError):
            fit_detector.validate_row({"id": "a", "label": "ai"}, "here")


class IntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not PACKAGE_DIR.is_dir():
            raise unittest.SkipTest("prosedetect package not present")
        cls.temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(cls.temp.cleanup)
        cls.binary = Path(cls.temp.name) / "prosedetect"
        build = subprocess.run(["go", "build", "-o", str(cls.binary), "./cmd/prosedetect"],
                               cwd=PACKAGE_DIR, capture_output=True, text=True)
        if build.returncode != 0:
            raise unittest.SkipTest(f"cannot build prosedetect: {build.stderr.strip()}")

    def write_corpus(self, directory: Path) -> Path:
        path = directory / "rows.jsonl"
        with path.open("w", encoding="utf-8") as handle:
            for row in synthetic_corpus():
                handle.write(json.dumps(row) + "\n")
        return path

    def test_fit_produces_a_loadable_calibration_that_separates(self):
        directory = Path(self.temp.name)
        rows = self.write_corpus(directory)
        out = directory / "cal.json"
        receipt = directory / "receipt.json"
        result = subprocess.run(
            [sys.executable, str(TOOLS_DIR / "fit_detector.py"),
             "--rows", str(rows), "--prosedetect", str(self.binary),
             "--out", str(out), "--receipt", str(receipt), "--json", "--iters", "1500"],
            capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        summary = json.loads(result.stdout)
        self.assertEqual(summary["schema"], "model-forge.detector-fit/v1")
        self.assertGreater(summary["metrics"]["auroc"] or 0, 0.8)
        self.assertEqual(summary["counts"]["train"] + summary["counts"]["calibration"] + summary["counts"]["test"], 180)
        self.assertTrue(receipt.is_file())

        # The calibration must satisfy the Go validator when loaded back.
        slop = directory / "slop.txt"
        slop.write_text(synthetic_corpus()[0]["text"], encoding="utf-8")
        scored = subprocess.run([str(self.binary), "score", "--calibration", str(out), "--file", str(slop)],
                                capture_output=True, text=True)
        self.assertEqual(scored.returncode, 0, scored.stderr)
        reading = json.loads(scored.stdout)
        self.assertEqual(reading["reliability"], "fitted")
        self.assertGreater(reading["ai_likelihood"], 0.5)

    def test_threshold_from_full_corpus_sits_above_every_human_row(self):
        directory = Path(self.temp.name)
        rows = self.write_corpus(directory)
        out = directory / "cal.json"
        result = subprocess.run(
            [sys.executable, str(TOOLS_DIR / "fit_detector.py"),
             "--rows", str(rows), "--prosedetect", str(self.binary),
             "--out", str(out), "--json", "--iters", "1500",
             "--threshold-from-full-corpus", "--threshold-margin", "0.05"],
            capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        summary = json.loads(result.stdout)
        self.assertEqual(summary["threshold_rule"], "full-corpus-reference")
        calibration = json.loads(out.read_text())
        flag = calibration["thresholds"]["flag"]
        self.assertGreater(flag, calibration["thresholds"]["human_max"])

        # Every human row must score below the blocking band.
        humans = [row for row in synthetic_corpus() if row["label"] == "human"]
        payload = "".join(json.dumps({"id": row["id"], "text": row["text"]}) + "\n" for row in humans)
        extracted = subprocess.run([str(self.binary), "features", "--jsonl"],
                                   input=payload, capture_output=True, text=True)
        self.assertEqual(extracted.returncode, 0, extracted.stderr)
        weights = {f["name"]: f for f in calibration["features"]}
        for line in extracted.stdout.splitlines():
            if not line.strip():
                continue
            vector = {f["name"]: f["value"] for f in json.loads(line)["vector"]["features"]}
            z = calibration["intercept"] + sum(
                w["weight"] * (vector[name] - w["mean"]) / w["scale"] for name, w in weights.items())
            self.assertLess(1 / (1 + math.exp(-z)), flag)

    def test_fit_is_byte_identical_across_runs(self):
        directory = Path(self.temp.name)
        rows = self.write_corpus(directory)
        first = directory / "a.json"
        second = directory / "b.json"
        for target in (first, second):
            result = subprocess.run(
                [sys.executable, str(TOOLS_DIR / "fit_detector.py"),
                 "--rows", str(rows), "--prosedetect", str(self.binary),
                 "--out", str(target), "--iters", "500"],
                capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(first.read_text(), second.read_text())


if __name__ == "__main__":
    unittest.main()
