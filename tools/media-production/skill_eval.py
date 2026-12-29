#!/usr/bin/env python3
"""Evaluation harness for generated video skills.

Checks the Prompt Manager skill corpus against the authored video registries
and the launchpad/authoring contract, not just whether a string matches a
template:

- metadata/frontmatter routing (name, description, licence, sidecar);
- no unresolved template placeholders;
- launchpad ownership + guidance-posture contract in generated skills;
- every referenced repository path and referenced video skill exists;
- sidecar requires.commands point at real tools;
- fixture coverage: every registered format builds a seeded style card whose
  skills exist, every format compiles a starting craft shot plan, and the
  capability planner resolves routes to real capability records.

`evaluate_skills` accepts a skills directory and an explicit expectation list so
tests can plant defects in a temp copy and verify the harness catches them.
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SKILLS_DIR = ROOT / "scenarios" / "prompt-manager" / "store" / "skills" / "packs" / "core"
REPORT_SCHEMA = "vrooli.video.skill-eval/v1"
PATH_RE = re.compile(r"(?<![\w/.\-])((?:templates|tools|scenarios|packages|docs|resources|\.vrooli)/[A-Za-z0-9_./\-]+)")
SKILL_REF_RE = re.compile(r"`(video-[a-z0-9]+(?:-[a-z0-9]+)*)`")
OWNERSHIP_KINDS = {"format", "category", "launch", "style", "capability", "channel", "kit"}
FIXTURE_BRIEF = {
    "schema": "vrooli.video.brief/v1",
    "title": "Skill eval fixture",
    "objective": "Explain the workspace loop",
    "audience": "local builders",
    "offer": "self-hosted agent workspace",
    "success_metric": "operator review on an exact version",
    "category": "product-launch",
    "channel": "landing-page",
    "aspect": "16:9",
    "profile": "flagship",
    "runtime_seconds": 45,
    "scenario": "web-console",
    "seed": 11,
}


class SkillEvalError(Exception):
    pass


def _import_local():
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import launch_director  # noqa: F401
    import video_capabilities
    import video_craft
    import video_registry
    return video_registry, video_capabilities, video_craft


def parse_frontmatter(text: str) -> dict:
    lines = text.splitlines()
    if not lines or lines[0].strip() != "---":
        return {}
    end = next((i for i in range(1, len(lines)) if lines[i].strip() == "---"), None)
    if end is None:
        return {}
    data: dict[str, str] = {}
    for line in lines[1:end]:
        if ":" in line and not line[:1].isspace():
            key, _, value = line.partition(":")
            data[key.strip()] = value.strip().strip('"').strip("'")
    return data


NON_PATH_PHRASES = {
    "tools/sources",        # prose phrase ("tools/sources"), not a repository path
    ".vrooli/styling.json",  # scenario-relative convention file, not a repo-root path
}


def extract_paths(text: str) -> list[str]:
    paths: list[str] = []
    for match in PATH_RE.finditer(text):
        path = match.group(1).rstrip(".,;:")
        following = text[match.end(1):match.end(1) + 1]
        if following in ("<", "{", "$"):
            continue  # a path template such as templates/video/launch/approaches/<id>.json
        if "..." in path or path in NON_PATH_PHRASES:
            continue
        if path not in paths:
            paths.append(path)
    return paths


def expected_skills(skills_dir: Path | None = None) -> list[dict]:
    vr, vc, _ = _import_local()
    skills_dir = skills_dir or SKILLS_DIR
    out: list[dict] = []
    for fmt in vr.load_formats():
        if fmt.get("generate_skill"):
            out.append({
                "id": f"video-format-{fmt['id']}",
                "kind": "format",
                "record_id": fmt["id"],
                "anchor": f"templates/video/formats/{fmt['id']}.json",
            })
    categories = json.loads(vr.CATEGORIES_FILE.read_text(encoding="utf-8"))
    for category in categories.get("skills", []):
        out.append({
            "id": category["id"],
            "kind": "category",
            "record_id": category["id"],
            "anchor": "templates/video/categories.json",
        })
    for approach in vr.load_launch_approaches():
        out.append({
            "id": f"video-launch-{approach['id']}",
            "kind": "launch",
            "record_id": approach["id"],
            "anchor": "templates/video/launch/approaches.json",
        })
    for style in vr.load_styles():
        if style.get("status") == "retired":
            continue
        out.append({
            "id": f"video-style-{style['id']}",
            "kind": "style",
            "record_id": style["id"],
            "anchor": "templates/video/styles/catalog.json",
        })
    for capability in vc.load_capabilities():
        out.append({
            "id": capability["skill"],
            "kind": "capability",
            "record_id": capability["id"],
            "anchor": f"templates/video/capabilities/{capability['id']}.json",
        })
    for channel in vr.load_channels():
        out.append({
            "id": f"video-channel-{channel['id']}",
            "kind": "channel",
            "record_id": channel["id"],
            "anchor": f"templates/video/channels/{channel['id']}.json",
        })
    for kit in vr.load_kits():
        out.append({
            "id": f"video-kit-{kit['id']}",
            "kind": "kit",
            "record_id": kit["id"],
            "anchor": f"templates/video/kits/{kit['id']}.json",
        })
    out.append({
        "id": "launch-video",
        "kind": "destination",
        "record_id": "launch-video",
        "anchor": None,
    })
    return out


def _reference_exists(token: str, skills_dir: Path, root: Path) -> bool:
    if (
        (skills_dir / token).is_dir()
        or (root / "scenarios" / token).is_dir()
        or (root / "packages" / token).is_dir()
    ):
        return True
    # Scenario-owned skills live at scenarios/<scenario>/skills/<id>.
    return any((root / "scenarios").glob(f"*/skills/{token}"))


def evaluate_skills(skills_dir: Path | None = None, expected: list[dict] | None = None,
                    root: Path | None = None, *, include_fixture: bool = True) -> dict:
    vr, vc, vcraft = _import_local()
    skills_dir = Path(skills_dir) if skills_dir else SKILLS_DIR
    root = Path(root) if root else ROOT
    expected = expected if expected is not None else expected_skills(skills_dir)
    findings: list[dict] = []

    def add(skill: str, severity: str, code: str, message: str):
        findings.append({"skill": skill, "severity": severity, "code": code, "message": message})

    for exp in expected:
        skill_id = exp["id"]
        directory = skills_dir / skill_id
        if not directory.is_dir():
            add(skill_id, "error", "missing_skill_directory", f"{directory} does not exist")
            continue
        skill_path = directory / "SKILL.md"
        sidecar_path = directory / "skill.json"
        if not skill_path.is_file():
            add(skill_id, "error", "missing_skill_md", "SKILL.md is missing")
            continue
        if not sidecar_path.is_file():
            add(skill_id, "error", "missing_sidecar", "skill.json is missing")
        text = skill_path.read_text(encoding="utf-8")
        if len(text.splitlines()) > 600:
            add(skill_id, "warning", "skill_too_long", f"SKILL.md has {len(text.splitlines())} lines; keep it a thin router")
        if "{{" in text:
            add(skill_id, "error", "unresolved_placeholder", "SKILL.md contains an unresolved {{...}} placeholder")
        front = parse_frontmatter(text)
        if not front:
            add(skill_id, "error", "missing_frontmatter", "SKILL.md has no parseable frontmatter")
        else:
            if front.get("name") != skill_id:
                add(skill_id, "error", "frontmatter_name_mismatch", f"name={front.get('name')!r} does not match directory")
            if len(front.get("description", "")) < 40:
                add(skill_id, "error", "weak_description", "frontmatter description is missing or too short for routing")
            if not front.get("license"):
                add(skill_id, "error", "missing_license", "frontmatter license is missing")
        if sidecar_path.is_file():
            try:
                sidecar = json.loads(sidecar_path.read_text(encoding="utf-8"))
            except json.JSONDecodeError as error:
                add(skill_id, "error", "invalid_sidecar", f"skill.json is invalid JSON: {error}")
                sidecar = {}
            if sidecar:
                if sidecar.get("id") != skill_id:
                    add(skill_id, "error", "sidecar_id_mismatch", f"skill.json id={sidecar.get('id')!r}")
                if sidecar.get("entry") != "SKILL.md":
                    add(skill_id, "error", "sidecar_entry_mismatch", "skill.json entry must be SKILL.md")
                if not sidecar.get("description"):
                    add(skill_id, "error", "sidecar_missing_description", "skill.json description is empty")
                for command in (sidecar.get("requires") or {}).get("commands", []):
                    if not isinstance(command, str) or not command.strip():
                        add(skill_id, "error", "bad_required_command", f"invalid requires.commands entry: {command!r}")
                        continue
                    match = re.search(r"(?:^|\s)((?:tools|packages|scenarios|templates)/[A-Za-z0-9_./\-]+)", command)
                    if match and not (root / match.group(1)).exists():
                        add(skill_id, "error", "dead_required_command_path", f"requires.commands references missing path {match.group(1)}")
        if exp.get("kind") in OWNERSHIP_KINDS:
            if "What this skill owns" not in text or "What the agent/production owns" not in text:
                add(skill_id, "error", "missing_launchpad_ownership", "skill omits what the skill owns vs what the agent/production owns")
            if "launchpads, not ceilings" not in text and "Guidance postures" not in text:
                add(skill_id, "error", "missing_guidance_posture_contract", "skill omits the shared guidance posture contract")
        anchor = exp.get("anchor")
        if anchor and anchor not in text:
            add(skill_id, "error", "missing_data_anchor", f"skill does not point at its authored record ({anchor})")
        for path in extract_paths(text):
            if not (root / path).exists():
                add(skill_id, "error", "dead_path", f"referenced repository path does not exist: {path}")
        for ref in sorted(set(SKILL_REF_RE.findall(text))):
            if ref == skill_id:
                continue
            if not _reference_exists(ref, skills_dir, root):
                add(skill_id, "error", "missing_skill_ref", f"referenced video skill or scenario does not exist: {ref}")

    fixture_summary = {"formats": 0, "style_cards": 0, "craft_plans": 0, "capability_plan": False}
    if include_fixture:
        for fmt in vr.load_formats():
            fixture_summary["formats"] += 1
            try:
                card = vr.build_style_card(fmt, 11, fmt["id"])
            except Exception as error:  # noqa: BLE001
                add(fmt["id"], "error", "fixture_style_card_failed", str(error))
                continue
            fixture_summary["style_cards"] += 1
            for ref in card.get("skills", []):
                if not _reference_exists(ref, skills_dir, root):
                    add(fmt["id"], "error", "fixture_missing_skill", f"style card references missing skill {ref}")
            try:
                plan = vcraft.plan_format(fmt["id"], seed=11)
                if len(plan.get("beats", [])) != len(fmt.get("structure", [])):
                    add(fmt["id"], "error", "fixture_craft_plan_beats", "craft plan beat count differs from format structure")
                else:
                    fixture_summary["craft_plans"] += 1
            except Exception as error:  # noqa: BLE001
                add(fmt["id"], "error", "fixture_craft_plan_failed", str(error))
        try:
            plan = vc.plan_production(FIXTURE_BRIEF)
            records = {c["id"]: c for c in vc.load_capabilities()}
            if not plan.get("ok"):
                add("capability-plan", "error", "fixture_capability_plan_failed", "plan returned ok=false")
            else:
                fixture_summary["capability_plan"] = True
            for capability in plan.get("capabilities", []):
                record = records.get(capability.get("id"))
                if not record:
                    add("capability-plan", "error", "fixture_unknown_capability", capability.get("id", "?"))
                    continue
                if capability.get("skill") != record["skill"] or not (skills_dir / record["skill"]).is_dir():
                    add("capability-plan", "error", "fixture_missing_capability_skill", record["skill"])
                known_routes = {r["id"] for r in record["routes"]}
                for route_id in capability.get("route_ids", []):
                    if route_id not in known_routes:
                        add(record["id"], "error", "fixture_unknown_route", f"plan route {route_id!r} missing from record")
                selected = capability.get("selected_route")
                if selected and selected.get("id") not in known_routes and selected.get("id") != "custom-route":
                    add(record["id"], "error", "fixture_unknown_selected_route", f"selected route {selected.get('id')!r}")
                for route in record["routes"]:
                    route_skill = route.get("skill")
                    if route_skill and not _reference_exists(route_skill, skills_dir, root):
                        add(record["id"], "error", "fixture_missing_route_skill", route_skill)
        except Exception as error:  # noqa: BLE001
            add("capability-plan", "error", "fixture_capability_plan_failed", str(error))

    errors = [f for f in findings if f["severity"] == "error"]
    warnings = [f for f in findings if f["severity"] == "warning"]
    kinds: dict[str, int] = {}
    for exp in expected:
        kinds[exp.get("kind", "unknown")] = kinds.get(exp.get("kind", "unknown"), 0) + 1
    return {
        "schema": REPORT_SCHEMA,
        "ok": not errors,
        "summary": {
            "skills_checked": len(expected),
            "by_kind": kinds,
            "errors": len(errors),
            "warnings": len(warnings),
            "fixture": fixture_summary,
        },
        "findings": findings,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    p_run = sub.add_parser("run", help="Evaluate generated video skills")
    p_run.add_argument("--skills-dir")
    p_run.add_argument("--json", action="store_true")
    p_exp = sub.add_parser("expected", help="List expected generated skill ids")
    p_exp.add_argument("--json", action="store_true")
    args = parser.parse_args()
    try:
        if args.cmd == "expected":
            expected = expected_skills()
            if args.json:
                print(json.dumps(expected, indent=2))
            else:
                for item in expected:
                    print(f"{item['kind']:<10} {item['id']}")
            return 0
        report = evaluate_skills(Path(args.skills_dir) if args.skills_dir else None)
        if args.json:
            print(json.dumps(report, indent=2))
        else:
            summary = report["summary"]
            print(f"{'ok' if report['ok'] else 'FAIL'}: {summary['skills_checked']} skills checked "
                  f"({summary['errors']} errors, {summary['warnings']} warnings); fixture "
                  f"{summary['fixture']}")
            for finding in report["findings"]:
                print(f"  [{finding['severity']}] {finding['skill']}: {finding['code']} — {finding['message']}")
        return 0 if report["ok"] else 1
    except Exception as error:  # noqa: BLE001
        print("ERROR:", error, file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
