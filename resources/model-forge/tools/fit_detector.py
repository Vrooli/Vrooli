#!/usr/bin/env python3
"""Fit a calibration for packages/prosedetect from a labeled corpus.

A detector is *data*: the Go engine scores text with a fixed, versioned feature
vector, and this tool learns the weights and thresholds from real human/AI
examples. That is what turns the shipped prior into a measured detector. The
tool never invents labels and never prints corpus text: it reads rows, asks the
prosedetect binary for the feature vector, fits a regularized logistic model on
a group-disjoint train split, picks the operating threshold on a calibration
split at a target false-positive rate, and reports source-grouped metrics on a
held-out test split.

Input rows (JSONL), one per line:

    {"id": "abc", "text": "...", "label": "human"|"ai", "group": "source-1"}

`label` may also be 0 (human) or 1 (ai). `group` bounds leakage: rows that share
a group always land in the same split, so the same source cannot train and test
the model. If a row carries `partition` (train/calibration/test) and you pass
`--use-partition-field`, that assignment is honored and validated instead.

The fit is deterministic: fixed iteration order, fixed learning rate, no
randomness. Rerunning on the same rows produces byte-identical output.

This tool requires the prosedetect binary (build with
`go build ./cmd/prosedetect` in packages/prosedetect, or set PROSEDETECT_BIN).
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import shutil
import subprocess
import sys
from pathlib import Path

FEATURE_VERSION = "prosedetect-features/v1"
CALIBRATION_SCHEMA = "prosedetect-calibration/v1"
PARTITIONS = ("train", "calibration", "test")


class FitError(RuntimeError):
    """A user-facing fitting-contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Fit a prosedetect calibration")
    parser.add_argument("--rows", action="append", required=True, help="labeled JSONL (repeatable)")
    parser.add_argument("--prosedetect", default=os.environ.get("PROSEDETECT_BIN", ""),
                        help="path to the prosedetect binary (else PROSEDETECT_BIN or PATH)")
    parser.add_argument("--out", required=True, help="calibration JSON output")
    parser.add_argument("--receipt", default="", help="metrics receipt JSON output")
    parser.add_argument("--id", default="prosedetect-fitted")
    parser.add_argument("--salt", default="prosedetect", help="split salt; change it to reshuffle group assignment")
    parser.add_argument("--ratios", default="0.7,0.15,0.15", help="train,calibration,test fractions")
    parser.add_argument("--use-partition-field", action="store_true")
    parser.add_argument("--target-fpr", type=float, default=0.01)
    parser.add_argument("--human-band-fpr", type=float, default=0.05,
                        help="share of human docs allowed above the human_max cutoff")
    parser.add_argument("--threshold-from-full-corpus", action="store_true",
                        help="set thresholds from every human row in the corpus (reference-corpus rule) "
                             "instead of only the calibration split")
    parser.add_argument("--threshold-margin", type=float, default=0.05,
                        help="margin above the highest human score when --threshold-from-full-corpus is set")
    parser.add_argument("--min-words", type=int, default=0, help="drop training rows shorter than this")
    parser.add_argument("--inference-min-words", type=int, default=40, help="min_words stored in the calibration")
    parser.add_argument("--l2", type=float, default=1.0)
    parser.add_argument("--lr", type=float, default=0.2)
    parser.add_argument("--iters", type=int, default=3000)
    parser.add_argument("--observed-at", default="")
    parser.add_argument("--note", action="append", default=[],
                        help="extra note recorded in the calibration (repeatable)")
    parser.add_argument("--json", action="store_true")
    return parser.parse_args(argv)


