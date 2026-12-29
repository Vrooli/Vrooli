import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "script_lint.py"


def run(cmd, check=True):
    result = subprocess.run([str(part) for part in cmd], cwd=ROOT, capture_output=True, text=True)
    if check and result.returncode != 0:
        raise AssertionError(f"command failed: {cmd}\nstdout: {result.stdout}\nstderr: {result.stderr}")
    return result


def clean_record() -> dict:
    return {
        "schema": "vrooli.media.script/v1",
        "format": "motion-explainer",
        "structure": "but-therefore",
        "title": "I Hired a Chicken to Build a Road",
        "subject": "chicken",
        "runtime_seconds": 60,
        "words": 140,
        "hook": {"archetype": "first-person-premise-stunt", "line": "I hired a chicken to build a road in my village.", "device": ""},
        "beats": [
            {"text": "Every night the board resets, so she starts from the same square.", "join": "but", "intent": "setup"},
            {"text": "Therefore the road grows one block at a time.", "join": "therefore", "intent": "mechanism"},
            {"text": "So the village finally connects to the far shore.", "join": "so", "intent": "payoff"},
        ],
        "ending": {"mode": "standalone", "payoff": "The chicken builds the road faster than I can place blocks."},
        "package": {
            "titles": ["I Hired a Chicken to Build a Road", "The Chicken Who Paved My Village", "One Chicken, One Road"],
            "thumbnail": {"elements": ["chicken", "road", "village"], "emotion": "surprise"},
            "expectation": ["chicken", "road", "village"],
        },
    }


def write(tmp_path: Path, record: dict, name="script.json") -> Path:
    path = tmp_path / name
    path.write_text(json.dumps(record, indent=2))
    return path


def test_clean_script_passes_and_prints_judgments(tmp_path):
    path = write(tmp_path, clean_record())
    result = run([sys.executable, TOOL, "lint", path, "--json"])
    payload = json.loads(result.stdout)
    assert payload["ok"] is True
    assert payload["floor_report"]["summary"]["fail"] == 0
    verdicts = {entry["rule_id"]: entry["verdict"] for entry in payload["floor_report"]["results"]}
    assert verdicts["script-hook-names-subject"] == "pass"
    assert verdicts["script-declared-joins"] == "pass"
    assert verdicts["script-explainer-wpm-band"] == "pass"
    assert verdicts["package-before-production"] == "pass"
    assert any(entry["id"] == "hook-mute-test" for entry in payload["judgments"])
    human = run([sys.executable, TOOL, "lint", path])
    assert "Result: PASS" in human.stdout
    assert "Judgment prompts" in human.stdout


def test_weak_hook_joins_pacing_and_missing_package_are_caught(tmp_path):
    record = clean_record()
    record["hook"] = {"archetype": "greeting", "line": "Welcome back everyone, today we are going to talk about things.", "device": ""}
    record["beats"] = [
        {"text": "First thing happens.", "join": "and-then"},
        {"text": "Second thing happens.", "join": "and-then"},
        {"text": "Third thing happens.", "join": "and-then"},
    ]
    record["runtime_seconds"] = 60
    record["words"] = 90
    del record["package"]
    path = write(tmp_path, record, "weak.json")
    result = run([sys.executable, TOOL, "lint", path, "--json"], check=False)
    assert result.returncode == 1
    payload = json.loads(result.stdout)
    verdicts = {entry["rule_id"]: entry["verdict"] for entry in payload["floor_report"]["results"]}
    assert verdicts["script-hook-names-subject"] == "fail"
    assert verdicts["script-declared-joins"] == "warn"
    assert verdicts["script-explainer-wpm-band"] == "warn"
    assert verdicts["package-before-production"] == "fail"


def test_declared_device_downgrades_hook_miss_to_warning(tmp_path):
    record = clean_record()
    record["hook"] = {"line": "Welcome back everyone, today we build something strange.", "device": "cold-open"}
    path = write(tmp_path, record, "device.json")
    result = run([sys.executable, TOOL, "lint", path, "--json"])
    payload = json.loads(result.stdout)
    verdicts = {entry["rule_id"]: entry["verdict"] for entry in payload["floor_report"]["results"]}
    assert verdicts["script-hook-names-subject"] == "warn"


def test_missing_required_fields_are_record_failures(tmp_path):
    record = {"schema": "vrooli.media.script/v1", "title": "Missing everything"}
    path = write(tmp_path, record, "broken.json")
    result = run([sys.executable, TOOL, "lint", path, "--json"], check=False)
    assert result.returncode == 1
    payload = json.loads(result.stdout)
    assert payload["ok"] is False
    assert any("hook.line" in issue for issue in payload["record_issues"])
    assert any("beats" in issue for issue in payload["record_issues"])
    allowed = run([sys.executable, TOOL, "lint", path, "--json", "--allow-invalid"], check=False)
    assert allowed.returncode == 1
    assert "floor_report" in json.loads(allowed.stdout)
