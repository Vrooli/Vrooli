#!/usr/bin/env python3
"""Validate the retained LV3 production-gate report as a media-phase consumer.

This is an LV3-owned consumer implementation for a future registered Test Genie
phase. It is deliberately read-only: it validates report fields, exact hashes,
and retained receipts, and optionally writes one hash-bound consumer receipt.
It does not register or impersonate a Test Genie phase.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
from datetime import datetime, timezone
from pathlib import Path


MASTER_SHA256 = "8c851ccf2398d158da819cbc37780bc5a27c0e539e244bb4525fc1b7676c12c5"
EXPECTED_COMPOSED = {
    "full-matrix-index-clean": (),
    "full-matrix-index-temporal-flicker": ("temporal-flicker",),
    "full-matrix-index-text-entrance": ("text-entrance",),
    "full-matrix-index-qr-missing": ("qr",),
    "cut-rate-composed-gate-index-cut-rate-clean": (),
    "cut-rate-composed-gate-index-cut-rate-planted": ("cut-rate",),
    "channel-contract-extension-index-channel-contract-clean": (),
    "channel-contract-extension-index-channel-contract-planted": ("channel-cut",),
    "corpus-index-clean": (),
    "corpus-index-planted": ("transient-frame", "seam-jump-db"),
}
EXPECTED_AUDIO = {
    "clean-control": (),
    "planted-seam-jump": ("seam-jump-db",),
    "planted-loop": ("loop-similarity",),
    "planted-channel-dropout": ("channel-cut",),
    "planted-low-loudness": ("lufs",),
    "planted-true-peak": ("true-peak-dbtp",),
}
EXPECTED_SCORE_A_RESULTS = {
    "transient-frame": "fail",
    "temporal-flicker": "fail",
    "text-entrance": "fail",
    "audio-and-plan-quality": "fail",
    "qr": "pass",
    "source-stability": "pass",
}
EXPECTED_SCORE_A_TEMPORAL_INTERVALS = (
    (5.933333, 7.100000), (9.933333, 11.100000),
    (18.133333, 19.233333), (28.000000, 29.966667),
    (30.166667, 31.466667), (36.033333, 37.133333),
    (41.933333, 42.966667), (45.366667, 47.333333),
    (48.933333, 50.033333), (56.066667, 57.166667),
    (64.066667, 65.233333), (76.066667, 77.166667),
    (88.333333, 89.366667), (98.233333, 99.233333),
)
EXPECTED_SCORE_A_TEMPORAL_WINDOW_COUNT = 79


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def load_json(path: Path) -> dict:
    return json.loads(path.read_text())


def check_hash(path_text: str, expected_hash: str, label: str, errors: list[str],
               evidence_root: Path) -> Path | None:
    path = Path(path_text)
    if not path.is_absolute():
        path = evidence_root / path
    if not path.is_file():
        errors.append(f"{label}: missing retained file {path}")
        return None
    actual = sha256(path)
    if actual != expected_hash:
        errors.append(f"{label}: SHA-256 mismatch {actual} != {expected_hash}")
    return path


def failed_gates(results: dict) -> set[str]:
    return {name for name, status in results.items() if status == "fail"}


def check_composed(item: dict, expected_gates: tuple[str, ...], errors: list[str],
                   evidence_root: Path) -> None:
    label = item.get("case", "<unknown composed case>")
    declared = tuple(item.get("expected_failed_gates", ()))
    if declared != expected_gates:
        errors.append(f"{label}: expected-gate declaration {declared} != consumer contract {expected_gates}")
    expected_exit = 0 if not expected_gates else 2
    if item.get("exit_code") != expected_exit or item.get("expected_exit_code") != expected_exit:
        errors.append(f"{label}: exit result does not match expected {expected_exit}")

    results = item.get("results", {})
    top_level_failures = failed_gates(results)
    direct = {gate for gate in expected_gates if gate in results}
    needs_audio_plan_failure = any(gate not in results for gate in expected_gates)
    expected_top_level = direct | ({"audio-and-plan-quality"} if needs_audio_plan_failure else set())
    if top_level_failures != expected_top_level:
        errors.append(f"{label}: top-level failures {sorted(top_level_failures)} != {sorted(expected_top_level)}")
    if any(status not in ("pass", "not-applicable") for key, status in results.items()
           if key not in expected_top_level):
        errors.append(f"{label}: unexpected non-passing gate result {results}")
    if item.get("status") != "pass":
        errors.append(f"{label}: producer case status is {item.get('status')!r}")

    receipt_path = check_hash(item.get("receipt", ""), item.get("receipt_sha256", ""),
                              f"{label} receipt", errors, evidence_root)
    for field, hash_field in (("corpus_index", "corpus_index_sha256"),
                              ("export", "export_sha256"), ("plan", "plan_sha256"),
                              ("cues", "cues_sha256"), ("stdout", "stdout_sha256"),
                              ("stderr", "stderr_sha256")):
        check_hash(item.get(field, ""), item.get(hash_field, ""), f"{label} {field}", errors,
                   evidence_root)

    if receipt_path is not None:
        try:
            actual_receipt = load_json(receipt_path)
            if actual_receipt.get("results") != results:
                errors.append(f"{label}: retained receipt findings differ from report")
        except (OSError, json.JSONDecodeError) as exc:
            errors.append(f"{label}: cannot parse retained production receipt: {exc}")
        if needs_audio_plan_failure:
            subreceipt_path = receipt_path.parent / "audio-and-plan-quality.json"
            if not subreceipt_path.is_file():
                errors.append(f"{label}: missing audio-and-plan-quality subreceipt")
            else:
                try:
                    subreceipt = load_json(subreceipt_path)
                    got = {row.get("gate") for row in subreceipt.get("findings", [])
                           if row.get("status") == "fail"}
                    expected_subgates = {gate for gate in expected_gates if gate not in results}
                    if got != expected_subgates:
                        errors.append(f"{label}: subgate findings {sorted(got)} != {sorted(expected_subgates)}")
                except (OSError, json.JSONDecodeError) as exc:
                    errors.append(f"{label}: cannot parse subgate receipt: {exc}")


def check_audio(item: dict, expected_findings: tuple[str, ...], errors: list[str],
                evidence_root: Path) -> None:
    label = item.get("case", "<unknown audio case>")
    actual = tuple(row.get("gate") for row in item.get("findings", []) if row.get("status") == "fail")
    if actual != expected_findings:
        errors.append(f"audio {label}: findings {actual} != consumer contract {expected_findings}")
    expected_exit = 0 if not expected_findings else 2
    if item.get("exit_code") != expected_exit or item.get("expected_exit_code") != expected_exit:
        errors.append(f"audio {label}: exit result does not match expected {expected_exit}")
    if item.get("status") != "pass":
        errors.append(f"audio {label}: producer case status is {item.get('status')!r}")
    for field, hash_field in (("corpus_index", "corpus_index_sha256"),
                              ("fixture", "fixture_sha256"), ("plan", "plan_sha256"),
                              ("receipt", "receipt_sha256"), ("stdout", "stdout_sha256"),
                              ("stderr", "stderr_sha256")):
        check_hash(item.get(field, ""), item.get(hash_field, ""), f"audio {label} {field}", errors,
                   evidence_root)
    audio_receipt = Path(item.get("receipt", ""))
    if not audio_receipt.is_absolute():
        audio_receipt = evidence_root / audio_receipt
    if audio_receipt.is_file():
        try:
            actual_receipt = load_json(audio_receipt)
            actual_findings = tuple(row.get("gate") for row in actual_receipt.get("findings", [])
                                    if row.get("status") == "fail")
            if actual_findings != expected_findings:
                errors.append(f"audio {label}: retained receipt findings {actual_findings} "
                              f"!= consumer contract {expected_findings}")
            expected_status = "pass" if not expected_findings else "fail"
            if actual_receipt.get("status") != expected_status:
                errors.append(f"audio {label}: retained receipt status {actual_receipt.get('status')!r} "
                              f"!= {expected_status!r}")
        except (OSError, json.JSONDecodeError) as exc:
            errors.append(f"audio {label}: cannot parse retained receipt: {exc}")


def validate(report_path: Path, evidence_root: Path) -> dict:
    errors: list[str] = []
    report = load_json(report_path)
    if report.get("schema") != "launch-video/test-genie-production-gate-underlying-path/v1":
        errors.append(f"unsupported report schema {report.get('schema')!r}")
    if report.get("summary", {}).get("verdict") != "pass" or report.get("summary", {}).get("failures"):
        errors.append("producer summary is not a clean pass")
    for name, expected_hash in report.get("implementation_sha256", {}).items():
        implementation = Path(__file__).resolve().parent / name
        if not implementation.is_file() or sha256(implementation) != expected_hash:
            errors.append(f"implementation source hash drift: {name}")

    composed = report.get("synthetic_cases", [])
    by_name = {item.get("case"): item for item in composed}
    if len(composed) != len(EXPECTED_COMPOSED) or set(by_name) != set(EXPECTED_COMPOSED):
        errors.append(f"composed case inventory differs: got {sorted(by_name)}")
    composed_passed = 0
    for name, expected_gates in EXPECTED_COMPOSED.items():
        if name in by_name:
            before = len(errors)
            check_composed(by_name[name], expected_gates, errors, evidence_root)
            if len(errors) == before:
                composed_passed += 1
    summary = report.get("summary", {})
    if (summary.get("synthetic_case_count"), summary.get("synthetic_cases_passed"),
            summary.get("synthetic_cases_failed")) != (10, 10, 0):
        errors.append("composed summary is not exactly 10/10 passed and zero failed")

    audio = report.get("decoded_audio_cases", [])
    audio_by_name = {item.get("case"): item for item in audio}
    if len(audio) != len(EXPECTED_AUDIO) or set(audio_by_name) != set(EXPECTED_AUDIO):
        errors.append(f"decoded-audio case inventory differs: got {sorted(audio_by_name)}")
    audio_passed = 0
    for name, expected_findings in EXPECTED_AUDIO.items():
        if name in audio_by_name:
            before = len(errors)
            check_audio(audio_by_name[name], expected_findings, errors, evidence_root)
            if len(errors) == before:
                audio_passed += 1
    if (summary.get("decoded_audio_case_count"), summary.get("decoded_audio_cases_passed")) != (6, 6):
        errors.append("decoded-audio summary is not exactly 6/6 passed")

    score_a = report.get("score_a", {})
    if not summary.get("score_a_ran") or score_a.get("master_sha256") != MASTER_SHA256:
        errors.append("score-A was missing or its immutable master hash changed")
    if score_a.get("results") != EXPECTED_SCORE_A_RESULTS or score_a.get("exit_code") != 2:
        errors.append("score-A current gate statuses/exit differ from the explicit expected result")
    detections = score_a.get("transient_detections", [])
    if not any(item.get("frame") == 1641 and item.get("timestamp_seconds") == 54.7
               for item in detections):
        errors.append("score-A transient inventory no longer contains frame 1641 at 54.700s")
    if score_a.get("temporal_event_count") != 14:
        errors.append("score-A temporal interval count changed from the retained 14-group scan")
    audio_findings = {item.get("gate") for item in score_a.get("audio_plan_findings", [])
                      if item.get("status") == "fail"}
    if audio_findings != {"lufs", "seam-jump-db"}:
        errors.append(f"score-A audio/plan findings changed: {sorted(audio_findings)}")
    for field, hash_field in (("master", "master_sha256"), ("plan", "plan_sha256"),
                              ("cues", "cues_sha256"), ("receipt", "receipt_sha256"),
                              ("stdout", "stdout_sha256"), ("stderr", "stderr_sha256")):
        check_hash(score_a.get(field, ""), score_a.get(hash_field, ""), f"score-A {field}", errors,
                   evidence_root)

    score_subreceipt_hashes = {}
    score_a_temporal_events = []
    score_a_temporal_windows = []
    main_score_receipt = Path(score_a.get("receipt", ""))
    if main_score_receipt.is_file():
        subroot = main_score_receipt.parent
        subchecks = {
            "transient-frame.json": lambda body: body.get("detections") == detections,
            "temporal-flicker.json": lambda body: (
                body.get("events") == score_a.get("temporal_events")
                and body.get("windows") == score_a.get("temporal_windows")
            ),
            "text-entrance.json": lambda body: body.get("cues") == score_a.get("text_cues"),
            "audio-and-plan-quality.json": lambda body: body.get("findings") == score_a.get("audio_plan_findings"),
        }
        for filename, matches_report in subchecks.items():
            path = subroot / filename
            if not path.is_file():
                errors.append(f"score-A subreceipt missing: {filename}")
                continue
            try:
                body = load_json(path)
                if not matches_report(body):
                    errors.append(f"score-A subreceipt disagrees with report: {filename}")
                score_subreceipt_hashes[filename] = sha256(path)
                if filename == "temporal-flicker.json":
                    score_a_temporal_events = body.get("events", [])
                    score_a_temporal_windows = body.get("windows", [])
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"score-A subreceipt unreadable {filename}: {exc}")
    temporal_intervals = tuple((event.get("start_seconds"), event.get("end_seconds"))
                               for event in score_a_temporal_events)
    if score_a.get("temporal_events") != score_a_temporal_events:
        errors.append("score-A timestamp inventory is absent or differs from its retained temporal receipt")
    if score_a.get("temporal_receipt_sha256"):
        temporal_receipt = main_score_receipt.parent / "temporal-flicker.json" if main_score_receipt.is_file() else None
        if temporal_receipt is None or not temporal_receipt.is_file() or sha256(temporal_receipt) != score_a["temporal_receipt_sha256"]:
            errors.append("score-A temporal receipt hash differs from the producer report")
    else:
        errors.append("score-A producer report is missing the temporal receipt SHA-256")
    if temporal_intervals != EXPECTED_SCORE_A_TEMPORAL_INTERVALS:
        errors.append("score-A temporal-flicker timestamp inventory differs from the retained 14 intervals")
    if (score_a.get("temporal_window_count") != EXPECTED_SCORE_A_TEMPORAL_WINDOW_COUNT
            or len(score_a_temporal_windows) != EXPECTED_SCORE_A_TEMPORAL_WINDOW_COUNT):
        errors.append("score-A temporal window inventory is not the retained 79-window scan")
    if score_a.get("temporal_windows") != score_a_temporal_windows:
        errors.append("score-A window-by-window timestamps differ from the retained temporal receipt")

    if report.get("fixture_separation") != "all synthetic cases are separate from exact score-A master run":
        errors.append("synthetic/score-A separation statement missing")
    return {
        "schema": "launch-video/lv3-production-gate-consumer-result/v1",
        "consumed_report": str(report_path.resolve()),
        "consumed_report_sha256": sha256(report_path),
        "master_sha256": score_a.get("master_sha256"),
        "consumer_source_sha256": sha256(Path(__file__).resolve()),
        "composed_cases": {"expected": 10, "passed": composed_passed},
        "decoded_audio_cases": {"expected": 6, "passed": audio_passed},
        "score_a_results": score_a.get("results"),
        "score_a_transient_detections": detections,
        "score_a_temporal_event_count": score_a.get("temporal_event_count"),
        "score_a_temporal_events": score_a_temporal_events,
        "score_a_temporal_window_count": len(score_a_temporal_windows),
        "score_a_temporal_windows": score_a_temporal_windows,
        "score_a_subreceipt_sha256": score_subreceipt_hashes,
        "fixture_separation": report.get("fixture_separation"),
        "errors": errors,
        "verdict": "pass" if not errors else "fail",
        "validated_at": datetime.now(timezone.utc).isoformat(),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", type=Path, help="retained production-gate-test-report.json")
    parser.add_argument("--evidence-root", type=Path,
                        help="canonical run evidence root for relative corpus-index paths; defaults to report grandparent")
    parser.add_argument("--out", type=Path, help="optional path for the hash-bound consumer result JSON")
    args = parser.parse_args()
    report = args.report.resolve()
    evidence_root = (args.evidence_root or report.parent.parent).resolve()
    result = validate(report, evidence_root)
    rendered = json.dumps(result, indent=2) + "\n"
    if args.out:
        args.out.parent.mkdir(parents=True, exist_ok=True)
        args.out.write_text(rendered)
    sys.stdout.write(rendered)
    return 0 if result["verdict"] == "pass" else 2


if __name__ == "__main__":
    raise SystemExit(main())
