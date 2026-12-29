import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "storyboard.py"
sys.path.insert(0, str(HERE))
import storyboard  # noqa: E402


def make_storyboard(runtime=30.0, shots=None):
    shots = shots or [
        {
            "id": "s1", "role": "hook", "class": "hook", "start_seconds": 0, "end_seconds": 4,
            "headline": "Your launch video looks like everyone else's",
            "voice": {"line": "Your launch video looks like everyone else's. Here is why.", "delivery": "direct"},
            "visual": {"kind": "type", "layout": "hero-statement", "subject": "bold statement", "description": "type slams in", "motion": "hero-statement"},
            "audio": {"music": "bed", "sfx": "tick"},
        },
        {
            "id": "s2", "role": "context", "class": "context", "start_seconds": 4, "end_seconds": 10,
            "headline": "Three same looks",
            "voice": {"line": "Most teams reuse one palette, one move and one structure."},
            "visual": {"kind": "diagram", "layout": "diagram-build", "subject": "three identical grid cards", "description": "three cards land and match", "motion": "diagram-build"},
            "join_in": {"type": "shape-match", "how": "card becomes next ground"},
            "on_screen": ["same palette", "same camera move", "same structure"],
        },
        {
            "id": "s3", "role": "proof", "class": "proof", "start_seconds": 10, "end_seconds": 17,
            "headline": "Four levers change it",
            "voice": {"line": "Change what you set and what you seed: four levers do the work."},
            "visual": {"kind": "art", "layout": "grid", "subject": "four distinct art cards", "description": "four distinct looks appear", "motion": "progressive-reveal"},
            "join_in": {"type": "bar-becomes-line", "how": "line becomes grid rule"},
            "claims": [{"text": "Four levers change the look", "evidence": "templates/video/craft/pipeline/style-dimensions.json"}],
            "on_screen": ["aesthetic", "type", "motion", "sound"],
        },
        {
            "id": "s4", "role": "proof", "class": "proof", "start_seconds": 17, "end_seconds": 24,
            "headline": "Check every frame",
            "voice": {"line": "Then check every frame before you post it."},
            "visual": {"kind": "screen", "layout": "browser-frame", "subject": "review room with timeline", "description": "timeline marks land", "motion": "state-change-close"},
            "join_in": {"type": "zoom-into-subframe", "how": "zoom into card"},
            "on_screen": ["off-canvas", "overlap", "tiny text"],
        },
        {
            "id": "s5", "role": "next-step", "class": "cta", "start_seconds": 24, "end_seconds": 30,
            "headline": "Make the next one different.",
            "voice": {"line": "Open the format registry and make the next one different."},
            "visual": {"kind": "type", "layout": "hero-statement", "subject": "closing statement", "description": "end card resolves", "motion": "end-card-focus-in"},
            "join_in": {"type": "hard-cut-on-impact", "how": "cut on impact"},
        },
    ]
    return {
        "schema": "vrooli.video.storyboard/v1",
        "id": "test-film",
        "title": "Test Film",
        "format_key": "faceless-promo",
        "runtime_seconds": runtime,
        "aspect_ratio": "9:16",
        "fps": 30,
        "story_structure": "jack-mason-six",
        "audience": "creators",
        "one_idea": "diversity comes from explicit levers",
        "shots": shots,
        "package": {
            "titles": ["Test Film", "Second Title", "Third Title"],
            "thumbnail": {"concept": "four contrasting cards"},
            "expectation": ["Four levers", "A way to check the result"],
        },
        "disclosure": "Original motion graphics and synthetic voice.",
    }


def test_valid_storyboard_passes_and_planted_defects_fail():
    doc = make_storyboard()
    errors, warnings = storyboard.validate_storyboard(doc)
    assert errors == []

    broken = json.loads(json.dumps(doc))
    broken["shots"][1]["start_seconds"] = 5  # gap
    broken["shots"][2]["end_seconds"] = 23  # too long + breaks contiguity
    broken["shots"][3]["claims"] = [{"text": "unsupported claim", "evidence": ""}]
    broken["disclosure"] = ""
    broken["package"]["titles"] = ["only one"]
    errors, _ = storyboard.validate_storyboard(broken)
    joined = "\n".join(errors)
    assert "gap/overlap" in joined
    assert "duration" in joined and "exceeds" in joined
    assert "evidence" in joined
    assert "disclosure" in joined
    assert "package.titles" in joined


def test_single_shot_or_repeated_kind_fails():
    doc = make_storyboard(runtime=60.0, shots=[
        {
            "id": "one", "role": "hook", "class": "hook", "start_seconds": 0, "end_seconds": 60,
            "headline": "one shot", "visual": {"kind": "type", "subject": "x", "motion": "fade"},
        }
    ])
    errors, _ = storyboard.validate_storyboard(doc)
    text = "\n".join(errors)
    assert "too few" in text
    assert "exceeds" in text
    assert "missing required role class" in text


def test_new_storyboard_is_multi_shot_and_contiguous():
    doc = storyboard.new_storyboard("repo-listicle-motion", "Repo List", 60, seed=5)
    assert len(doc["shots"]) >= 8
    assert doc["shots"][0]["start_seconds"] == 0
    assert abs(doc["shots"][-1]["end_seconds"] - 60.0) < 0.001
    for previous, current in zip(doc["shots"], doc["shots"][1:]):
        assert abs(previous["end_seconds"] - current["start_seconds"]) < 0.001
    errors, _ = storyboard.validate_storyboard(doc)
    assert errors == []
    kinds = {shot["visual"]["kind"] for shot in doc["shots"]}
    assert len(kinds) >= 3


def test_compile_writes_animatic_captions_and_shot_list(tmp_path):
    doc = make_storyboard()
    src = tmp_path / "storyboard.json"
    src.write_text(json.dumps(doc), encoding="utf-8")
    out = tmp_path / "compiled"
    result = subprocess.run(
        [sys.executable, str(TOOL), "compile", str(src), "--out", str(out), "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert result.returncode == 0, result.stdout + result.stderr
    report = json.loads(result.stdout)
    assert report["shots"] == 5 and report["captions"] >= 5
    for name in ("index.html", "shots.json", "captions.json", "storyboard.md"):
        assert (out / name).is_file()
    html = (out / "index.html").read_text(encoding="utf-8")
    assert "window.__renderAt" in html and "Test Film" in html
    captions = json.loads((out / "captions.json").read_text(encoding="utf-8"))["captions"]
    assert all(cue["end"] > cue["start"] for cue in captions)
    assert captions[0]["start"] == 0
    assert abs(captions[-1]["end"] - 30.0) < 0.001
    shots = json.loads((out / "shots.json").read_text(encoding="utf-8"))["shots"]
    assert shots[0]["class"] == "hook" and shots[-1]["class"] == "cta"
    md = (out / "storyboard.md").read_text(encoding="utf-8")
    assert "Test Film" in md and "Faceless" not in md


def test_cli_validate_reports_json(tmp_path):
    doc = make_storyboard()
    path = tmp_path / "sb.json"
    path.write_text(json.dumps(doc), encoding="utf-8")
    result = subprocess.run([sys.executable, str(TOOL), "validate", str(path), "--json"], cwd=ROOT, capture_output=True, text=True)
    assert result.returncode == 0, result.stdout + result.stderr
    report = json.loads(result.stdout)
    assert report["ok"] is True and report["shots"] == 5