def read_rows(paths: list[str]) -> list[dict]:
    rows: list[dict] = []
    for raw in paths:
        path = Path(raw)
        if not path.is_file():
            raise FitError(f"rows file does not exist: {path}")
        with path.open("r", encoding="utf-8") as handle:
            for number, line in enumerate(handle, start=1):
                line = line.strip()
                if not line:
                    continue
                try:
                    row = json.loads(line)
                except json.JSONDecodeError as exc:
                    raise FitError(f"{path}:{number}: invalid JSON: {exc}") from exc
                rows.append(validate_row(row, f"{path}:{number}"))
    if not rows:
        raise FitError("no rows read")
    return rows


def validate_row(row: dict, where: str) -> dict:
    if not isinstance(row, dict):
        raise FitError(f"{where}: row must be an object")
    text = row.get("text")
    if not isinstance(text, str) or not text.strip():
        raise FitError(f"{where}: row needs non-empty text")
    label = row.get("label")
    if label in (1, "1", "ai", "AI", True):
        label = 1
    elif label in (0, "0", "human", "Human", False):
        label = 0
    else:
        raise FitError(f"{where}: label must be human/ai or 0/1")
    group = row.get("group")
    if group is None:
        group = row.get("id")
    if group is None:
        raise FitError(f"{where}: row needs a group (or id)")
    out = {"id": str(row.get("id", where)), "text": text, "label": label, "group": str(group)}
    if "partition" in row:
        if row["partition"] not in PARTITIONS:
            raise FitError(f"{where}: partition must be one of {PARTITIONS}")
        out["partition"] = row["partition"]
    return out


def assign_partitions(rows: list[dict], salt: str, ratios: tuple[float, float, float],
                      use_field: bool) -> dict[str, str]:
    if use_field:
        for row in rows:
            if "partition" not in row:
                raise FitError("--use-partition-field set but a row has no partition")
        return {row["id"]: row["partition"] for row in rows}
    train, calibration, _ = ratios
    assigned: dict[str, str] = {}
    for row in rows:
        digest = hashlib.sha256(f"{salt}:{row['group']}".encode("utf-8")).digest()
        frac = int.from_bytes(digest[:8], "big") / float(1 << 64)
        if frac < train:
            assigned[row["id"]] = "train"
        elif frac < train + calibration:
            assigned[row["id"]] = "calibration"
        else:
            assigned[row["id"]] = "test"
    return assigned


def parse_ratios(spec: str) -> tuple[float, float, float]:
    parts = [part.strip() for part in spec.split(",")]
    if len(parts) != 3:
        raise FitError("--ratios must be three comma-separated numbers")
    values = tuple(float(part) for part in parts)
    if any(value < 0 for value in values) or abs(sum(values) - 1.0) > 1e-6:
        raise FitError("--ratios must be non-negative and sum to 1")
    return values  # type: ignore[return-value]


def resolve_binary(explicit: str) -> str:
    if explicit:
        return explicit
    found = shutil.which("prosedetect")
    if found:
        return found
    raise FitError(
        "prosedetect binary not found; build it (go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect) "
        "or set PROSEDETECT_BIN / --prosedetect"
    )


def extract_features(binary: str, rows: list[dict]) -> tuple[list[str], dict[str, dict[str, float]]]:
    payload = "".join(json.dumps({"id": row["id"], "text": row["text"]}) + "\n" for row in rows)
    proc = subprocess.run([binary, "features", "--jsonl"], input=payload, capture_output=True, text=True)
    if proc.returncode != 0:
        raise FitError(f"prosedetect features failed: {proc.stderr.strip()}")
    order: list[str] = []
    vectors: dict[str, dict[str, float]] = {}
    for line in proc.stdout.splitlines():
        line = line.strip()
        if not line:
            continue
        record = json.loads(line)
        vector = record["vector"]
        if vector["version"] != FEATURE_VERSION:
            raise FitError(f"feature version mismatch: {vector['version']} != {FEATURE_VERSION}")
        names = [feature["name"] for feature in vector["features"]]
        if not order:
            order = names
        elif names != order:
            raise FitError("feature order changed between rows")
        vectors[record["id"]] = {feature["name"]: float(feature["value"]) for feature in vector["features"]}
    missing = [row["id"] for row in rows if row["id"] not in vectors]
    if missing:
        raise FitError(f"prosedetect returned no vector for {len(missing)} row(s)")
    return order, vectors


