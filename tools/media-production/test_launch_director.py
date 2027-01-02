import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "launch_director.py"


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def test_launch_approaches_validate_and_cover_distinct_families():
    payload = json.loads(run("validate", "--json").stdout)
    assert payload["ok"] is True
    assert payload["approaches"] == 7
    approaches = json.loads((ROOT / "templates/video/launch/approaches.json").read_text())["approaches"]
    ids = {a["id"] for a in approaches}
    assert {"ui-choreography", "kinetic-type-manifesto", "editorial-evidence", "cinematic-product-hero", "task-demo-voiceover", "sizzle-montage", "founder-manifesto"} == ids
    formats = {p.stem for p in (ROOT / "templates/video/formats").glob("*.json")}
    assert {a["format"] for a in approaches} <= formats
    for approach in approaches:
        assert len(approach["structure"]) >= 3
        assert len(approach["shot_grammar"]) >= 3
        assert approach["signature_move"]
        assert all(beat["buys"] and beat["guidance"] for beat in approach["structure"])


def test_scenario_style_extracts_aquila_canonical_tokens_programmatically():
    style = json.loads(run("scenario-style", "web-console", "--json").stdout)
    assert style["scenario"] == "web-console"
    assert style["display_name"] == "Aquila"
    assert style["standard"] == "scenario-design-tokens"
    assert style["complete"] is True
    assert style["palette"]["background"].lower() == "#0b1a2e"
    assert style["palette"]["primary"].lower() == "#d9ff56"
    assert style["palette"]["foreground"].lower() == "#edf3fd"
    assert style["typography"]["font_sans"] == "Plus Jakarta Sans"
    assert style["sources"][0]["path"] == "scenarios/web-console/ui/src/design-tokens.css"
    # brand-manager is not silently allowed to replace newer scenario tokens.
    assert "brand-manager" in style["note"].lower()


def test_scenario_style_falls_back_for_unknown_or_unstandardised_scenario():
    completed = run("scenario-style", "does-not-exist", "--json", check=False)
    assert completed.returncode == 1
    # A real scenario without canonical tokens is still extractable, marked incomplete.
    completed = run("scenario-style", "notes", "--json")
    style = json.loads(completed.stdout)
    assert style["scenario"] == "notes"
    assert style["complete"] is False


def test_flagship_directions_are_seeded_distinct_and_scenario_styled():
    a = json.loads(run("directions", "--scenario", "web-console", "--seed", "11", "--count", "3", "--json").stdout)
    b = json.loads(run("directions", "--scenario", "web-console", "--seed", "11", "--count", "3", "--json").stdout)
    assert a["directions"] == b["directions"]
    assert a["ok"] is True and a["scenario_style"]["complete"] is True
    assert [d["direction_role"] for d in a["directions"]] == ["anchor", "contrast", "bold"]
    assert len({d["approach"]["id"] for d in a["directions"]}) == 3
    for direction in a["directions"]:
        assert direction["ok"] is True
        assert direction["palette_source"] == "scenario"
        assert direction["style_mode"] == "scenario"
        assert direction["format"] == direction["approach"]["format"]
        assert direction["approach"]["signature_move"]
        assert direction["palette"]["primary"].lower() == "#d9ff56"
    # The same scenario tokens are fixed; approaches/dials and style dims carry variety.
    assert len({d["approach"]["dials"]["camera"] for d in a["directions"]}) >= 2


def test_runtime_projects_full_story_beats_and_marks_excerpts_insufficient():
    payload = json.loads(run("directions", "--scenario", "web-console", "--seed", "11", "--count", "3", "--runtime", "45", "--json").stdout)
    assert payload["full_story_required"] is True
    assert payload["target_runtime_seconds"] == 45
    for direction in payload["directions"]:
        beats = direction["story_beats"]
        assert beats[0]["seconds"][0] == 0
        assert beats[-1]["seconds"][1] == 45
        assert direction["full_story_required"] is True
        assert "flagship" in direction["story_scope_note"] or "complete" in direction["story_scope_note"]
    one = json.loads(run("pick", "--scenario", "web-console", "--approach", "ui-choreography", "--runtime", "30", "--seed", "5", "--json").stdout)
    assert one["target_runtime_seconds"] == 30
    assert one["story_beats"][-1]["seconds"][1] == 30


def test_approach_directory_extends_catalog_without_code_changes(tmp_path, monkeypatch):
    import launch_director as ld
    base = json.loads((ROOT / "templates/video/launch/approaches.json").read_text())["approaches"][0]
    extended = dict(base)
    extended["id"] = "custom-approach-probe"
    extended["name"] = "Custom Approach Probe"
    extended["thesis"] = "A test-only custom approach proves data extension is enough."
    (tmp_path / "custom-approach-probe.json").write_text(json.dumps(extended), encoding="utf-8")
    monkeypatch.setattr(ld, "APPROACHES_DIR", tmp_path)
    ids = {a["id"] for a in ld.load_approaches()}
    assert {"ui-choreography", "custom-approach-probe"} <= ids
    assert ld.validate() == []


def test_seeded_rng_style_mode_still_works_without_tokens():
    payload = json.loads(run("directions", "--scenario", "notes", "--seed", "5", "--count", "3", "--style-mode", "rng", "--json").stdout)
    assert all(d["palette_source"] == "seeded-aesthetics" for d in payload["directions"])
    assert len({d["approach"]["id"] for d in payload["directions"]}) == 3
