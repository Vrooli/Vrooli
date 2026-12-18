"""Executable LV3 production-path matrix replay.

Run with a fresh receipt directory:
  LV3_RUN_ROOT=/home/matthalloran8/.vrooli/research/topics/launch-video/runs/steward-engine-o5-20261124 \
    python3 test_production_gate_corpus.py --output-dir /path/to/fresh-output-directory

The synthetic corpus and score-A master are intentionally recorded as separate
sections in the resulting receipt.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import pwd
import subprocess
import sys
import unittest
from datetime import datetime, timezone
from pathlib import Path


_output_args = argparse.ArgumentParser(add_help=False)
_output_args.add_argument("--output-dir", type=Path)
_output_args.add_argument("--run-root", type=Path)
_output_args.add_argument("--compact-evidence", action="store_true")
_output_args.add_argument("--score-a-root", type=Path)
_parsed_output_args, _remaining_args = _output_args.parse_known_args()
if (_parsed_output_args.output_dir is not None or _parsed_output_args.run_root is not None
        or _parsed_output_args.compact_evidence or _parsed_output_args.score_a_root is not None):
    # Test Genie evidence producers pass the run evidence root and server-owned,
    # per-run output directory as literal argv values. Strip them before
    # unittest parses its arguments.
    sys.argv = [sys.argv[0], *_remaining_args]

SCRIPT_DIR = Path(__file__).resolve().parent
RUN_ROOT = Path(str(_parsed_output_args.run_root or os.environ.get(
    "LV3_RUN_ROOT", str(Path.home() / ".vrooli/research/topics/launch-video/runs/steward-engine-o5-20261124")
))).resolve()
EVIDENCE = RUN_ROOT / "evidence"
RESULT_DIR = Path(os.environ.get(
    "LV3_RESULT_DIR", str(EVIDENCE / f"test-genie-production-gate-{datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ')}")
) if _parsed_output_args.output_dir is None else str(_parsed_output_args.output_dir)).resolve()
GATE_OUTPUT_ROOT = RESULT_DIR / ".lv3-work" if _parsed_output_args.compact_evidence else RESULT_DIR
OPERATOR_HOME = Path(pwd.getpwuid(os.getuid()).pw_dir)
SCORE_A_ROOT = (_parsed_output_args.score_a_root or
                OPERATOR_HOME / ".vrooli/research/topics/launch-video/runs/20261029-ending-concepts/score-a").resolve()
SCORE_A_MASTER = SCORE_A_ROOT / "aquila-prismatic-final.mp4"
SCORE_A_INPUT = EVIDENCE / "score-a-composed-gate/input"
SCORE_A_PLAN = SCORE_A_INPUT / "production-plan.json"
SCORE_A_CUES = SCORE_A_INPUT / "gate-cues.json"
SCORE_A_EXPECTED_SHA = "8c851ccf2398d158da819cbc37780bc5a27c0e539e244bb4525fc1b7676c12c5"

INDEX_FILES = (
    EVIDENCE / "composed-production-gate-matrix/full-matrix-index.json",
    EVIDENCE / "composed-production-gate-matrix/cut-rate-composed-gate-index.json",
    EVIDENCE / "composed-production-gate-matrix/channel-contract-extension-index.json",
    EVIDENCE / "frame-flicker-multi-cli/composed-gate-v2/corpus-index.json",
)
AUDIO_INDEX = EVIDENCE / "decoded-audio-gate-corpus/calibrated-v2/corpus-index.json"


def gate_subprocess_env() -> dict[str, str]:
    """Expose existing operator-installed Python packages inside Test Genie's private HOME."""
    env = os.environ.copy()
    env["PYTHONUSERBASE"] = str(OPERATOR_HOME / ".local")
    return env


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


def load_json(path: Path) -> dict:
    return json.loads(path.read_text())