def fit_logistic(design: list[list[float]], labels: list[int], l2: float, lr: float, iters: int) -> tuple[list[float], float]:
    if not design:
        raise FitError("no training rows")
    dimension = len(design[0])
    weights = [0.0] * dimension
    intercept = 0.0
    count = len(design)
    for _ in range(iters):
        grad_w = [0.0] * dimension
        grad_b = 0.0
        for features, label in zip(design, labels):
            z = intercept
            for weight, value in zip(weights, features):
                z += weight * value
            error = sigmoid(z) - label
            for j in range(dimension):
                grad_w[j] += error * features[j]
            grad_b += error
        for j in range(dimension):
            weights[j] -= lr * (grad_w[j] / count + l2 * weights[j] / count)
        intercept -= lr * grad_b / count
    return weights, intercept


def sigmoid(z: float) -> float:
    if z >= 0:
        return 1.0 / (1.0 + math.exp(-z))
    exp = math.exp(z)
    return exp / (1.0 + exp)


def standardize(rows: list[list[float]]) -> tuple[list[float], list[float], list[list[float]]]:
    dimension = len(rows[0])
    count = len(rows)
    means = [sum(row[j] for row in rows) / count for j in range(dimension)]
    scales = []
    for j in range(dimension):
        variance = sum((row[j] - means[j]) ** 2 for row in rows) / count
        std = math.sqrt(variance)
        scales.append(std if std > 1e-9 else 1.0)
    design = [[(row[j] - means[j]) / scales[j] for j in range(dimension)] for row in rows]
    # A constant feature standardizes to zeros; keep it that way so it cannot take weight.
    for j in range(dimension):
        if scales[j] == 1.0 and all(abs(row[j] - means[j]) < 1e-9 for row in rows):
            for row in design:
                row[j] = 0.0
    return means, scales, design


def auroc(scores: list[float], labels: list[int]) -> float | None:
    positives = sum(labels)
    negatives = len(labels) - positives
    if positives == 0 or negatives == 0:
        return None
    order = sorted(range(len(scores)), key=lambda i: scores[i])
    ranks = [0.0] * len(scores)
    i = 0
    while i < len(order):
        j = i
        while j + 1 < len(order) and scores[order[j + 1]] == scores[order[i]]:
            j += 1
        average = (i + j) / 2.0 + 1.0
        for k in range(i, j + 1):
            ranks[order[k]] = average
        i = j + 1
    rank_sum = sum(ranks[i] for i in range(len(scores)) if labels[i] == 1)
    return (rank_sum - positives * (positives + 1) / 2.0) / (positives * negatives)


def threshold_at_fpr(negative_scores: list[float], target_fpr: float) -> float:
    if not negative_scores:
        raise FitError("no calibration negatives to set a threshold")
    ranked = sorted(negative_scores, reverse=True)
    allowed = int(len(ranked) * target_fpr)
    if allowed <= 0:
        return min(1.0, ranked[0] + 1e-9)
    if allowed >= len(ranked):
        return ranked[-1]
    # Negatives with score >= threshold are exactly `allowed`, so FPR <= target.
    return ranked[allowed - 1] + 1e-9


def evaluate(scores: list[float], labels: list[int], threshold: float) -> dict:
    tp = fp = fn = tn = 0
    for score, label in zip(scores, labels):
        positive = score >= threshold
        if label == 1:
            tp += positive
            fn += not positive
        else:
            fp += positive
            tn += not positive
    precision = tp / (tp + fp) if tp + fp else None
    recall = tp / (tp + fn) if tp + fn else None
    f1 = (2 * precision * recall / (precision + recall)) if precision and recall else None
    return {
        "threshold": round(threshold, 6),
        "count": len(scores),
        "positives": sum(labels),
        "negatives": len(labels) - sum(labels),
        "true_positive": tp,
        "false_positive": fp,
        "false_negative": fn,
        "true_negative": tn,
        "precision": round(precision, 4) if precision is not None else None,
        "recall": round(recall, 4) if recall is not None else None,
        "f1": round(f1, 4) if f1 is not None else None,
        "fpr": round(fp / (fp + tn), 6) if fp + tn else None,
        "auroc": None,
    }


