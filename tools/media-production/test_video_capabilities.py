import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "video_capabilities.py"
sys.path.insert(0, str(HERE))
import video_capabilities as vc


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def write_brief(tmp_path: Path, **overrides) -> Path:
    brief = {
        "schema": "vrooli.video.brief/v1",
        "title": "Aquila launch",
        "objective": "Explain the workspace loop",
        "audience": "local builders",
        "offer": "self-hosted agent workspace",
        "success_metric": "operator 10/10 publishable",
        "category": "product-launch",
        "channel": "landing-page",
        "aspect": "16:9",
        "profile": "flagship",
        "runtime_seconds": 45,
        "scenario": "web-console",
        "seed": 11,
    }
    brief.update(overrides)
    path = tmp_path / "brief.json"
    path.write_text(json.dumps(brief), encoding="utf-8")
    return path


def test_capabilities_validate_and_cover_distinct_concerns():
    assert vc.validate() == []
    capabilities = vc.load_capabilities()
    assert {c["id"] for c in capabilities} == {
        "research", "prose", "capture", "broll", "voice", "music", "edit", "approaches", "review", "delivery", "styles",
        "sourcing",
    }
    for c in capabilities:
        assert c["skill"] == f"video-{c['id']}"
        assert c["routes"] and c["methods"] and c["quality_signals"] and c["pitfalls"]
        for route in c["routes"]:
            assert route["when"] and route["strengths"] and route["limits"]
    edit = next(c for c in capabilities if c["id"] == "edit")
    assert edit["selection"]["mode"] == "seeded"
    assert {"html-film", "hyperframes"} <= set(edit["selection"]["starter_routes"])
    assert any("custom-route" == r["id"] for r in edit["routes"])


def test_capability_skills_are_generated_and_in_sync():
    for cap in vc.load_capabilities():
        directory = vc.SKILLS_DIR / cap["skill"]
        assert (directory / "SKILL.md").is_file(), cap["skill"]
        assert (directory / "skill.json").is_file(), cap["skill"]
        md, sidecar = vc.render_capability_skill(cap)
        assert "{{" not in md
        assert f"templates/video/capabilities/{cap['id']}.json" in md
        assert "not a method mandate" in md
        assert "substitute another trusted route" in md
        assert (directory / "SKILL.md").read_text(encoding="utf-8") == md
        assert json.loads((directory / "skill.json").read_text(encoding="utf-8")) == sidecar
        assert sidecar["id"] == cap["skill"]


def test_plan_is_seeded_overridable_and_carries_full_story_directions(tmp_path):
    brief = write_brief(tmp_path)
    first = json.loads(run("plan", "--brief", str(brief), "--seed", "11", "--json").stdout)
    second = json.loads(run("plan", "--brief", str(brief), "--seed", "11", "--json").stdout)
    assert first == second
    assert first["schema"] == "vrooli.video.production-plan/v1"
    assert first["ok"] is True and first["seed"] == 11
    assert first["guidance"]["posture"] == "adaptive"
    assert first["guidance"]["directive"] and first["guidance"]["prompt_template"]
    assert first["guidance"]["invariants"] and first["guidance"]["launchpad_contract"]
    open_plan = json.loads(run(
        "plan", "--brief", str(brief), "--seed", "11", "--posture", "open",
        "--ambition", "Beat the best real launch film", "--style", "blueprint-teardown", "--json",
    ).stdout)
    assert open_plan["guidance"]["posture"] == "open"
    assert open_plan["guidance"]["ambition"] == "Beat the best real launch film"
    assert "video-style-blueprint-teardown" in open_plan["guidance"]["skills"]
    edit = next(item for item in first["capabilities"] if item["id"] == "edit")
    assert edit["selection_mode"] == "seeded"
    assert edit["selected_by"] == "seed"
    assert edit["selected_route"]["id"] in edit["starter_routes"]
    assert edit["can_substitute"] is True and edit["alternatives"]
    research = next(item for item in first["capabilities"] if item["id"] == "research")
    assert research["selected_by"] == "toolbox" and research["selected_route"] is None
    # Design tokens are extracted programmatically and directions cover the full runtime.
    director = first["director"]
    assert director["available"] is True
    assert director["scenario_style"]["standard"] == "scenario-design-tokens"
    assert director["scenario_style"]["palette"]["primary"].lower() == "#d9ff56"
    assert director["full_story_required"] is True
    assert len(director["directions"]) == 3
    assert len({d["approach"]["id"] for d in director["directions"]}) == 3
    for direction in director["directions"]:
        assert direction["full_story_required"] is True
        assert direction["target_runtime_seconds"] == 45
        beats = direction["story_beats"]
        assert beats[0]["seconds"][0] == 0
        assert beats[-1]["seconds"][1] == 45
        assert "complete" in direction["story_scope_note"].lower()

    override = json.loads(run(
        "plan", "--brief", str(brief), "--seed", "11", "--set", "edit=remotion", "--json"
    ).stdout)
    overridden = next(item for item in override["capabilities"] if item["id"] == "edit")
    assert overridden["selected_by"] == "override"
    assert overridden["selected_route"]["id"] == "remotion"
    assert "remotion" not in overridden["alternatives"]


def test_plan_seed_changes_starter_route_and_rejects_unknown_override(tmp_path):
    brief = write_brief(tmp_path)
    selected = set()
    for seed in range(1, 9):
        plan = json.loads(run("plan", "--brief", str(brief), "--seed", str(seed), "--json").stdout)
        edit = next(item for item in plan["capabilities"] if item["id"] == "edit")
        selected.add(edit["selected_route"]["id"])
    assert len(selected) >= 2
    bad = run("plan", "--brief", str(brief), "--set", "edit=not-a-route", "--json", check=False)
    assert bad.returncode == 1
    assert "not in capability" in bad.stderr


def test_capability_and_route_scaffolds_are_simple(tmp_path, monkeypatch):
    monkeypatch.setattr(vc, "CAPABILITIES_DIR", tmp_path)
    # new-capability writes a JSON record with the required extension map.
    class Args:
        id = "sound-design-extra"
        name = "Sound Design Extra"
        skill = None
    assert vc.new_capability(Args()) == 0
    path = tmp_path / "sound-design-extra.json"
    record = json.loads(path.read_text(encoding="utf-8"))
    assert record["schema"] == vc.SCHEMA and record["skill"] == "video-sound-design-extra"
    assert record["routes"] and record["methods"] and record["extension"]["validate"]
    # new-route appends a route without touching engine code.
    class RouteArgs:
        capability = "sound-design-extra"
        route = "my-tool"
        name = "My Tool"
        owner = "my-scenario"
        when = "When this route fits"
        strength = ["Fast, local"]
        limit = ["Needs explicit provenance"]
        command = ["my-tool run --help"]
        source_path = ["scenarios/my-scenario"]
        scenario = ["prompt-manager"]
        adapter = None
        skill = "my-skill"
    assert vc.new_route(RouteArgs()) == 0
    updated = json.loads(path.read_text(encoding="utf-8"))
    assert any(r["id"] == "my-tool" for r in updated["routes"])
