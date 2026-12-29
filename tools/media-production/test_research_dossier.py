import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "research_dossier.py"
sys.path.insert(0, str(HERE))
import research_dossier as rd
import episode_plan as ep


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def sourced(statement: str, *, url: str = "https://example.org/x", title: str = "",
            retrieved: str = "2026-12-22") -> dict:
    return {"id": "c", "beat": "b", "statement": statement,
            "source": {"url": url, "title": title, "retrieved_at": retrieved, "hash": "h"},
            "status": "sourced", "note": ""}


def test_new_dossier_scaffolds_claim_slots():
    doc = rd.new_dossier("a topic", claims=3)
    assert len(doc["claims"]) == 3
    assert all(c["status"] == "unverified" for c in doc["claims"])


def test_from_episode_makes_one_unique_claim_per_beat():
    plan = ep.compose(kit="math-video", runtime=600, seed=1)
    doc = rd.from_episode(plan)
    ids = [c["id"] for c in doc["claims"]]
    assert len(ids) == len(set(ids)) == len(plan["sections"])
    assert [c["beat"] for c in doc["claims"]] == [s["role"] for s in plan["sections"]]


def test_validate_blocks_unfilled_slots():
    doc = rd.new_dossier("t", claims=2)
    result = rd.validate(doc)
    assert result["unfilled"]
    assert not result["approvable"]


def test_validate_errors_on_sourced_without_source():
    doc = rd.new_dossier("t", claims=1)
    doc["claims"][0].update(statement="A claim.", status="sourced")
    result = rd.validate(doc)
    assert any("no source url or title" in e for e in result["errors"])


def test_validate_requires_retrieved_date_for_url_sources():
    doc = rd.new_dossier("t", claims=1)
    doc["claims"][0].update(statement="A claim.", status="sourced",
                            source={"url": "https://example.org", "title": "", "retrieved_at": ""})
    assert any("retrieved_at" in e for e in rd.validate(doc)["errors"])


def test_validate_accepts_a_book_citation_without_url():
    doc = rd.new_dossier("t", claims=1)
    doc["claims"][0].update(statement="A theorem.", status="sourced",
                            source={"url": "", "title": "Rudin, Principles of Mathematical Analysis", "retrieved_at": ""})
    assert rd.validate(doc)["errors"] == []
    assert rd.validate(doc)["approvable"]


def test_open_claims_block_approval_unless_allowed():
    doc = rd.new_dossier("t", claims=1)
    doc["claims"][0].update(statement="Maybe.", status="disputed")
    assert not rd.validate(doc)["approvable"]
    assert rd.validate(doc)["open"] == [doc["claims"][0]["id"]]
    assert rd.validate(doc, allow_open=True)["approvable"] is False  # still has open claims


def test_asset_needs_licence_when_collected():
    doc = rd.new_dossier("t", claims=1)
    doc["assets"] = [{"id": "a", "status": "collected", "licence": ""}]
    assert any("no licence" in e for e in rd.validate(doc)["errors"])


def test_to_citations_builds_a_companion():
    doc = rd.new_dossier("t", claims=1)
    doc["claims"][0].update(sourced("1/2+1/4+...=1", url="https://example.org/g", retrieved="2026-12-22"))
    citations = rd.to_citations(doc)
    assert citations["uncited"] == 0
    assert "https://example.org/g" in citations["claims"][0]["citation"]
    assert "retrieved 2026-12-22" in citations["claims"][0]["citation"]


def test_cli_new_validate_and_to_citations(tmp_path):
    dossier = tmp_path / "d.json"
    run("new", "--topic", "why the sky is blue", "--out", str(dossier))
    assert json.loads(dossier.read_text())["topic"] == "why the sky is blue"
    # Unfilled scaffold is not approvable, but drafting with --allow-open exits 0.
    assert run("validate", str(dossier), check=False).returncode == 1
    assert run("validate", str(dossier), "--allow-open").returncode == 0
    out = tmp_path / "c.json"
    run("to-citations", str(dossier), "--out", str(out))
    assert "claims" in json.loads(out.read_text())


def test_cli_from_episode(tmp_path):
    plan = tmp_path / "ep.json"
    plan.write_text(json.dumps(ep.compose(channel="pbs-space-time", runtime=600, seed=1)))
    out = tmp_path / "d.json"
    run("from-episode", "--plan", str(plan), "--out", str(out))
    assert len(json.loads(out.read_text())["claims"]) >= 3
