import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "episode_plan.py"
sys.path.insert(0, str(HERE))
import episode_plan as ep


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def test_plan_sections_are_contiguous_and_sum_to_runtime():
    plan = ep.compose(channel="pbs-space-time", topic="why time slows near mass", seed=1)
    runtime = plan["runtime_seconds"]["target"]
    sections = plan["sections"]
    assert len(sections) >= 3
    assert sections[0]["start_seconds"] == 0.0
    assert abs(sections[-1]["end_seconds"] - runtime) < 0.5
    for prev, cur in zip(sections, sections[1:]):
        assert abs(cur["start_seconds"] - prev["end_seconds"]) < 1e-6
    # budgets are real and scale with the beats
    assert plan["narration_words"] == sum(s["narration_words"] for s in sections)
    assert plan["shot_budget"] == sum(s["shot_budget"] for s in sections)
    assert all(s["narration_words"] > 0 and s["shot_budget"] >= 1 for s in sections)


def test_runtime_is_clamped_into_the_format_band():
    # archive-documentary band is 600-1500s
    plan = ep.compose(kit="archive-documentary", runtime=1200, seed=1)
    assert plan["runtime_seconds"]["target"] == 1200
    tiny = ep.compose(kit="archive-documentary", runtime=5, seed=1)
    assert tiny["runtime_seconds"]["target"] == tiny["runtime_seconds"]["min"] >= 600
    huge = ep.compose(kit="archive-documentary", runtime=99999, seed=1)
    assert huge["runtime_seconds"]["target"] == huge["runtime_seconds"]["max"] <= 1500


def test_plan_is_long_form_not_a_short():
    plan = ep.compose(channel="pbs-space-time", seed=1)
    assert plan["runtime_seconds"]["target"] >= 600  # 10+ minutes: the whole point
    assert plan["shot_budget"] > 20


def test_educational_plans_carry_a_citation_appendix():
    plan = ep.compose(channel="kurzgesagt", seed=1)
    assert plan["claims"], "an educational episode must scaffold citation slots"
    assert all(c["status"] == "needs-source" for c in plan["claims"])
    assert len(plan["claims"]) == len(plan["sections"])


def test_validate_passes_a_fresh_plan():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    assert ep.validate(plan) == []


def test_citation_gate_fails_an_uncited_claim():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    plan["claims"][0]["text"] = "A stated fact with no source."
    errors = ep.validate(plan)
    assert any("no citation" in e for e in errors)


def test_citation_gate_passes_a_cited_claim():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    plan["claims"][0].update(text="e^(iπ)+1=0.", citation="Euler, 1748", status="sourced")
    assert ep.validate(plan) == []


def test_validate_catches_non_contiguous_sections():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    plan["sections"][1]["start_seconds"] += 5  # introduce a gap
    errors = ep.validate(plan)
    assert any("starts at" in e or "end" in e for e in errors)


def test_validate_rejects_wrong_schema():
    assert any("schema" in e for e in ep.validate({"schema": "nope", "sections": []}))


def test_every_source_composes_a_valid_long_form_plan():
    # The long-form planner's own coverage gate.
    assert ep.validation_errors() == []


def test_shots_are_contiguous_within_limits():
    plan = ep.compose(channel="pbs-space-time", runtime=900, seed=1)
    for section in plan["sections"]:
        shots = section["shots"]
        assert shots, "every beat must carry a timed shot plan"
        assert abs(shots[0]["start_seconds"] - section["start_seconds"]) < 1e-6
        assert abs(shots[-1]["end_seconds"] - section["end_seconds"]) < 1e-6
        for prev, cur in zip(shots, shots[1:]):
            assert abs(cur["start_seconds"] - prev["end_seconds"]) < 1e-6
        for shot in shots:
            assert 0.8 <= shot["duration_seconds"] <= 12.001
        assert section["shot_budget"] == len(shots)


def test_validate_catches_a_shot_that_exceeds_the_limit():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    plan["sections"][0]["shots"][0]["end_seconds"] = plan["sections"][0]["shots"][0]["start_seconds"] + 30
    errors = ep.validate(plan)
    assert any("12s shot limit" in e for e in errors)


def test_cli_writes_and_validates(tmp_path):
    out = tmp_path / "ep.json"
    run("plan", "--kit", "archive-documentary", "--topic", "the deepest trench", "--runtime", "900", "--out", str(out))
    doc = json.loads(out.read_text())
    assert doc["runtime_seconds"]["target"] == 900
    assert "ok:" in run("validate", str(out)).stdout
