import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "video_ideation.py"


def run(cmd, check=True):
    result = subprocess.run([str(part) for part in cmd], cwd=ROOT, capture_output=True, text=True)
    if check and result.returncode != 0:
        raise AssertionError(f"command failed: {cmd}\nstdout: {result.stdout}\nstderr: {result.stderr}")
    return result


def clean_candidate() -> dict:
    return {
        "schema": "vrooli.video.candidate/v1",
        "id": "chicken-stunt-v1",
        "title": "I Hired a Chicken to Build a Road",
        "lane": "minecraft",
        "format_card": "mc-machinima-personality-short",
        "runtime_seconds": 45,
        "subject": "chicken",
        "bricks": {
            "topic": "A chicken builds a village road",
            "angle": "First-person stunt told as a mechanical premise",
            "hook": "I gave a chicken the job of village road builder",
            "story_structure": "jack-mason-six",
            "visual_format": "Minecraft machinima personality short",
            "key_visuals": "Chicken placing blocks; road growing across the village",
            "audio": "Voice-over with a music bed that hits each escalation",
        },
        "proof": [{"source": "outliers.csv#COhBtTo-nOk", "ratio": 24.8, "views": 4900000, "note": "stunt premise format; change the subject"}],
        "fit_note": "Same lane and format as the strongest prior Minecraft result.",
        "our_difference": "Road-building mechanism and a visual punchline instead of a prank.",
        "checks": {"novelty": True, "fit": True, "proof": True, "packageable": True, "feasible": True, "safe": True},
        "package": {
            "titles": ["I Hired a Chicken to Build a Road", "The Chicken Who Paved My Village", "One Chicken, One Road"],
            "title_types": ["first-person stunt", "premise", "specific"],
            "thumbnail_concept": {"elements": ["chicken", "road"], "emotion": "determined", "key_object": "road block"},
            "expectation": ["chicken", "road", "village"],
        },
        "demand": {"stems": ["minecraft chicken build", "minecraft road build"]},
        "chosen_hook": {"archetype": "experimenter", "line": "I gave a chicken the job of village road builder.", "device": ""},
        "hook_candidates": [],
        "shortlist": {"excitement": 4, "confidence": 4, "effort": 2, "notes": "high fit"},
    }


def write(tmp_path: Path, record: dict, name="candidate.json") -> Path:
    path = tmp_path / name
    path.write_text(json.dumps(record, indent=2))
    return path


def test_packet_new_and_hooks_scaffolds(tmp_path):
    packet = json.loads(run([sys.executable, TOOL, "packet", "--lane", "minecraft", "--json"]).stdout)
    assert packet["schema"] == "vrooli.video.ideation-packet/v1"
    assert packet["formats"] and all("minecraft" in f["lane"].lower() or f["id"].startswith("mc-") for f in packet["formats"])
    assert len(packet["hooks"]) == 6 and len(packet["structures"]) >= 8
    assert len(packet["candidate_shape"]["bricks"]) == 7
    assert "mc-machinima-personality-short" in {f["id"] for f in packet["formats"]}

    markdown = run([sys.executable, TOOL, "packet", "--lane", "explainer", "--format-card", "ex-60s-wonder-or-chain-short"]).stdout
    assert "# Ideation packet" in markdown and "Hook archetypes" in markdown and "ex-60s-wonder-or-chain-short" in markdown

    scaffold = tmp_path / "candidate.json"
    run([sys.executable, TOOL, "new", "--id", "idea-one", "--title", "Idea One", "--lane", "minecraft",
         "--format-card", "mc-machinima-personality-short", "--subject", "chicken", "--out", scaffold])
    record = json.loads(scaffold.read_text())
    assert record["schema"] == "vrooli.video.candidate/v1"
    assert record["id"] == "idea-one" and record["chosen_hook"]["line"] == ""
    invalid = run([sys.executable, TOOL, "validate", scaffold, "--json"], check=False)
    assert invalid.returncode == 1
    assert json.loads(invalid.stdout)["ok"] is False

    hooks = json.loads(run([sys.executable, TOOL, "hooks", "--subject", "chicken", "--idea", "builds a road"]).stdout)
    assert hooks["schema"] == "vrooli.video.hook-set/v1"
    assert len(hooks["candidates"]) == 6
    assert {c["archetype"] for c in hooks["candidates"]} == {"fortune-teller", "experimenter", "teacher", "magician-stun-gun", "investigator", "contrarian"}
    assert all(c["line"] == "" for c in hooks["candidates"])
    assert all(c["subject"] == "chicken" for c in hooks["candidates"])


