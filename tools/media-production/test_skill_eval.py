import json
import shutil
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "skill_eval.py"
sys.path.insert(0, str(HERE))
import skill_eval as se


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def test_current_skill_corpus_passes_contract_and_fixture_checks():
    report = se.evaluate_skills()
    assert report["ok"], json.dumps(report["findings"][:10], indent=2)
    assert report["summary"]["skills_checked"] >= 70
    assert report["summary"]["fixture"]["formats"] >= 37
    assert report["summary"]["fixture"]["style_cards"] == report["summary"]["fixture"]["formats"]
    assert report["summary"]["fixture"]["craft_plans"] == report["summary"]["fixture"]["formats"]
    assert report["summary"]["fixture"]["capability_plan"] is True


def test_planted_skill_defects_are_caught(tmp_path):
    skill_id = "video-format-winning-ad-remix"
    source = se.SKILLS_DIR / skill_id
    expected = [{
        "id": skill_id,
        "kind": "format",
        "record_id": "winning-ad-remix",
        "anchor": "templates/video/formats/winning-ad-remix.json",
    }]

    def evaluate_mutated(mutate) -> dict:
        root = tmp_path / f"case-{mutate.__name__}"
        target = root / skill_id
        target.mkdir(parents=True)
        shutil.copy(source / "SKILL.md", target / "SKILL.md")
        shutil.copy(source / "skill.json", target / "skill.json")
        mutate(target)
        return se.evaluate_skills(root, expected=expected, root=ROOT, include_fixture=False)

    def codes(report):
        return {f["code"] for f in report["findings"] if f["severity"] == "error"}

    clean = se.evaluate_skills(source.parent, expected=expected, root=ROOT, include_fixture=False)
    assert clean["ok"]

    def drop_ownership(target):
        text = (target / "SKILL.md").read_text()
        head, _, _ = text.partition("What this skill owns")
        (target / "SKILL.md").write_text(head)
    assert "missing_launchpad_ownership" in codes(evaluate_mutated(drop_ownership))

    def dead_path(target):
        text = (target / "SKILL.md").read_text()
        (target / "SKILL.md").write_text(text + "\nSee `templates/video/formats/does-not-exist.json`.\n")
    assert "dead_path" in codes(evaluate_mutated(dead_path))

    def missing_skill_ref(target):
        text = (target / "SKILL.md").read_text()
        (target / "SKILL.md").write_text(text + "\nUse `video-format-does-not-exist`.\n")
    assert "missing_skill_ref" in codes(evaluate_mutated(missing_skill_ref))

    def empty_description(target):
        text = (target / "SKILL.md").read_text()
        lines = text.splitlines()
        for i, line in enumerate(lines[:15]):
            if line.startswith("description:"):
                lines[i] = 'description: ""'
        (target / "SKILL.md").write_text("\n".join(lines) + "\n")
    assert "weak_description" in codes(evaluate_mutated(empty_description))

    def bad_sidecar(target):
        sidecar = json.loads((target / "skill.json").read_text())
        sidecar["id"] = "wrong-id"
        (target / "skill.json").write_text(json.dumps(sidecar))
    assert "sidecar_id_mismatch" in codes(evaluate_mutated(bad_sidecar))

    def unresolved_placeholder(target):
        text = (target / "SKILL.md").read_text()
        (target / "SKILL.md").write_text(text + "\n{{UNRESOLVED}}\n")
    assert "unresolved_placeholder" in codes(evaluate_mutated(unresolved_placeholder))

    def dead_required_command(target):
        sidecar = json.loads((target / "skill.json").read_text())
        sidecar["requires"]["commands"].append("python3 tools/media-production/does-not-exist.py")
        (target / "skill.json").write_text(json.dumps(sidecar))
    assert "dead_required_command_path" in codes(evaluate_mutated(dead_required_command))

    def drop_anchor(target):
        text = (target / "SKILL.md").read_text().replace("templates/video/formats/winning-ad-remix.json", "the format record")
        (target / "SKILL.md").write_text(text)
    assert "missing_data_anchor" in codes(evaluate_mutated(drop_anchor))


def test_cli_expected_and_run_report():
    expected = json.loads(run("expected", "--json").stdout)
    ids = {item["id"] for item in expected}
    assert {"video-production", "video-marketing-ads", "video-format-winning-ad-remix",
            "video-style-paper-lightbox", "video-edit", "launch-video"} <= ids
    report = json.loads(run("run", "--json").stdout)
    assert report["ok"] is True
    assert report["schema"] == se.REPORT_SCHEMA
