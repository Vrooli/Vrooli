import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "studio_plan.py"
sys.path.insert(0, str(HERE))
import studio_plan as sp


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def test_sources_lists_channels_and_kits():
    out = json.loads(run("sources", "--json").stdout)
    ids = {s["id"] for s in out["sources"]}
    assert {"kurzgesagt", "3blue1brown", "math-video"} <= ids
    assert any(s["kind"] == "channel" for s in out["sources"])
    assert any(s["kind"] == "kit" for s in out["sources"])


def test_plan_mixes_spine_and_look_into_a_remix():
    plan = sp.compose(channel="kurzgesagt", topic="the end of the universe", seed=3)
    assert plan["schema"] == "vrooli.video.production-plan/v1"
    # spine lends the narrative + format; look is a *different* source
    assert plan["spine"]["source_id"] == "kurzgesagt"
    assert plan["look"]["source_id"] and plan["look"]["source_id"] != "kurzgesagt"
    assert plan["look"]["auto_mixed"] is True
    # the format comes from the spine's own routes
    assert plan["spine"]["format"] in sp.routes_of(sp.find_anchor("kurzgesagt")[0])["formats"]
    # captions are always a graft from a caption kit
    assert plan["captions"]["source_id"] in sp.load_caption_kits()
    # a two-source mix is low clone risk
    assert plan["clone_risk"] == "low"


def test_explicit_style_graft_is_honoured():
    plan = sp.compose(kit="math-video", visual="manim-math", seed=1)
    assert plan["look"]["source_kind"] == "style"
    assert plan["look"]["style"] == "manim-math"
    assert plan["spine"]["source_id"] == "math-video"


def test_single_source_mix_flags_elevated_clone_risk():
    # Pin the look to the spine itself and the packaging to the spine:
    # only the caption graft remains, so the plan is a near-clone and must say so.
    plan = sp.compose(channel="kurzgesagt", visual="kurzgesagt", packaging="kurzgesagt", caption="clean-explainer", seed=1)
    assert plan["clone_risk"] == "elevated"
    assert "remix" in plan["fair_use"]


def test_capabilities_and_adapters_are_the_union_of_sources():
    plan = sp.compose(channel="kurzgesagt", visual="3blue1brown", seed=1)
    spine_caps = set(sp.routes_of(sp.find_anchor("kurzgesagt")[0])["capabilities"])
    look_caps = set(sp.routes_of(sp.find_anchor("3blue1brown")[0])["capabilities"])
    assert spine_caps | look_caps <= set(plan["capabilities"])
    assert set(sp.BASE_CAPABILITIES) <= set(plan["capabilities"])
    assert "manim" in plan["adapters"]  # borrowed from the 3blue1brown look route


def test_educational_plans_require_cited_research():
    plan = sp.compose(channel="pbs-space-time", seed=1)
    assert plan["research"]["required"] is True
    assert plan["research"]["citations"] is True
    assert "research" in plan["capabilities"]


def test_handoff_carries_copy_without_constraints():
    plan = sp.compose(channel="kurzgesagt", topic="black holes", seed=1)
    handoff = plan["handoff"]
    assert "black holes" in handoff
    assert "Never:" in handoff
    assert plan["copy_without"] and plan["copy_without"][0] in handoff


def test_plan_requires_exactly_one_spine():
    try:
        sp.compose(channel="kurzgesagt", kit="math-video")
    except sp.PlanError:
        pass
    else:
        raise AssertionError("expected PlanError when both --channel and --kit are given")


def test_unknown_spine_is_rejected():
    try:
        sp.compose(channel="does-not-exist")
    except sp.PlanError:
        pass
    else:
        raise AssertionError("expected PlanError for an unknown spine source")


def test_every_source_composes_a_clean_mixed_plan():
    # This is the decision tree's own coverage gate.
    assert sp.validation_errors() == []
    completed = run("validate")
    assert "ok:" in completed.stdout


def test_gate_catches_a_source_that_cannot_compose(monkeypatch):
    bad = {"id": "no-routes", "name": "No Routes", "schema": "vrooli.video.channel/v1", "kind": "educational"}
    monkeypatch.setattr(sp, "load_channels", lambda: [bad])
    monkeypatch.setattr(sp, "load_kits", lambda: [])
    errors = sp.validation_errors()
    assert errors and "no-routes" in errors[0]