def test_candidate_validate_passes_clean_and_reports_score(tmp_path):
    path = write(tmp_path, clean_candidate())
    result = run([sys.executable, TOOL, "validate", path, "--json"])
    report = json.loads(result.stdout)
    assert report["ok"] is True and report["eligible"] is True
    assert report["score"] == 8.0
    assert report["errors"] == []
    assert report["proof_count"] == 1
    human = run([sys.executable, TOOL, "validate", path]).stdout
    assert "Result: PASS" in human


def test_candidate_validate_catches_planted_defects(tmp_path):
    bad = clean_candidate()
    bad["bricks"]["key_visuals"] = "   "
    bad["format_card"] = "not-a-format"
    bad["bricks"]["story_structure"] = "unknown-structure"
    bad["chosen_hook"] = {"archetype": "not-a-hook", "line": ""}
    bad["checks"]["safe"] = False
    bad["package"]["titles"] = ["One", "x" * 105, "Three"]
    bad["package"]["thumbnail_concept"] = {}
    bad["package"]["expectation"] = []
    bad["demand"] = {"stems": []}
    bad["proof"] = []
    bad["shortlist"] = {"excitement": 9, "confidence": 0, "effort": 1}
    path = write(tmp_path, bad, "bad.json")
    result = run([sys.executable, TOOL, "validate", path, "--json"], check=False)
    assert result.returncode == 1
    report = json.loads(result.stdout)
    errors = "\n".join(report["errors"])
    for needle in [
        "bricks.key_visuals", "format_card", "story_structure", "chosen_hook.archetype",
        "fails checks", "hard limit is 100", "thumbnail_concept", "expectation",
        "demand.stems", "proof list must not be empty", "shortlist.excitement",
    ]:
        assert needle in errors, f"missing {needle!r} in:\n{errors}"


def test_candidate_warnings_and_honest_no_lane_proof(tmp_path):
    record = clean_candidate()
    record["proof"] = {"kind": "no-lane-proof", "reason": "new lane with no outlier rows yet"}
    record["package"]["titles"] = ["A very long title that will likely truncate in the feed before the hook lands okay", "Title two", "Title three"]
    record["package"]["thumbnail_concept"] = {"elements": ["chicken", "road", "village", "sun"], "emotion": "happy"}
    path = write(tmp_path, record, "warn.json")
    report = json.loads(run([sys.executable, TOOL, "validate", path, "--json"]).stdout)
    assert report["ok"] is True
    warnings = "\n".join(report["warnings"])
    assert "no lane proof claimed" in warnings
    assert "truncate after 55" in warnings
    assert "more than 3 elements" in warnings

    ratio_bad = clean_candidate()
    ratio_bad["proof"] = [{"source": "outliers.csv#x", "ratio": 200, "views": 5000}]
    path2 = write(tmp_path, ratio_bad, "ratio.json")
    report2 = json.loads(run([sys.executable, TOOL, "validate", path2, "--json"]).stdout)
    assert any("check absolute views" in w for w in report2["warnings"])


def test_table_ranks_candidates(tmp_path):
    first = clean_candidate()
    second = clean_candidate()
    second["id"] = "candidate-two"
    second["title"] = "Lower Score Candidate"
    second["shortlist"] = {"excitement": 2, "confidence": 2, "effort": 4}
    write(tmp_path, first, "a.json")
    write(tmp_path, second, "b.json")
    table = run([sys.executable, TOOL, "table", tmp_path]).stdout
    lines = [line for line in table.splitlines() if line.startswith("| ")]
    assert len(lines) >= 3
    assert "I Hired a Chicken to Build a Road" in lines[1]
    assert "Lower Score Candidate" in lines[2]
    assert "| 8.0 | eligible |" in lines[1]
    assert "| 1.0 |" in lines[2]