def expect_gate_result(receipt: dict, case: dict, out_dir: Path) -> list[str]:
    expected = case.get("expected_failed_gates")
    if expected is None:
        single = case.get("expected_failed_gate")
        expected = [single] if single else []
    results = receipt["results"]
    failures = []
    if not expected:
        if receipt.get("status") != "pass" or any(v not in ("pass", "not-applicable") for v in results.values()):
            failures.append(f"clean case did not pass every applicable gate: {results}")
        return failures

    expected_results = {gate if gate in results else "audio-and-plan-quality" for gate in expected}
    found_results = {key for key, value in results.items() if value == "fail"}
    if found_results != expected_results:
        failures.append(f"expected failed gates {sorted(expected_results)}, saw {sorted(found_results)}")
    subgates = {gate for gate in expected if gate not in results}
    if subgates:
        subreport = load_json(out_dir / "audio-and-plan-quality.json")
        found = {finding.get("gate") for finding in subreport.get("findings", [])
                 if finding.get("status") == "fail"}
        if found != subgates:
            failures.append(f"expected isolated plan findings {sorted(subgates)}, saw {sorted(found)}")
    unexpected = {key: value for key, value in results.items()
                  if key not in expected_results and value not in ("pass", "not-applicable")}
    if unexpected:
        failures.append(f"unexpected composed gate failures: {unexpected}")
    return failures