def build_calibration(order, means, scales, weights, intercept, thresholds, args, corpus_digest, counts) -> dict:
    features = [
        {"name": name, "mean": round(means[j], 6), "scale": round(scales[j], 6), "weight": round(weights[j], 6)}
        for j, name in enumerate(order)
    ]
    body = {
        "schema": CALIBRATION_SCHEMA,
        "id": args.id,
        "feature_version": FEATURE_VERSION,
        "reliability": "fitted",
        "min_words": args.inference_min_words,
        "intercept": round(intercept, 6),
        "features": features,
        "thresholds": {key: round(value, 6) for key, value in thresholds.items()},
        "target_fpr": args.target_fpr,
        "provenance": {
            "source_kind": "corpus",
            "source": f"{counts['train']} train / {counts['calibration']} calibration / {counts['test']} test labeled documents; rows {corpus_digest}",
            "confidence": "high",
            "observed_at": args.observed_at,
        },
        "notes": [
            "Fitted by resources/model-forge/tools/fit_detector.py on a group-disjoint labeled corpus.",
            "thresholds.flag is the detection operating point at the target false-positive rate on the calibration split."
            if not args.threshold_from_full_corpus else
            "thresholds.flag is the reference-corpus operating point: above every human document in the corpus by "
            f"the --threshold-margin ({args.threshold_margin}); thresholds.human_max is the human-band false-positive rate "
            "on the whole human class.",
        ],
    }
    body["notes"].extend(args.note)
    revision = hashlib.sha256(json.dumps(
        {"feature_version": FEATURE_VERSION, "intercept": body["intercept"], "features": features,
         "thresholds": body["thresholds"]},
        sort_keys=True, separators=(",", ":")).encode("utf-8")).hexdigest()
    body["revision"] = revision
    return body


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    if not (0 < args.target_fpr < 1):
        raise FitError("--target-fpr must be in (0,1)")
    if not (0 < args.human_band_fpr < 1):
        raise FitError("--human-band-fpr must be in (0,1)")
    binary = resolve_binary(args.prosedetect)
    ratios = parse_ratios(args.ratios)
    rows = read_rows(args.rows)
    if args.min_words > 0:
        rows = [row for row in rows if len(row["text"].split()) >= args.min_words]
        if not rows:
            raise FitError("--min-words removed every row")
    partitions = assign_partitions(rows, args.salt, ratios, args.use_partition_field)
    for row in rows:
        row["partition"] = partitions[row["id"]]

    order, vectors = extract_features(binary, rows)
    buckets = {"train": [], "calibration": [], "test": []}
    for row in rows:
        buckets[row["partition"]].append(row)
    if not buckets["train"]:
        raise FitError("train split is empty; add rows or change --ratios/--salt")
    if not buckets["calibration"]:
        raise FitError("calibration split is empty; it sets the threshold")

    def design_of(partition: str) -> list[list[float]]:
        return [[vectors[row["id"]][name] for name in order] for row in buckets[partition]]

    means, scales, train_design = standardize(design_of("train"))
    train_labels = [row["label"] for row in buckets["train"]]
    weights, intercept = fit_logistic(train_design, train_labels, args.l2, args.lr, args.iters)

    def score_rows(selected: list[dict]) -> tuple[list[float], list[int]]:
        scores, labels = [], []
        for row in selected:
            z = intercept + sum(weights[j] * (vectors[row["id"]][name] - means[j]) / scales[j] for j, name in enumerate(order))
            scores.append(sigmoid(z))
            labels.append(row["label"])
        return scores, labels

    def scores_of(partition: str) -> tuple[list[float], list[int]]:
        return score_rows(buckets[partition])

    if args.threshold_from_full_corpus:
        # Reference-corpus rule: place the blocking band above every human
        # document in the whole corpus, not just the calibration split. A small
        # calibration split can miss a genre that scores high (for example
        # cover letters), which would make the operating point swing run to run
        # and flag human documents the corpus already contains.
        all_scores, all_labels = score_rows(rows)
        negatives = [s for s, label in zip(all_scores, all_labels) if label == 0]
        if not negatives:
            raise FitError("--threshold-from-full-corpus needs at least one human row")
        flag = min(0.999999, max(negatives) + args.threshold_margin)
        human_max = threshold_at_fpr(negatives, args.human_band_fpr)
        human_max = min(human_max, flag - 1e-6)
    else:
        calibration_scores, calibration_labels = scores_of("calibration")
        calibration_negatives = [s for s, label in zip(calibration_scores, calibration_labels) if label == 0]
        flag = threshold_at_fpr(calibration_negatives, args.target_fpr)
        human_max = threshold_at_fpr(calibration_negatives, args.human_band_fpr)
        human_max = min(human_max, flag - 1e-6)
    if human_max < 0:
        human_max = 0.0
    if not human_max < flag <= 1.0:
        raise FitError("could not derive ordered thresholds; the corpus or calibration split is too small")
    thresholds = {"human_max": max(0.0, human_max), "ai_min": flag, "flag": flag}

    evaluation_partition = "test" if buckets["test"] else "calibration"
    eval_scores, eval_labels = scores_of(evaluation_partition)
    report = evaluate(eval_scores, eval_labels, flag)
    report["auroc"] = auroc(eval_scores, eval_labels)
    report["evaluated_on"] = evaluation_partition

    corpus_digest = hashlib.sha256(
        "".join(sorted(hashlib.sha256(row["text"].encode("utf-8")).hexdigest() for row in rows)).encode("utf-8")
    ).hexdigest()[:16]
    counts = {name: len(bucket) for name, bucket in buckets.items()}
    calibration = build_calibration(order, means, scales, weights, intercept, thresholds, args, corpus_digest, counts)

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(calibration, indent=2, sort_keys=True) + "\n", encoding="utf-8")

    summary = {
        "schema": "model-forge.detector-fit/v1",
        "calibration": str(out),
        "revision": calibration["revision"],
        "counts": counts,
        "thresholds": calibration["thresholds"],
        "target_fpr": args.target_fpr,
        "threshold_rule": "full-corpus-reference" if args.threshold_from_full_corpus else "calibration-split",
        "metrics": report,
        "next": f"prosedetect score --calibration {out} --file draft.txt",
    }
    if args.receipt:
        receipt = Path(args.receipt)
        receipt.parent.mkdir(parents=True, exist_ok=True)
        receipt.write_text(json.dumps(summary, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True))
    else:
        metrics = report
        print(f"calibration {out} (revision {calibration['revision'][:12]})")
        print(f"  splits: train {counts['train']} · calibration {counts['calibration']} · test {counts['test']}")
        if args.threshold_from_full_corpus:
            print(f"  flag @ human-max + {args.threshold_margin} = {thresholds['flag']:.4f}; human_max = {thresholds['human_max']:.4f}")
        else:
            print(f"  flag @ {args.target_fpr:.0%} FPR = {thresholds['flag']:.4f}; human_max = {thresholds['human_max']:.4f}")
        print(f"  on {report['evaluated_on']}: auroc={metrics['auroc']} recall={metrics['recall']} "
              f"fpr={metrics['fpr']} precision={metrics['precision']} f1={metrics['f1']}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except FitError as error:
        print(f"fit_detector: {error}", file=sys.stderr)
        raise SystemExit(1)
