import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "editorial.py"
SCRIPT_LINT = HERE / "script_lint.py"


def run(cmd, check=True):
    result = subprocess.run([str(part) for part in cmd], cwd=ROOT, capture_output=True, text=True)
    if check and result.returncode != 0:
        raise AssertionError(f"command failed: {cmd}\nstdout: {result.stdout}\nstderr: {result.stderr}")
    return result


def legacy_brief() -> dict:
    return {
        "id": "legacy-film",
        "title": "Legacy Film",
        "voice_and_audience": "A calm narrator speaks directly to local builders.",
        "comments_enabled": True,
        "beats": [
            {"intent": "Setup", "story": "The board resets every night.", "target_words": 40},
            {"intent": "Mechanism", "story": "The pattern spreads one block at a time.", "target_words": 45},
        ],
        "ending": {"mode": "standalone", "payoff": "The pattern is simple.", "target_words": 25, "engagement": {"kind": "none"}},
    }


def script_brief() -> dict:
    return {
        "schema": "vrooli.video.brief/v1",
        "id": "chicken-script",
        "title": "I Hired a Chicken to Build a Road",
        "format": "mc-machinima-personality-short",
        "structure": "jack-mason-six",
        "runtime_seconds": 60,
        "runtime_basis": "card band 45-60 s; one mechanism plus payoff",
        "words": 140,
        "subject": "chicken",
        "hook": {"archetype": "experimenter", "line": "I hired a chicken to build a village road.", "device": ""},
        "beats": [
            {"text": "Every night the board resets, so she starts from the same square.", "join": "but", "intent": "setup"},
            {"text": "Therefore the road grows one block at a time.", "join": "therefore", "intent": "mechanism"},
            {"text": "So the village finally connects to the far shore.", "join": "so", "intent": "payoff"},
        ],
        "ending": {"mode": "standalone", "payoff": "The chicken builds the road faster than I can place blocks."},
        "package": {
            "titles": ["I Hired a Chicken to Build a Road", "The Chicken Who Paved My Village", "One Chicken, One Road"],
            "thumbnail": {"elements": ["chicken", "road"], "emotion": "determined"},
            "expectation": ["chicken", "road", "village"],
        },
    }


def test_legacy_compile_request_still_works(tmp_path):
    path = tmp_path / "legacy.json"
    path.write_text(json.dumps(legacy_brief()))
    result = json.loads(run([sys.executable, TOOL, path]).stdout)
    assert result["document"]["profile_key"] == "prose-studio/video-narration-local"
    assert result["document"]["id"] == "legacy-film"
    assert len(result["document"]["outline"]) == 3


def test_compile_script_record_and_script_lint(tmp_path):
    brief = tmp_path / "brief.json"
    brief.write_text(json.dumps(script_brief()))
    out = tmp_path / "script.json"
    run([sys.executable, TOOL, brief, "--script-record", "--out", out])
    record = json.loads(out.read_text())
    assert record["schema"] == "vrooli.media.script/v1"
    assert record["format"] == "mc-machinima-personality-short"
    assert record["structure"] == "jack-mason-six"
    assert [b["join"] for b in record["beats"]] == ["but", "therefore", "so"]
    assert record["package"]["titles"] == script_brief()["package"]["titles"]
    lint = run([sys.executable, SCRIPT_LINT, "lint", out, "--json"])
    payload = json.loads(lint.stdout)
    assert payload["ok"] is True
    assert payload["floor_report"]["summary"]["fail"] == 0


def test_compile_script_refuses_missing_story_contract(tmp_path):
    cases = [
        ("format", lambda b: b.pop("format")),
        ("runtime_basis", lambda b: b.pop("runtime_basis")),
        ("structure", lambda b: b.pop("structure")),
        ("hook", lambda b: b.update(hook={})),
        ("join", lambda b: b["beats"][0].pop("join")),
        ("package", lambda b: b.pop("package")),
        ("titles", lambda b: b["package"].update(titles=["only", "two"])),
        ("unknown format", lambda b: b.update(format="does-not-exist")),
        ("unknown structure", lambda b: b.update(structure="does-not-exist")),
        ("unknown hook", lambda b: b["hook"].update(archetype="does-not-exist")),
    ]
    for label, mutate in cases:
        brief = script_brief()
        mutate(brief)
        path = tmp_path / "bad.json"
        path.write_text(json.dumps(brief))
        result = run([sys.executable, TOOL, path, "--script-record"], check=False)
        assert result.returncode != 0, label
        assert result.stderr.strip(), label