class ProductionGateCorpusTest(unittest.TestCase):
    def test_composed_synthetic_matrix_and_exact_score_a(self) -> None:
        RESULT_DIR.mkdir(parents=True, exist_ok=True)
        GATE_OUTPUT_ROOT.mkdir(parents=True, exist_ok=True)
        implementation = {
            name: sha256(SCRIPT_DIR / name)
            for name in ("production.py", "export_gates.py", "frame_flicker.py",
                         "quality_gates.py", "text_entrance.py", "verify_qr.py")
        }
        case_receipts = []
        audio_receipts = []
        failures = []

        for index_path in INDEX_FILES:
            index = load_json(index_path)
            for case in index["cases"]:
                label = f"{index_path.stem}-{case['case']}"
                output_dir = GATE_OUTPUT_ROOT / label
                video_key = "export" if "export" in case else "video"
                def resolve_input(relative: str) -> Path:
                    evidence_relative = EVIDENCE / relative
                    if evidence_relative.exists():
                        return evidence_relative
                    return index_path.parent / relative

                video = resolve_input(case[video_key])
                plan = resolve_input(case["plan"])
                cues = resolve_input(case["cues"])
                expected_video = case.get("export_sha256", case.get("video_sha256"))
                for path, expected_hash, label_name in (
                    (video, expected_video, "export"),
                    (plan, case["plan_sha256"], "plan"),
                    (cues, case["cues_sha256"], "cues"),
                ):
                    actual = sha256(path)
                    if actual != expected_hash:
                        failures.append(f"{label}: {label_name} hash drift {actual} != {expected_hash}")

                expected_gate = case.get("expected_failed_gate")
                if "expected_failed_gate" not in case and case.get("expected", "pass") != "pass":
                    expected_gate = "transient-frame" if case["case"] == "planted" else None
                expected_gates = [expected_gate] if expected_gate else []
                if index.get("schema") == "launch-video/lv3-composed-media-gate-corpus/v1" and case["case"] == "planted":
                    expected_gates = ["transient-frame", "seam-jump-db"]
                command = [sys.executable, str(SCRIPT_DIR / "production.py"), "gate",
                           str(video), "--plan", str(plan), "--cues", str(cues),
                           "--out", str(output_dir)]
                stdout_path = GATE_OUTPUT_ROOT / f"{label}.stdout.txt"
                stderr_path = GATE_OUTPUT_ROOT / f"{label}.stderr.txt"
                if os.environ.get("LV3_REUSE_OUTPUTS") == "1" and (output_dir / "export-gates.json").is_file():
                    stdout = stdout_path.read_text() if stdout_path.exists() else ""
                    stderr = stderr_path.read_text() if stderr_path.exists() else ""
                    try:
                        exit_code = int(json.loads(stdout).get("exit_code", ""))
                    except (json.JSONDecodeError, TypeError, ValueError):
                        exit_code = 0 if load_json(output_dir / "export-gates.json").get("status") == "pass" else 2
                else:
                    completed = subprocess.run(command, cwd=SCRIPT_DIR, text=True,
                                               stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                               check=False, env=gate_subprocess_env())
                    stdout, stderr, exit_code = completed.stdout, completed.stderr, completed.returncode
                    stdout_path.write_text(stdout)
                    stderr_path.write_text(stderr)
                receipt_path = output_dir / "export-gates.json"
                if not receipt_path.exists():
                    failures.append(f"{label}: production gate did not write {receipt_path}")
                    continue
                receipt = load_json(receipt_path)
                expected_exit = 0 if not expected_gates else 2
                if exit_code != expected_exit:
                    failures.append(f"{label}: exit {exit_code}, expected {expected_exit}")
                failures.extend(f"{label}: {message}" for message in
                                expect_gate_result(receipt,
                                                   {**case, "expected_failed_gates": expected_gates},
                                                   output_dir))
                case_receipts.append({
                    "case": label,
                    "corpus_index": str(index_path.relative_to(EVIDENCE)),
                    "corpus_index_sha256": sha256(index_path),
                    "fixture_type": index.get("fixture_type"),
                    "command": command,
                    "exit_code": exit_code,
                    "expected_exit_code": expected_exit,
                    "export": str(video),
                    "export_sha256": sha256(video),
                    "plan": str(plan),
                    "plan_sha256": sha256(plan),
                    "cues": str(cues),
                    "cues_sha256": sha256(cues),
                    "receipt": str(receipt_path),
                    "receipt_sha256": sha256(receipt_path),
                    "stdout": str(stdout_path),
                    "stdout_sha256": sha256(stdout_path),
                    "stderr": str(stderr_path),
                    "stderr_sha256": sha256(stderr_path),
                    "results": receipt.get("results"),
                    "failed_findings": receipt.get("findings"),
                    "expected_failed_gates": expected_gates,
                    "status": "pass" if exit_code == expected_exit else "fail",
                })

        audio_index = load_json(AUDIO_INDEX)
        audio_plan = EVIDENCE / audio_index["plan"]
        if sha256(audio_plan) != audio_index["plan_sha256"]:
            failures.append("decoded audio corpus plan hash drift")
        for case in audio_index["cases"]:
            fixture = EVIDENCE / case["fixture"]
            if sha256(fixture) != case["fixture_sha256"]:
                failures.append(f"{case['case']}: decoded audio fixture hash drift")
            case_root = GATE_OUTPUT_ROOT / "decoded-audio" / case["case"]
            receipt_path = case_root / "quality-gates.json"
            stdout_path = GATE_OUTPUT_ROOT / f"decoded-audio-{case['case']}.stdout.txt"
            stderr_path = GATE_OUTPUT_ROOT / f"decoded-audio-{case['case']}.stderr.txt"
            command = [sys.executable, str(SCRIPT_DIR / "quality_gates.py"), str(fixture),
                       "--plan", str(audio_plan), "--measure-audio", "--out", str(receipt_path)]
            if os.environ.get("LV3_REUSE_OUTPUTS") == "1" and receipt_path.is_file():
                receipt = load_json(receipt_path)
                stdout = stdout_path.read_text() if stdout_path.exists() else ""
                stderr = stderr_path.read_text() if stderr_path.exists() else ""
                try:
                    exit_code = int(json.loads(stdout).get("exit_code", ""))
                except (json.JSONDecodeError, TypeError, ValueError):
                    exit_code = 0 if receipt.get("status") == "pass" else 2
            else:
                case_root.mkdir(parents=True, exist_ok=True)
                completed = subprocess.run(command, cwd=SCRIPT_DIR, text=True,
                                           stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                           check=False, env=gate_subprocess_env())
                stdout, stderr, exit_code = completed.stdout, completed.stderr, completed.returncode
                stdout_path.write_text(stdout)
                stderr_path.write_text(stderr)
                if not receipt_path.is_file():
                    failures.append(f"{case['case']}: quality gate did not write its receipt")
                    continue
                receipt = load_json(receipt_path)
            expected_findings = case["findings"]
            actual_findings = receipt.get("findings", [])
            if actual_findings != expected_findings:
                failures.append(f"{case['case']}: expected findings {expected_findings}, saw {actual_findings}")
            expected_exit = case["exit_code"]
            if exit_code != expected_exit:
                failures.append(f"{case['case']}: exit {exit_code}, expected {expected_exit}")
            audio_receipts.append({
                "case": case["case"],
                "corpus_index": str(AUDIO_INDEX.relative_to(EVIDENCE)),
                "corpus_index_sha256": sha256(AUDIO_INDEX),
                "fixture_type": audio_index["fixture_type"],
                "command": command,
                "exit_code": exit_code,
                "expected_exit_code": expected_exit,
                "fixture": str(fixture),
                "fixture_sha256": sha256(fixture),
                "plan": str(audio_plan),
                "plan_sha256": sha256(audio_plan),
                "receipt": str(receipt_path),
                "receipt_sha256": sha256(receipt_path),
                "stdout": str(stdout_path),
                "stdout_sha256": sha256(stdout_path),
                "stderr": str(stderr_path),
                "stderr_sha256": sha256(stderr_path),
                "findings": actual_findings,
                "status": "pass" if exit_code == expected_exit and actual_findings == expected_findings else "fail",
            })

        score_a_out = GATE_OUTPUT_ROOT / "score-a-current"
        command = [sys.executable, str(SCRIPT_DIR / "production.py"), "gate",
                   str(SCORE_A_MASTER), "--plan", str(SCORE_A_PLAN), "--cues",
                   str(SCORE_A_CUES), "--out", str(score_a_out)]
        score_a_error = None
        score_a_receipt = None
        if sha256(SCORE_A_MASTER) != SCORE_A_EXPECTED_SHA:
            score_a_error = "immutable score-A master hash mismatch"
            failures.append(score_a_error)
        else:
            score_a_stdout = GATE_OUTPUT_ROOT / "score-a-current.stdout.txt"
            score_a_stderr = GATE_OUTPUT_ROOT / "score-a-current.stderr.txt"
            if os.environ.get("LV3_REUSE_OUTPUTS") == "1" and (score_a_out / "export-gates.json").is_file():
                stdout = score_a_stdout.read_text() if score_a_stdout.exists() else ""
                stderr = score_a_stderr.read_text() if score_a_stderr.exists() else ""
                try:
                    score_a_exit = int(json.loads(stdout).get("exit_code", ""))
                except (json.JSONDecodeError, TypeError, ValueError):
                    score_a_exit = 2 if load_json(score_a_out / "export-gates.json").get("status") == "fail" else 0
            else:
                completed = subprocess.run(command, cwd=SCRIPT_DIR, text=True,
                                           stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                           check=False, env=gate_subprocess_env())
                stdout, stderr, score_a_exit = completed.stdout, completed.stderr, completed.returncode
                score_a_stdout.write_text(stdout)
                score_a_stderr.write_text(stderr)
            score_a_receipt_path = score_a_out / "export-gates.json"
            if not score_a_receipt_path.exists():
                score_a_error = "score-A gate did not write export-gates.json"
                failures.append(score_a_error)
            else:
                score_a_receipt = load_json(score_a_receipt_path)
                wanted = {"transient-frame": "fail", "temporal-flicker": "fail",
                          "text-entrance": "fail", "audio-and-plan-quality": "fail",
                          "qr": "pass", "source-stability": "pass"}
                if score_a_receipt.get("results") != wanted:
                    failures.append(f"score-A current gate results drifted: {score_a_receipt.get('results')}")
                if score_a_exit != 2:
                    failures.append(f"score-A current gate exit {score_a_exit}, expected 2")
                score_a_receipt = {
                    "command": command,
                    "exit_code": score_a_exit,
                    "master": str(SCORE_A_MASTER),
                    "master_sha256": sha256(SCORE_A_MASTER),
                    "plan": str(SCORE_A_PLAN),
                    "plan_sha256": sha256(SCORE_A_PLAN),
                    "cues": str(SCORE_A_CUES),
                    "cues_sha256": sha256(SCORE_A_CUES),
                    "receipt": str(score_a_receipt_path),
                    "receipt_sha256": sha256(score_a_receipt_path),
                    "stdout": str(score_a_stdout),
                    "stdout_sha256": sha256(score_a_stdout),
                    "stderr": str(score_a_stderr),
                    "stderr_sha256": sha256(score_a_stderr),
                    "results": load_json(score_a_receipt_path).get("results"),
                    "transient_detections": load_json(score_a_out / "transient-frame.json").get("detections"),
                    "temporal_event_count": len(load_json(score_a_out / "temporal-flicker.json").get("events", [])),
                    "temporal_events": load_json(score_a_out / "temporal-flicker.json").get("events", []),
                    "temporal_window_count": len(load_json(score_a_out / "temporal-flicker.json").get("windows", [])),
                    "temporal_windows": load_json(score_a_out / "temporal-flicker.json").get("windows", []),
                    "temporal_receipt_sha256": sha256(score_a_out / "temporal-flicker.json"),
                    "text_cues": load_json(score_a_out / "text-entrance.json").get("cues"),
                    "audio_plan_findings": load_json(score_a_out / "audio-and-plan-quality.json").get("findings"),
                    "limits": ["retained opening/QR harness; full source-owned cuts and join times unavailable",
                               "score-A remains separate from synthetic corpus cases",
                               "flicker detections and grouped windows are detector review cues, not viewer-confirmed defects"],
                }

        summary = {
            "schema": "launch-video/test-genie-production-gate-underlying-path/v1",
            "recorded_at": datetime.now(timezone.utc).isoformat(),
            "execution": "launch-video production-gate adapter invoking the exact production.py gate CLI",
            "fixture_separation": "all synthetic cases are separate from exact score-A master run",
            "implementation_sha256": implementation,
            "runner_script": str(Path(__file__).resolve()),
            "runner_script_sha256": sha256(Path(__file__).resolve()),
            "synthetic_cases": case_receipts,
            "decoded_audio_cases": audio_receipts,
            "score_a": score_a_receipt or {"status": "unavailable", "reason": score_a_error},
            "summary": {
                "synthetic_case_count": len(case_receipts),
                "synthetic_cases_passed": sum(item["status"] == "pass" for item in case_receipts),
                "synthetic_cases_failed": len(failures),
                "decoded_audio_case_count": len(audio_receipts),
                "decoded_audio_cases_passed": sum(item["status"] == "pass" for item in audio_receipts),
                "score_a_ran": score_a_receipt is not None,
                "failures": failures,
                "verdict": "pass" if not failures else "fail",
            },
        }
        report_path = RESULT_DIR / "production-gate-test-report.json"
        report_path.write_text(json.dumps(summary, indent=2) + "\n")
        if _parsed_output_args.compact_evidence:
            import tarfile
            bundle_path = RESULT_DIR / "production-gate-retained-bundle.tar.gz"
            with tarfile.open(bundle_path, "w:gz", compresslevel=6) as archive:
                for source in sorted(GATE_OUTPUT_ROOT.rglob("*")):
                    if source.is_file():
                        archive.add(source, arcname=source.relative_to(GATE_OUTPUT_ROOT).as_posix(),
                                    recursive=False)
            import shutil
            shutil.rmtree(GATE_OUTPUT_ROOT)
        self.assertFalse(failures, "\n".join(failures))


if __name__ == "__main__":
    unittest.main(verbosity=2)
