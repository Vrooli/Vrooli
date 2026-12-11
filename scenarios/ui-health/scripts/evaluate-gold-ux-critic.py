#!/usr/bin/env python3
"""Score frozen heldout UI Health predictions against private human gold labels.

The CLI accepts only files under a private experience-engineering run. Output contains
aggregate metrics only. Predictions must be complete for every scorable heldout row;
unevaluated rows are explicit abstentions and never silently counted as negatives.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import stat
import struct
import sys
import zlib
from pathlib import Path
from typing import Any

SCHEMA = "ui-health.ex1-gold.v1"
EVALUATION_SCHEMA = "ui-health.ex1-critic-evaluation.v1"
PREDICTION_SCHEMA = "ui-health.ex1-critic-predictions.v1"
SPLIT = "heldout_latest_30pct"
CLASSES = {
    "navigation_crowding", "touch_target", "typography_hierarchy", "spacing_layout",
    "safe_area_chrome", "color_contrast", "visual_polish", "functionality_regression",
    "design_system",
}
GOLD_LABELS = CLASSES | {"no_observed_defect", "uncertain"}
SHA256 = re.compile(r"^[0-9a-f]{64}$")
PRIVATE_RUNS_ROOT = Path.home() / ".vrooli/research/topics/experience-engineering/runs"
MAX_PNG_DECODED_BYTES = 256 * 1024 * 1024


class EvaluationError(ValueError):
    pass


def _no_symlink(path: Path) -> bool:
    absolute = Path(os.path.abspath(path.expanduser()))
    current = Path(absolute.anchor)
    for part in absolute.parts[1:]:
        current /= part
        try:
            if current.is_symlink():
                return False
        except OSError:
            return False
    return True


def _private_file(base: Path, raw: Any, name: str) -> Path:
    if not isinstance(raw, str) or not raw.strip():
        raise EvaluationError(f"{name} must name a private relative file")
    relative = Path(raw)
    if relative.is_absolute() or ".." in relative.parts:
        raise EvaluationError(f"{name} must stay inside the private run directory")
    candidate = base / relative
    if not _no_symlink(candidate):
        raise EvaluationError(f"{name} cannot traverse symlinks")
    resolved = candidate.resolve()
    try:
        private_relative = resolved.relative_to(PRIVATE_RUNS_ROOT.resolve())
    except ValueError as exc:
        raise EvaluationError(f"{name} must stay under a private experience-engineering run") from exc
    if len(private_relative.parts) < 3 or private_relative.parts[1] != "private":
        raise EvaluationError(f"{name} must stay under a private experience-engineering run")
    try:
        resolved.relative_to(base.resolve())
    except ValueError as exc:
        raise EvaluationError(f"{name} resolves outside the private run directory") from exc
    if not resolved.is_file():
        raise EvaluationError(f"{name} is missing")
    if stat.S_IMODE(resolved.stat().st_mode) & 0o077:
        raise EvaluationError("private EX1 files must deny group/world access")
    directory = base.resolve()
    while True:
        if stat.S_IMODE(directory.stat().st_mode) & 0o077:
            raise EvaluationError("private EX1 directories must deny group/world access")
        if directory.name == "private":
            break
        if directory.parent == directory:
            raise EvaluationError("input is outside a private run directory")
        directory = directory.parent
    return resolved


def _jsonl(path: Path, label: str) -> tuple[list[dict[str, Any]], bytes]:
    raw = path.read_bytes()
    rows = []
    for line_number, line in enumerate(raw.splitlines(), 1):
        if not line.strip():
            continue
        try:
            row = json.loads(line)
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            raise EvaluationError(f"{label} has invalid JSONL at line {line_number}") from exc
        if not isinstance(row, dict):
            raise EvaluationError(f"{label} rows must be objects")
        rows.append(row)
    return rows, raw


def _ratio(numerator: int, denominator: int) -> float | None:
    return round(numerator / denominator, 6) if denominator else None


def _is_raster_screenshot(path: Path, content: bytes) -> bool:
    if path.suffix.lower() != ".png" or len(content) < 45 or content[:8] != b"\x89PNG\r\n\x1a\n":
        return False
    offset = 8
    seen_ihdr = seen_plte = seen_idat = seen_iend = False
    idat_closed = False
    width = height = bit_depth = color_type = interlace = 0
    decompressor = zlib.decompressobj()
    decoded = bytearray()
    while offset < len(content):
        if offset + 12 > len(content):
            return False
        length = struct.unpack(">I", content[offset:offset + 4])[0]
        chunk_type = content[offset + 4:offset + 8]
        end = offset + 12 + length
        if end > len(content) or not re.fullmatch(rb"[A-Za-z]{4}", chunk_type):
            return False
        chunk_data = content[offset + 8:offset + 8 + length]
        expected_crc = struct.unpack(">I", content[offset + 8 + length:end])[0]
        if zlib.crc32(chunk_type + chunk_data) & 0xffffffff != expected_crc:
            return False
        if not seen_ihdr:
            if chunk_type != b"IHDR" or length != 13:
                return False
            width, height, bit_depth, color_type, compression, filtering, interlace = struct.unpack(">IIBBBBB", chunk_data)
            if width < 1 or height < 1 or width > 20000 or height > 20000 or compression != 0 or filtering != 0 or interlace not in (0, 1):
                return False
            valid_depths = {0: {1, 2, 4, 8, 16}, 2: {8, 16}, 3: {1, 2, 4, 8}, 4: {8, 16}, 6: {8, 16}}
            if color_type not in valid_depths or bit_depth not in valid_depths[color_type]:
                return False
            seen_ihdr = True
        elif chunk_type == b"IHDR":
            return False
        elif chunk_type == b"PLTE":
            if seen_plte or seen_idat or color_type in (0, 4) or length == 0 or length > 768 or length % 3:
                return False
            seen_plte = True
        elif chunk_type == b"IDAT":
            if idat_closed:
                return False
            seen_idat = True
            try:
                remaining = MAX_PNG_DECODED_BYTES - len(decoded)
                decoded.extend(decompressor.decompress(chunk_data, remaining + 1))
            except zlib.error:
                return False
            if len(decoded) > MAX_PNG_DECODED_BYTES or decompressor.unconsumed_tail:
                return False
        elif chunk_type == b"IEND":
            if length != 0 or not seen_idat or (color_type == 3 and not seen_plte):
                return False
            try:
                remaining = MAX_PNG_DECODED_BYTES - len(decoded)
                decoded.extend(decompressor.flush(remaining + 1))
            except zlib.error:
                return False
            if len(decoded) > MAX_PNG_DECODED_BYTES or not decompressor.eof or decompressor.unused_data or end != len(content):
                return False
            seen_iend = True
            offset = end
            break
        else:
            if seen_idat:
                idat_closed = True
            # Unknown critical chunks cannot be safely interpreted.
            if chunk_type[0] & 0x20 == 0:
                return False
        if seen_idat and chunk_type != b"IDAT":
            idat_closed = True
        offset = end
    if not (seen_ihdr and seen_idat and seen_iend):
        return False
    channels = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[color_type]
    if interlace == 0:
        row_bytes = (width * channels * bit_depth + 7) // 8
        scanlines = [row_bytes] * height
    else:
        passes = ((0, 0, 8, 8), (4, 0, 8, 8), (0, 4, 4, 8), (2, 0, 4, 4),
                  (0, 2, 2, 4), (1, 0, 2, 2), (0, 1, 1, 2))
        scanlines = []
        for x0, y0, dx, dy in passes:
            pass_width = max(0, (width - x0 + dx - 1) // dx)
            pass_height = max(0, (height - y0 + dy - 1) // dy)
            if pass_width and pass_height:
                row_bytes = (pass_width * channels * bit_depth + 7) // 8
                scanlines.extend([row_bytes] * pass_height)
    expected = sum(1 + size for size in scanlines)
    if expected > MAX_PNG_DECODED_BYTES or expected != len(decoded):
        return False
    offset = 0
    for size in scanlines:
        if decoded[offset] > 4:
            return False
        offset += 1 + size
    return True


def score(gold_rows: list[dict[str, Any]], prediction_rows: list[dict[str, Any]],
          metadata: dict[str, Any]) -> dict[str, Any]:
    """Score full heldout rows. No case identifiers or page keys enter the result."""
    if metadata.get("schema") != EVALUATION_SCHEMA:
        raise EvaluationError(f"schema must be {EVALUATION_SCHEMA}")
    engine = metadata.get("engine")
    if not isinstance(engine, dict) or not all(isinstance(engine.get(key), str) and engine[key].strip()
                                              for key in ("name", "build", "configuration_sha256", "profile")):
        raise EvaluationError("engine name, build, profile and configuration digest are required")
    if not SHA256.fullmatch(engine["configuration_sha256"]):
        raise EvaluationError("configuration_sha256 must be a lowercase SHA-256 digest")
    if engine.get("name") == "vision" and not all(isinstance(engine.get(key), str) and engine[key].strip()
                                                    for key in ("model", "prompt_version")):
        raise EvaluationError("vision scoring requires exact model and prompt version")

    gold_by_id: dict[str, dict[str, Any]] = {}
    for row in gold_rows:
        ident = row.get("instance_id")
        labels = row.get("labels")
        if not isinstance(ident, str) or not ident or ident in gold_by_id:
            raise EvaluationError("gold rows need unique instance IDs")
        if not isinstance(labels, list) or not labels or any(label not in GOLD_LABELS for label in labels) or len(set(labels)) != len(labels):
            raise EvaluationError("gold rows need unique supported labels")
        if "uncertain" in labels and len(labels) != 1:
            raise EvaluationError("uncertain cannot be combined with defect labels")
        if "no_observed_defect" in labels and len(labels) != 1:
            raise EvaluationError("no_observed_defect cannot be combined with defect labels")
        gold_by_id[ident] = row

    expected = {ident for ident, row in gold_by_id.items()
                if row.get("split") == SPLIT and row["labels"] != ["uncertain"]}
    # Gold files normally omit split; join predictions against the explicit private
    # heldout ID set supplied by the immutable freeze manifest in metadata.
    heldout = metadata.get("heldout_ids")
    if not isinstance(heldout, list) or not heldout or any(not isinstance(x, str) for x in heldout) or len(set(heldout)) != len(heldout):
        raise EvaluationError("heldout_ids must identify the exact frozen heldout split")
    heldout_set = set(heldout)
    if not heldout_set.issubset(gold_by_id):
        raise EvaluationError("heldout gold labels are incomplete")
    expected = {ident for ident in heldout_set if gold_by_id[ident]["labels"] != ["uncertain"]}

    predictions: dict[str, dict[str, Any]] = {}
    for row in prediction_rows:
        ident = row.get("instance_id")
        if not isinstance(ident, str) or ident not in expected or ident in predictions:
            raise EvaluationError("predictions contain unknown, duplicate, or unscorable IDs")
        if row.get("split") != SPLIT:
            raise EvaluationError("predictions must be explicitly tagged as heldout")
        if not isinstance(row.get("page_key"), str) or not row["page_key"].strip():
            raise EvaluationError("each heldout row needs a private stable page_key")
        if not isinstance(row.get("evaluated"), bool):
            raise EvaluationError("each prediction must explicitly state evaluated true or false")
        if row["evaluated"] and (not isinstance(row.get("evidence_ref"), str) or not row["evidence_ref"].strip()):
            raise EvaluationError("evaluated predictions need a private evidence_ref")
        if row["evaluated"] and (not isinstance(row.get("evidence_sha256"), str) or not SHA256.fullmatch(row["evidence_sha256"])):
            raise EvaluationError("evaluated predictions need an exact screenshot SHA-256 digest")
        categories = row.get("categories")
        if not isinstance(categories, list) or any(item not in CLASSES for item in categories) or len(set(categories)) != len(categories):
            raise EvaluationError("prediction categories must be unique supported classes")
        if not row["evaluated"] and categories:
            raise EvaluationError("abstentions cannot carry predicted categories")
        predictions[ident] = row
    if set(predictions) != expected:
        raise EvaluationError("predictions must cover every scorable heldout gold row exactly once")
    page_evidence: dict[str, tuple[str, str]] = {}
    for row in predictions.values():
        if not row["evaluated"]:
            continue
        binding = (row["evidence_ref"], row["evidence_sha256"])
        page = row["page_key"]
        if page in page_evidence and page_evidence[page] != binding:
            raise EvaluationError("one page_key cannot refer to multiple screenshot evidence files")
        page_evidence[page] = binding

    evaluated_pages: set[str] = set()
    page_truth: dict[str, set[str]] = {}
    page_predictions: dict[str, set[str]] = {}
    counts = {label: {"tp": 0, "fp": 0, "fn": 0} for label in sorted(CLASSES)}
    abstained = 0
    scorable_positive_rows = evaluated_positive_rows = detected_rows = 0
    for ident, prediction in predictions.items():
        truth = set(gold_by_id[ident]["labels"]) & CLASSES
        page_truth.setdefault(prediction["page_key"], set()).update(truth)
        if truth:
            scorable_positive_rows += 1
        if not prediction["evaluated"]:
            abstained += 1
            continue
        page = prediction["page_key"]
        evaluated_pages.add(page)
        page_predictions.setdefault(page, set()).update(prediction["categories"])
        labels = set(gold_by_id[ident]["labels"])
        truth = labels & CLASSES
        if truth:
            evaluated_positive_rows += 1
        guessed = set(prediction["categories"])
        if truth & guessed:
            detected_rows += 1
        for label in CLASSES:
            if label in truth and label in guessed:
                counts[label]["tp"] += 1
            elif label in truth:
                counts[label]["fn"] += 1
            elif label in guessed:
                counts[label]["fp"] += 1

    # False alarms are unique class/page findings, not repeated correction rows.
    false_alarm_pairs = {(page, label)
                         for page, guessed in page_predictions.items()
                         for label in guessed - page_truth.get(page, set())}
    false_alarm_pages = {page for page, _ in false_alarm_pairs}

    per_class = {}
    total_tp = total_fp = total_fn = 0
    for label, values in counts.items():
        tp, fp, fn = values["tp"], values["fp"], values["fn"]
        total_tp += tp
        total_fp += fp
        total_fn += fn
        per_class[label] = {
            "tp": tp, "fp": fp, "fn": fn,
            "recall": _ratio(tp, tp + fn),
            "precision": _ratio(tp, tp + fp),
        }
    return {
        "status": "measured_with_abstentions" if abstained else "measured",
        "engine": {key: engine[key] for key in ("name", "build", "profile", "configuration_sha256", "model", "prompt_version") if key in engine},
        "heldout": {"gold_rows": len(heldout_set), "scorable_rows": len(expected), "evaluated_rows": len(expected) - abstained,
                    "abstentions": abstained, "evaluated_pages": len(evaluated_pages),
                    "scorable_positive_rows": scorable_positive_rows,
                    "evaluated_positive_rows": evaluated_positive_rows,
                    "rows_with_detected_defect": detected_rows,
                    "instance_detection_recall": _ratio(detected_rows, evaluated_positive_rows)},
        "aggregate": {"tp_instances": total_tp, "fp_instances": total_fp, "fn_instances": total_fn,
                      "recall": _ratio(total_tp, total_tp + total_fn),
                      "false_alarm_category_page_pairs": len(false_alarm_pairs),
                      "false_alarm_findings_per_page": _ratio(len(false_alarm_pairs), len(evaluated_pages)),
                      "pages_with_false_alarm_rate": _ratio(len(false_alarm_pages), len(evaluated_pages))},
        "per_class": per_class,
        "limits": ["scored heldout rows only", "recall is conditional on evaluated positive rows", "abstentions are reported separately", "page-level false alarms deduplicate repeated class findings on the same page", "aggregate output contains no row IDs or page keys"],
    }


def run(manifest_path: Path) -> dict[str, Any]:
    if not _no_symlink(manifest_path):
        raise EvaluationError("manifest path cannot traverse symlinks")
    manifest_path = manifest_path.resolve()
    try:
        private_relative = manifest_path.relative_to(PRIVATE_RUNS_ROOT.resolve())
    except ValueError as exc:
        raise EvaluationError("evaluation manifest must stay under a private experience-engineering run") from exc
    if len(private_relative.parts) < 3 or private_relative.parts[1] != "private":
        raise EvaluationError("evaluation manifest must stay under a private experience-engineering run")
    if stat.S_IMODE(manifest_path.stat().st_mode) & 0o077:
        raise EvaluationError("private EX1 evaluation manifest must deny group/world access")
    private_dir = manifest_path.parent
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    if not isinstance(manifest, dict) or manifest.get("schema") != EVALUATION_SCHEMA:
        raise EvaluationError(f"schema must be {EVALUATION_SCHEMA}")
    if manifest.get("prediction_schema") != PREDICTION_SCHEMA:
        raise EvaluationError(f"prediction_schema must be {PREDICTION_SCHEMA}")
    reviewers = manifest.get("human_reviewers")
    adjudicator = manifest.get("human_adjudicator")
    if not isinstance(reviewers, list) or len(reviewers) != 2 or any(not isinstance(x, str) or not x.strip() for x in reviewers) or reviewers[0] == reviewers[1]:
        raise EvaluationError("two distinct human reviewer identities are required")
    if not isinstance(adjudicator, str) or not adjudicator.strip() or adjudicator in reviewers:
        raise EvaluationError("a distinct human adjudicator identity is required")
    corpus_path = _private_file(private_dir, manifest.get("frozen_corpus"), "frozen corpus")
    freeze_path = _private_file(private_dir, manifest.get("freeze_manifest"), "freeze manifest")
    gold_path = _private_file(private_dir, manifest.get("gold_labels"), "gold labels")
    prediction_path = _private_file(private_dir, manifest.get("predictions"), "prediction file")
    engine = manifest.get("engine")
    if not isinstance(engine, dict):
        raise EvaluationError("engine provenance is required")
    configuration_path = _private_file(private_dir, engine.get("configuration_file"), "engine configuration")
    if hashlib.sha256(configuration_path.read_bytes()).hexdigest() != engine.get("configuration_sha256"):
        raise EvaluationError("engine configuration digest does not match its private file")
    freeze = json.loads(freeze_path.read_text(encoding="utf-8"))
    corpus_rows, corpus_raw = _jsonl(corpus_path, "frozen corpus")
    if freeze.get("schema") != SCHEMA or hashlib.sha256(corpus_raw).hexdigest() != freeze.get("freeze_sha256"):
        raise EvaluationError("frozen corpus does not match its immutable freeze manifest")
    source = {}
    for row in corpus_rows:
        ident = row.get("instance_id")
        if not isinstance(ident, str) or not ident or ident in source:
            raise EvaluationError("frozen corpus IDs must be unique and non-empty")
        if row.get("split") not in ("train", SPLIT):
            raise EvaluationError("frozen corpus has an unsupported split")
        source[ident] = row
    if len(source) != freeze.get("rows"):
        raise EvaluationError("frozen corpus row count does not match its freeze manifest")
    heldout_ids = [ident for ident, row in source.items() if row.get("split") == SPLIT]
    if len(heldout_ids) != freeze.get("split_counts", {}).get(SPLIT):
        raise EvaluationError("heldout membership does not match the freeze manifest")
    gold_rows, gold_raw = _jsonl(gold_path, "gold labels")
    gold_hash = hashlib.sha256(gold_raw).hexdigest()
    if manifest.get("gold_labels_sha256") != gold_hash:
        raise EvaluationError("gold-label digest does not match the evaluation manifest")
    gold_ids = set()
    for row in gold_rows:
        ident = row.get("instance_id")
        if not isinstance(ident, str) or ident not in source or ident in gold_ids:
            raise EvaluationError("gold labels contain unknown or duplicate IDs")
        if ident not in source or row.get("split") not in (None, source[ident].get("split")):
            raise EvaluationError("gold labels reference unknown IDs or a changed split")
        labels = row.get("labels")
        if not isinstance(labels, list) or not labels or any(label not in GOLD_LABELS for label in labels) or len(set(labels)) != len(labels):
            raise EvaluationError("gold labels contain unsupported or duplicate categories")
        if row.get("basis") not in ("independent_agreement", "adjudicated"):
            raise EvaluationError("gold labels lack independent review provenance")
        row_reviewers = row.get("reviewers")
        if not isinstance(row_reviewers, list) or len(row_reviewers) != 2 or set(row_reviewers) != set(reviewers):
            raise EvaluationError("gold reviewer provenance does not match the manifest")
        if row["basis"] == "adjudicated" and row.get("adjudicator") != adjudicator:
            raise EvaluationError("gold adjudicator provenance does not match the manifest")
        if row["basis"] == "independent_agreement" and "adjudicator" in row:
            raise EvaluationError("agreement labels cannot claim adjudication")
        gold_ids.add(ident)
        row["split"] = source[ident].get("split")
    if gold_ids != set(source):
        raise EvaluationError("gold labels must cover the complete frozen corpus")
    prediction_rows, prediction_raw = _jsonl(prediction_path, "predictions")
    expected_prediction_hash = manifest.get("predictions_sha256")
    if expected_prediction_hash != hashlib.sha256(prediction_raw).hexdigest():
        raise EvaluationError("prediction digest does not match the evaluation manifest")
    for row in prediction_rows:
        if not row.get("evaluated"):
            continue
        evidence_path = _private_file(private_dir, row.get("evidence_ref"), "screenshot evidence")
        evidence_bytes = evidence_path.read_bytes()
        if not _is_raster_screenshot(evidence_path, evidence_bytes):
            raise EvaluationError("evidence_ref does not contain a complete valid PNG screenshot")
        if hashlib.sha256(evidence_bytes).hexdigest() != row.get("evidence_sha256"):
            raise EvaluationError("screenshot evidence digest does not match its prediction row")
    scoring_metadata = dict(manifest)
    scoring_metadata["heldout_ids"] = heldout_ids
    return score(gold_rows, prediction_rows, scoring_metadata)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path, help="private EX1 evaluation manifest")
    args = parser.parse_args()
    try:
        result = run(args.manifest)
    except (OSError, json.JSONDecodeError, EvaluationError) as exc:
        print(f"UX critic evaluation failed: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
