import copy
import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "video_craft.py"
sys.path.insert(0, str(HERE))
import video_craft as vc


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def test_reference_data_validates_and_is_rich():
    assert vc.validate() == []
    docs = vc.load_docs()
    assert len(docs["shots"]["shot_cards"]) >= 8
    assert len(docs["shots"]["joins"]) >= 10
    assert len(docs["shots"]["camera_families"]) >= 3
    assert len(docs["motion"]["physics"]) >= 4
    assert len(docs["sound"]["palettes"]) >= 5
    assert len(docs["ui_motion"]["interactions"]) >= 6
    assert len(docs["sources"]["sources"]) >= 4
    for source in docs["sources"]["sources"]:
        assert source["license"] and source["repo"] and source["url"]
        assert source["contributes"]
    assert docs["motion"]["durations_frames"]["translate"]["median"] == 12
    assert "page chrome" in " ".join(docs["shots"]["review_rules"]).lower() or docs["type_layout"]["banned_page_chrome"]


def test_planted_defects_are_caught():
    docs = vc.load_docs()
    bad = copy.deepcopy(docs)
    bad["motion"]["schema"] = "wrong"
    assert any("motion: schema" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["shots"]["joins"].append(dict(bad["shots"]["joins"][0]))
    assert any("duplicate id" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["shots"]["shot_cards"][0]["duration_seconds"] = [5, 2]
    assert any("duration_seconds" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["shots"]["shot_cards"][0]["roles"] = ["nonsense"]
    assert any("roles" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["sound"]["direction_recipes"][0]["joins"].append("missing-join")
    assert any("unknown join" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["type_layout"]["banned_page_chrome"] = []
    assert any("banned_page_chrome" in e for e in vc.validate_docs(bad))

    bad = copy.deepcopy(docs)
    bad["sources"]["sources"][0]["license"] = ""
    assert any("missing license" in e for e in vc.validate_docs(bad))


def test_plan_is_seeded_and_uses_format_structure():
    first = vc.plan_format("winning-ad-remix", seed=7)
    second = vc.plan_format("winning-ad-remix", seed=7)
    assert first == second
    assert first["schema"] == vc.PLAN_SCHEMA
    assert first["format_id"] == "winning-ad-remix"
    assert len(first["beats"]) == 4
    assert first["beats"][0]["class"] == "hook"
    assert first["beats"][-1]["class"] == "cta"
    assert first["beats"][0]["join_from_previous"] is None
    assert first["beats"][1]["join_from_previous"]["id"]
    assert all(beat["shot_card"]["id"] for beat in first["beats"])
    assert first["craft_priors"]["end_hold_max_seconds"] > 0
    assert first["craft_priors"]["page_chrome_banned"]
    scaled = vc.plan_format("winning-ad-remix", seed=7, runtime_seconds=30)
    assert scaled["beats"][-1]["seconds"][1] == 30.0
    styled = vc.plan_format("winning-ad-remix", seed=7, style_id="swiss-motion")
    assert styled["style"]["id"] == "swiss-motion"


def test_cli_lists_and_shows_reference_entries():
    listed = run("list", "shots").stdout
    assert "hook-object-arrival" in listed
    shown = json.loads(run("show", "numeral-carry").stdout)
    assert shown["kind"] == "shots.joins"
    assert shown["entry"]["frames"] == [20, 30]
    plan = json.loads(run("plan", "--format", "faceless-promo", "--seed", "3", "--json").stdout)
    assert plan["format_id"] == "faceless-promo"
    failed = run("show", "does-not-exist", check=False)
    assert failed.returncode != 0


def test_unknown_format_and_style_fail_clearly():
    try:
        vc.plan_format("not-a-format", seed=1)
        raise AssertionError("expected failure")
    except vc.CraftError as error:
        assert "unknown format" in str(error)
    try:
        vc.plan_format("winning-ad-remix", seed=1, style_id="nope")
        raise AssertionError("expected failure")
    except vc.CraftError as error:
        assert "unknown style" in str(error)
