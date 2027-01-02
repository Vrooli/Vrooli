#!/usr/bin/env python3
"""Video capability registry, skill generator and seeded production planner.

Video production is split into small capabilities (research, prose, capture,
b-roll, voice, music, edit, approaches, review, delivery). Each capability is
one JSON record in `templates/video/capabilities/` listing the routes/tools that
can satisfy it, their limits and provenance, working methods that are strong
defaults rather than mandates, and how to extend it.

This tool:
- validates the capability registry (also invoked by video_registry.py);
- renders one thin Prompt Manager skill per capability (`video-<id>`);
- builds a deterministic, seeded production plan from a brief, with overrides
  and an optional launch direction/scenario-style extraction;
- scaffolds new capabilities/routes so adding a tool or approach is simple.

Nothing here locks an agent into one route or renderer: a plan records starting
suggestions and alternatives, and any trusted route may be substituted (add a
record when the route should recur).
"""
from __future__ import annotations

import argparse
import json
import random
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CAPABILITIES_DIR = ROOT / "templates" / "video" / "capabilities"
CAPABILITY_TEMPLATE = ROOT / "templates" / "video" / "capability-skill-template.md"
ADAPTERS_DIR = ROOT / "templates" / "video" / "adapters"
FORMATS_DIR = ROOT / "templates" / "video" / "formats"
GUIDANCE_FILE = ROOT / "templates" / "video" / "guidance" / "postures.json"
QUALITY_CONFIG_FILE = ROOT / "scenarios" / "video-studio" / "config" / "quality.json"
SKILLS_DIR = ROOT / "scenarios" / "prompt-manager" / "store" / "skills" / "packs" / "core"
SCENARIOS_DIR = ROOT / "scenarios"
DATE = "2026-12-16"
SCHEMA = "vrooli.video.capability/v1"
PLAN_SCHEMA = "vrooli.video.production-plan/v1"
BRIEF_SCHEMA = "vrooli.video.brief/v1"
KEBAB = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")
REQUIRED = [
    "schema", "id", "name", "skill", "description", "concern", "purpose",
    "when_to_use", "inputs", "outputs", "selection", "requires", "routes",
    "methods", "quality_signals", "pitfalls", "extension", "related_skills", "sources",
]


class CapabilityError(Exception):
    pass


def display_path(path: Path) -> str:
    try:
        return str(path.relative_to(ROOT))
    except ValueError:
        return str(path)


def load_capabilities() -> list[dict]:
    if not CAPABILITIES_DIR.is_dir():
        return []
    records = []
    for path in sorted(CAPABILITIES_DIR.glob("*.json")):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError as error:
            raise CapabilityError(f"{path.relative_to(ROOT)}: invalid JSON: {error}") from error
        data["_path"] = str(path.relative_to(ROOT))
        records.append(data)
    return records


def load_adapters() -> dict[str, dict]:
    records = {}
    if not ADAPTERS_DIR.is_dir():
        return records
    for path in sorted(ADAPTERS_DIR.glob("*.json")):
        data = json.loads(path.read_text(encoding="utf-8"))
        records[data.get("id", path.stem)] = data
    return records


def load_guidance(posture_override: str | None = None) -> dict:
    if not GUIDANCE_FILE.is_file():
        raise CapabilityError("missing templates/video/guidance/postures.json")
    doc = json.loads(GUIDANCE_FILE.read_text(encoding="utf-8"))
    if doc.get("schema") != "vrooli.video.guidance/v1":
        raise CapabilityError("guidance schema must be vrooli.video.guidance/v1")
    posture = posture_override or doc.get("default_posture", "adaptive")
    if posture == "unrecorded":
        posture = "adaptive"
    postures = doc.get("postures") or {}
    if posture not in postures or posture == "unrecorded":
        raise CapabilityError(f"posture must be one of strict, adaptive, open; got {posture_override!r}")
    return {
        "schema": doc["schema"],
        "source": "templates/video/guidance/postures.json",
        "default_posture": doc.get("default_posture", "adaptive"),
        "posture": posture,
        "posture_definition": postures[posture],
        "invariants": doc.get("invariants", []),
        "launchpad_contract": doc.get("launchpad_contract", {}),
    }


def guidance_skill_section() -> str:
    doc = load_guidance()
    lines = [
        "### Guidance postures (skills are launchpads, not ceilings)",
        "",
        "The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. "
        "Hard invariants apply in every posture:",
    ]
    lines += [f"- {item}" for item in doc.get("invariants", [])]
    lines.append("")
    for name in ("strict", "adaptive", "open"):
        definition = (json.loads(GUIDANCE_FILE.read_text(encoding="utf-8")).get("postures") or {}).get(name) or {}
        lines.append(f"- **{name}** — {definition.get('label', name)}: {definition.get('summary', '')}")
    contract = doc.get("launchpad_contract") or {}
    if contract.get("what_a_skill_owns"):
        lines.append("")
        lines.append("What this skill owns:")
        lines.extend(f"- {item}" for item in contract.get("what_a_skill_owns", []))
    if contract.get("what_the_agent_owns"):
        lines.append("What the agent/production owns:")
        lines.extend(f"- {item}" for item in contract.get("what_the_agent_owns", []))
    if contract.get("minimum_departure_record"):
        fields = ", ".join(f"`{key}`" for key in contract["minimum_departure_record"].keys())
        lines.append("")
        lines.append(f"Record every departure from selected guidance in `guidance.deviations` ({fields}) with the stronger alternative and why. "
                     "`video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.")
    return "\n".join(lines)


def validate() -> list[str]:
    errors: list[str] = []
    capabilities = load_capabilities()
    if not capabilities:
        return ["no capability records found in templates/video/capabilities"]
    adapters = load_adapters()
    seen_ids: set[str] = set()
    seen_skills: set[str] = set()
    for cap in capabilities:
        label = cap.get("id", cap.get("_path", "?"))
        for key in REQUIRED:
            if key not in cap or cap[key] in ("", None, []):
                errors.append(f"capability {label}: missing or empty required field {key!r}")
        if cap.get("schema") != SCHEMA:
            errors.append(f"capability {label}: schema must be {SCHEMA}")
        cid = cap.get("id", "")
        if not KEBAB.match(str(cid)):
            errors.append(f"capability {label}: id must be kebab-case")
        if cid in seen_ids:
            errors.append(f"capability {label}: duplicate id")
        seen_ids.add(cid)
        if cap.get("_path") != f"templates/video/capabilities/{cid}.json":
            errors.append(f"capability {label}: file name must match id ({cap.get('_path')})")
        skill = str(cap.get("skill", ""))
        if not KEBAB.match(skill) or not skill.startswith("video-"):
            errors.append(f"capability {label}: skill must be kebab-case starting with video-")
        if skill in seen_skills:
            errors.append(f"capability {label}: duplicate skill id {skill!r}")
        seen_skills.add(skill)
        for key in ("when_to_use", "inputs", "outputs", "quality_signals", "pitfalls", "related_skills", "sources"):
            value = cap.get(key)
            if not isinstance(value, list) or not value or not all(isinstance(v, str) and v.strip() for v in value):
                errors.append(f"capability {label}: {key} must be a non-empty list of strings")
        routes = cap.get("routes")
        if not isinstance(routes, list) or not routes:
            errors.append(f"capability {label}: routes must be a non-empty list")
            routes = []
        route_ids: list[str] = []
        routes_by_id: dict[str, dict] = {}
        for route in routes:
            if not isinstance(route, dict):
                errors.append(f"capability {label}: each route must be an object")
                continue
            rid = route.get("id", "?")
            if not KEBAB.match(str(rid)):
                errors.append(f"capability {label}: route {rid!r} id must be kebab-case")
            if rid in routes_by_id:
                errors.append(f"capability {label}: duplicate route id {rid!r}")
            routes_by_id[rid] = route
            route_ids.append(rid)
            for key in ("id", "name", "owner", "when"):
                if not str(route.get(key, "")).strip():
                    errors.append(f"capability {label}/{rid}: route missing {key}")
            for key in ("strengths", "limits"):
                value = route.get(key)
                if not isinstance(value, list) or not value or not all(isinstance(v, str) and v.strip() for v in value):
                    errors.append(f"capability {label}/{rid}: {key} must be a non-empty list of strings")
            adapter = route.get("adapter")
            if adapter is not None:
                if adapter not in adapters:
                    errors.append(f"capability {label}/{rid}: unknown adapter {adapter!r}")
                elif adapters[adapter].get("status") == "retired":
                    errors.append(f"capability {label}/{rid}: adapter {adapter!r} is retired")
            for scenario in route.get("scenarios", []) or []:
                if not (SCENARIOS_DIR / scenario).is_dir():
                    errors.append(f"capability {label}/{rid}: unknown scenario {scenario!r}")
            for key in ("commands", "source_paths", "scenarios"):
                value = route.get(key, [])
                if value is not None and (not isinstance(value, list) or not all(isinstance(v, str) for v in value)):
                    errors.append(f"capability {label}/{rid}: {key} must be a list of strings")
        selection = cap.get("selection") or {}
        mode = selection.get("mode")
        if mode not in {"all", "seeded"}:
            errors.append(f"capability {label}: selection.mode must be 'all' or 'seeded'")
        starters = selection.get("starter_routes") or []
        if mode == "seeded":
            if not isinstance(starters, list) or not starters:
                errors.append(f"capability {label}: seeded selection needs starter_routes")
            else:
                if len(set(starters)) != len(starters):
                    errors.append(f"capability {label}: starter_routes must be unique")
                for rid in starters:
                    if rid not in routes_by_id:
                        errors.append(f"capability {label}: starter route {rid!r} not found")
                    else:
                        route = routes_by_id[rid]
                        adapter = route.get("adapter")
                        if adapter and adapters.get(adapter, {}).get("status") in {"planned", "retired"}:
                            errors.append(f"capability {label}: starter route {rid!r} uses non-usable adapter {adapter!r}")
        elif starters:
            errors.append(f"capability {label}: selection.mode 'all' must not declare starter_routes")
        methods = cap.get("methods")
        if not isinstance(methods, list) or not methods:
            errors.append(f"capability {label}: methods must be a non-empty list")
        else:
            mids = set()
            for item in methods:
                if not isinstance(item, dict):
                    errors.append(f"capability {label}: each method must be an object")
                    continue
                mid = item.get("id", "?")
                if not KEBAB.match(str(mid)):
                    errors.append(f"capability {label}: method id {mid!r} must be kebab-case")
                if mid in mids:
                    errors.append(f"capability {label}: duplicate method id {mid!r}")
                mids.add(mid)
                for key in ("id", "name", "guidance"):
                    if not str(item.get(key, "")).strip():
                        errors.append(f"capability {label}/{mid}: method missing {key}")
        requires = cap.get("requires") or {}
        if not isinstance(requires, dict):
            errors.append(f"capability {label}: requires must be an object")
        else:
            for scenario in requires.get("scenarios", []) or []:
                if not (SCENARIOS_DIR / scenario).is_dir():
                    errors.append(f"capability {label}: requires unknown scenario {scenario!r}")
            for key in ("scenarios", "commands"):
                value = requires.get(key, [])
                if not isinstance(value, list) or not all(isinstance(v, str) for v in value):
                    errors.append(f"capability {label}: requires.{key} must be a list of strings")
        extension = cap.get("extension") or {}
        if not isinstance(extension, dict):
            errors.append(f"capability {label}: extension must be an object")
        else:
            for key in ("how", "paths", "validate"):
                value = extension.get(key)
                if not value or (isinstance(value, list) and not all(isinstance(v, str) and v.strip() for v in value)):
                    errors.append(f"capability {label}: extension.{key} is required")
    try:
        load_guidance()
    except Exception as error:  # noqa: BLE001
        errors.append(f"guidance contract failed to load: {error}")
    return errors


def bullet_list(items: list[str]) -> str:
    return "\n".join(f"- {item}" for item in items)


def render_capability_skill(cap: dict) -> tuple[str, dict]:
    template = CAPABILITY_TEMPLATE.read_text(encoding="utf-8")
    routes_md_parts = []
    for route in cap["routes"]:
        lines = [f"- **`{route['id']}` — {route['name']}** (`owner`: {route['owner']})"]
        facets = []
        if route.get("adapter"):
            facets.append(f"adapter `{route['adapter']}`")
        if route.get("skill"):
            facets.append(f"skill `{route['skill']}`")
        if route.get("scenarios"):
            facets.append("scenarios " + ", ".join(f"`{s}`" for s in route["scenarios"]))
        if facets:
            lines.append("  - " + "; ".join(facets))
        lines.append(f"  - Use when: {route['when']}")
        lines.append("  - Strengths: " + "; ".join(route["strengths"]))
        lines.append("  - Limits: " + "; ".join(route["limits"]))
        if route.get("commands"):
            lines.append("  - Commands/examples: " + " | ".join(f"`{c}`" for c in route["commands"]))
        if route.get("source_paths"):
            lines.append("  - Read/source: " + ", ".join(f"`{p}`" for p in route["source_paths"]))
        routes_md_parts.append("\n".join(lines))
    routes_md = "\n\n".join(routes_md_parts)

    selection = cap["selection"]
    if selection.get("mode") == "seeded":
        selection_note = (
            f"mode `seeded`; starter routes: {', '.join(f'`{r}`' for r in selection.get('starter_routes', []))}. "
            "`video_capabilities.py plan --seed <seed>` chooses among the starter routes deterministically; "
            "override any route with `--set " + cap["id"] + "=<route>`. Non-starter routes remain available when they fit better."
        )
    else:
        selection_note = (
            "mode `all`; these routes are complementary tools/sources, not a single mandatory choice. "
            "Pick the ones the shot/brief needs (and substitute any qualified route)."
        )

    methods_md = "\n".join(f"- **{m['name']}:** {m['guidance']}" for m in cap["methods"])
    extension = cap["extension"]
    ext_paths = ", ".join(f"`{p}`" for p in extension.get("paths", []))
    requires = cap.get("requires", {})
    replacements = {
        "{{SKILL_ID}}": cap["skill"],
        "{{DESCRIPTION}}": cap["description"],
        "{{TAGS}}": ", ".join(json.dumps(t) for t in ["video", "capability", cap["id"]] + cap.get("related_skills", [])[:2]),
        "{{ICON}}": cap.get("icon", "clapperboard"),
        "{{DATE}}": DATE,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(x) for x in requires.get("scenarios", [])),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(x) for x in requires.get("commands", [])),
        "{{NAME}}": cap["name"],
        "{{CONCERN}}": cap["concern"],
        "{{PURPOSE}}": cap["purpose"],
        "{{CAPABILITY_ID}}": cap["id"],
        "{{WHEN_TO_USE}}": " ".join(cap["when_to_use"]),
        "{{INPUTS}}": ", ".join(cap["inputs"]),
        "{{OUTPUTS}}": ", ".join(cap["outputs"]),
        "{{ROUTES}}": routes_md,
        "{{SELECTION}}": selection_note,
        "{{METHODS}}": methods_md,
        "{{QUALITY_SIGNALS}}": bullet_list(cap["quality_signals"]),
        "{{PITFALLS}}": bullet_list(cap["pitfalls"]),
        "{{EXTENSION_HOW}}": extension["how"],
        "{{EXTENSION_PATHS}}": ext_paths,
        "{{VALIDATE_COMMAND}}": extension["validate"],
        "{{RELATED_SKILLS}}": ", ".join(f"`{s}`" for s in cap["related_skills"]),
        "{{SOURCES}}": bullet_list(cap["sources"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_skill_section() + f"\n\n<!-- generated from templates/video/capabilities/{cap['id']}.json -->\n"
    sidecar = {
        "createdAt": f"{DATE}T00:00:00Z",
        "description": cap["description"],
        "entry": "SKILL.md",
        "icon": cap.get("icon", "clapperboard"),
        "id": cap["skill"],
        "kind": "skill",
        "license": "CC-BY-4.0",
        "modes": ["practice"],
        "name": cap["skill"],
        "origin": {"kind": "authored"},
        "requires": requires,
        "revision": 1,
        "schemaVersion": 1,
        "status": "active",
        "tags": ["video", "capability", cap["id"]] + cap.get("related_skills", [])[:2],
        "updatedAt": f"{DATE}T00:00:00Z",
    }
    return content, sidecar


def write_if_changed(path: Path, content: str) -> bool:
    if path.is_file() and path.read_text(encoding="utf-8") == content:
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    return True


def sync_skill_files() -> list[str]:
    errors = validate()
    if errors:
        raise CapabilityError("; ".join(errors))
    changed: list[str] = []
    for cap in load_capabilities():
        md, sidecar = render_capability_skill(cap)
        directory = SKILLS_DIR / cap["skill"]
        if write_if_changed(directory / "SKILL.md", md):
            changed.append(cap["skill"])
        if write_if_changed(directory / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(cap["skill"] + " (sidecar)")
    return changed


def normalize_brief(raw: dict, seed_override: int | None, override_items: list[str]) -> dict:
    if not isinstance(raw, dict):
        raise CapabilityError("brief must be a JSON object")
    schema = raw.get("schema")
    if schema not in (None, BRIEF_SCHEMA):
        raise CapabilityError(f"brief schema must be {BRIEF_SCHEMA}")
    required = ["objective", "audience", "success_metric"]
    for key in required:
        if not str(raw.get(key, "")).strip():
            raise CapabilityError(f"brief missing required field {key!r}")
    offer = str(raw.get("offer") or raw.get("idea") or "").strip()
    if not offer:
        raise CapabilityError("brief missing required field 'offer' (or 'idea')")
    seed = raw.get("seed", 0)
    if seed_override is not None:
        seed = seed_override
    if isinstance(seed, bool) or not isinstance(seed, int):
        raise CapabilityError("seed must be an integer")
    runtime = raw.get("runtime_seconds")
    if runtime is not None and (isinstance(runtime, bool) or not isinstance(runtime, (int, float)) or runtime <= 0):
        raise CapabilityError("runtime_seconds must be a positive number")
    profile = raw.get("profile", "teaser")
    if profile not in {"teaser", "flagship"}:
        raise CapabilityError("profile must be 'teaser' or 'flagship'")
    style_mode = raw.get("style_mode", "auto")
    if style_mode not in {"auto", "scenario", "rng"}:
        raise CapabilityError("style_mode must be 'auto', 'scenario' or 'rng'")
    overrides = raw.get("overrides") or {}
    if not isinstance(overrides, dict):
        raise CapabilityError("brief overrides must be an object of capability -> route")
    for item in override_items:
        if "=" not in item or item.count("=") != 1:
            raise CapabilityError(f"--set expects capability=route, got {item!r}")
        capability, route = item.split("=", 1)
        if not capability.strip() or not route.strip():
            raise CapabilityError(f"--set expects capability=route, got {item!r}")
        overrides[capability.strip()] = route.strip()
    posture = str(raw.get("posture") or load_guidance()["default_posture"]).strip()
    if posture == "unrecorded":
        raise CapabilityError("posture must be one of strict, adaptive or open for new productions")
    if posture not in {"strict", "adaptive", "open"}:
        raise CapabilityError("posture must be one of strict, adaptive or open")
    normalized = {
        "schema": BRIEF_SCHEMA,
        "title": str(raw.get("title") or raw.get("objective")),
        "objective": str(raw["objective"]),
        "audience": str(raw["audience"]),
        "offer": offer,
        "success_metric": str(raw["success_metric"]),
        "category": str(raw.get("category") or "product-launch"),
        "channel": str(raw.get("channel") or "landing-page"),
        "aspect": str(raw.get("aspect") or "9:16"),
        "profile": profile,
        "style_mode": style_mode,
        "posture": posture,
        "seed": seed,
        "overrides": {str(k): str(v) for k, v in overrides.items()},
    }
    if str(raw.get("aspect") or "") == "":
        # Default stays 16:9 unless a format/code style overrides it; preserve prior behavior.
        normalized["aspect"] = "16:9"
    for key in ("runtime_seconds", "scenario", "approach", "format", "style", "ambition"):
        if raw.get(key) not in (None, ""):
            normalized[key] = str(raw[key]) if key != "runtime_seconds" else raw[key]
    if "tags" in raw:
        if not isinstance(raw["tags"], list) or not all(isinstance(t, str) for t in raw["tags"]):
            raise CapabilityError("tags must be a list of strings")
        normalized["tags"] = raw["tags"]
    return normalized


def route_summary(route: dict) -> dict:
    summary = {key: route.get(key) for key in ("id", "name", "owner", "when", "strengths", "limits") if route.get(key) is not None}
    for key in ("adapter", "skill", "scenarios", "commands", "source_paths"):
        if route.get(key):
            summary[key] = route[key]
    return summary


def plan_production(raw_brief: dict, *, seed_override: int | None = None,
                    override_items: list[str] | None = None, allow_missing_director: bool = True) -> dict:
    errors = validate()
    if errors:
        raise CapabilityError("; ".join(errors))
    brief = normalize_brief(raw_brief, seed_override, override_items or [])
    seed = brief["seed"]
    capabilities = load_capabilities()
    overrides = dict(brief.get("overrides") or {})
    by_id = {cap["id"]: cap for cap in capabilities}
    for cap_id, route_id in overrides.items():
        if cap_id not in by_id:
            raise CapabilityError(f"override names unknown capability {cap_id!r}")
        route_ids = {r["id"] for r in by_id[cap_id]["routes"]}
        if route_id not in route_ids:
            raise CapabilityError(f"override route {route_id!r} is not in capability {cap_id!r}; choose from {', '.join(sorted(route_ids))}")
    rng = random.Random(seed)
    planned = []
    for cap in sorted(capabilities, key=lambda c: c["id"]):
        routes = cap["routes"]
        route_ids = [r["id"] for r in routes]
        by_route = {r["id"]: r for r in routes}
        selection = cap["selection"]
        entry = {
            "id": cap["id"],
            "name": cap["name"],
            "skill": cap["skill"],
            "concern": cap["concern"],
            "record": cap.get("_path"),
            "selection_mode": selection["mode"],
            "route_ids": route_ids,
            "selected_route": None,
            "starter_routes": selection.get("starter_routes", []),
            "alternatives": [],
            "selected_by": None,
            "can_substitute": True,
        }
        if cap["id"] in overrides:
            rid = overrides[cap["id"]]
            entry["selected_route"] = route_summary(by_route[rid])
            entry["alternatives"] = [r for r in route_ids if r != rid]
            entry["selected_by"] = "override"
        elif selection["mode"] == "seeded":
            pool = list(selection.get("starter_routes", []))
            rid = rng.choice(pool)
            entry["selected_route"] = route_summary(by_route[rid])
            entry["alternatives"] = [r for r in route_ids if r != rid]
            entry["selected_by"] = "seed"
        else:
            entry["alternatives"] = route_ids
            entry["selected_by"] = "toolbox"
        planned.append(entry)

    director = None
    scenario = brief.get("scenario")
    approach = brief.get("approach")
    category = brief.get("category", "product-launch")
    format_id = brief.get("format")
    wants_director = bool(scenario or approach or format_id or category == "product-launch")
    if wants_director:
        local = str(Path(__file__).resolve().parent)
        if local not in sys.path:
            sys.path.insert(0, local)
        try:
            import launch_director
        except Exception as error:  # pragma: no cover - import guard
            if allow_missing_director:
                director = {"available": False, "reason": f"launch_director import failed: {error}"}
            else:
                raise CapabilityError(f"launch_director unavailable: {error}") from error
        else:
            scenario_style = None
            if scenario:
                scenario_style = launch_director.extract_scenario_style(str(scenario))
            directions = []
            direction_note = None
            if category == "product-launch" or approach:
                count = 3 if brief["profile"] == "flagship" and not (approach and approach != "auto") else 1
                only = str(approach) if approach and approach != "auto" else None
                directions = launch_director.generate_directions(
                    str(scenario) if scenario else None,
                    1 if only else count,
                    seed,
                    only,
                    [],
                    brief["style_mode"],
                    runtime=brief.get("runtime_seconds"),
                )
                direction_note = (
                    "Compare three materially distinct approaches/directions using complete, full-runtime "
                    "story treatments/animatics (not short look excerpts) and select one; attach the chosen "
                    "record as artifact.launch_direction at the format stage."
                    if count == 3 else
                    "One seeded direction was generated; scale its story beats to the full target runtime, "
                    "adapt/author a new approach when needed, and attach the chosen record as artifact.launch_direction."
                )
            format_record = None
            if format_id:
                path = FORMATS_DIR / f"{format_id}.json"
                if not path.is_file():
                    raise CapabilityError(f"unknown format {format_id!r}; see templates/video/formats/")
                format_record = {k: v for k, v in json.loads(path.read_text(encoding="utf-8")).items()
                                 if k in {"id", "name", "category", "description", "promise", "runtime_seconds", "aspect_ratios", "technologies"}}
            director = {
                "available": True,
                "scenario_style": scenario_style,
                "directions": directions,
                "direction_note": direction_note,
                "format": format_record,
                "full_story_required": True,
            }
    guidance = load_guidance(brief["posture"])
    definition = guidance["posture_definition"]
    skills = ["video-production"]
    if brief.get("format"):
        skills.append("video-format-" + str(brief["format"]))
    if brief.get("style"):
        skills.append("video-style-" + str(brief["style"]))
    guidance_block = {
        "schema": "vrooli.video.production-guidance/v1",
        "posture": guidance["posture"],
        "label": definition.get("label", guidance["posture"]),
        "summary": definition.get("summary", ""),
        "directive": definition.get("directive", ""),
        "prompt_template": definition.get("prompt_template", ""),
        "allow_approach_override": definition.get("allow_approach_override", True),
        "ambition": brief.get("ambition", ""),
        "skills": skills,
        "deviations": [],
        "invariants": guidance["invariants"],
        "launchpad_contract": guidance["launchpad_contract"],
        "source": guidance["source"],
        "note": "Skills and style cards are launchpads, not ceilings. Record every departure and stronger alternative in deviations.",
    }
    return {
        "schema": PLAN_SCHEMA,
        "ok": True,
        "generated_at": DATE,
        "seed": seed,
        "brief": brief,
        "guidance": guidance_block,
        "director": director,
        "capabilities": planned,
        "substitution_policy": (
            "Selected routes are starting suggestions, not mandates. Verify availability/qualification and "
            "substitute any trusted route that better fits the destination; record the substitution reason "
            "in the production report. If a new tool or approach recurs, add it to the data records (routes/"
            "adapters/approaches/formats) so later films can use it without changing an engine."
        ),
        "extension": {
            "capability_or_route": "templates/video/capabilities/<id>.json or `video_capabilities.py new-route`",
            "approach": "templates/video/launch/approaches.json, approaches/<id>.json, or `launch_director.py new-approach`",
            "adapter": "templates/video/adapters/<id>.json (one JSON record per reusable technology)",
            "style": "templates/video/styles/catalog.json or `video_registry.py new-style <id>`",
            "validate_sync": "python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills",
        },
    }


def new_capability(args) -> int:
    cid = args.id
    if not KEBAB.match(cid):
        raise CapabilityError("capability id must be kebab-case")
    path = CAPABILITIES_DIR / f"{cid}.json"
    if path.exists():
        raise CapabilityError(f"{display_path(path)} already exists")
    skill = args.skill or f"video-{cid}"
    record = {
        "schema": SCHEMA,
        "updated_at": DATE,
        "id": cid,
        "name": args.name or cid.replace("-", " ").title(),
        "skill": skill,
        "description": "TODO: one-sentence destination of this capability.",
        "concern": "TODO: which production concern this owns.",
        "purpose": "TODO: the outcome this capability moves.",
        "when_to_use": ["TODO: concrete trigger"],
        "inputs": ["TODO: required input"],
        "outputs": ["TODO: expected artifact/evidence"],
        "selection": {"mode": "all"},
        "requires": {"scenarios": ["prompt-manager"], "commands": ["python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>"]},
        "routes": [{
            "id": "todo-route",
            "name": "TODO: first usable route/tool",
            "owner": "TODO: owning scenario/tool",
            "when": "TODO: when this route fits",
            "strengths": ["TODO: real strength with evidence"],
            "limits": ["TODO: honest limit/qualification"],
            "source_paths": ["TODO: path or skill to read"],
        }],
        "methods": [{"id": "todo-method", "name": "TODO: strong default", "guidance": "TODO: judgment an agent needs that a tool cannot hold."}],
        "quality_signals": ["TODO: observable signal"],
        "pitfalls": ["TODO: known failure mode"],
        "related_skills": ["video-production"],
        "extension": {
            "how": "Add/edit routes in this record, then validate and sync skills; add an adapter record for a new reusable tool.",
            "paths": [f"templates/video/capabilities/{cid}.json"],
            "validate": "python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills",
        },
        "sources": ["TODO: evidence/source path"],
    }
    path.write_text(json.dumps(record, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"created {display_path(path)}; edit the TODO fields, run validate, then sync-skills")
    return 0


def new_route(args) -> int:
    path = CAPABILITIES_DIR / f"{args.capability}.json"
    if not path.is_file():
        raise CapabilityError(f"unknown capability {args.capability!r}")
    record = json.loads(path.read_text(encoding="utf-8"))
    if any(r.get("id") == args.route for r in record.get("routes", [])):
        raise CapabilityError(f"route {args.route!r} already exists in {args.capability!r}")
    if not KEBAB.match(args.route):
        raise CapabilityError("route id must be kebab-case")
    route = {
        "id": args.route,
        "name": args.name or args.route.replace("-", " ").title(),
        "owner": args.owner,
        "when": args.when,
        "strengths": args.strength or ["TODO: real strength with evidence"],
        "limits": args.limit or ["TODO: honest limit/qualification"],
    }
    for key, value in (("commands", args.command), ("source_paths", args.source_path), ("scenarios", args.scenario)):
        if value:
            route[key] = value
    if args.adapter:
        route["adapter"] = args.adapter
    if args.skill:
        route["skill"] = args.skill
    record.setdefault("routes", []).append(route)
    record["updated_at"] = DATE
    path.write_text(json.dumps(record, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"added route {args.route!r} to {display_path(path)}; edit details, run validate, then sync-skills")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("validate", help="Validate capability records")
    p.add_argument("--json", action="store_true")
    p = sub.add_parser("list", help="List capabilities")
    p.add_argument("--json", action="store_true")
    p = sub.add_parser("show", help="Show one capability record")
    p.add_argument("id")
    p = sub.add_parser("sync-skills", help="Generate Prompt Manager skills for capabilities")
    p = sub.add_parser("plan", help="Build a seeded, overridable production plan from a brief JSON")
    p.add_argument("--brief", required=True, help="Path to a vrooli.video.brief/v1 JSON file (or - for stdin)")
    p.add_argument("--seed", type=int, default=None)
    p.add_argument("--set", dest="overrides", action="append", default=[], metavar="CAPABILITY=ROUTE",
                   help="Override the selected route for a capability (repeatable)")
    p.add_argument("--posture", choices=["strict", "adaptive", "open"], help="Guidance posture override")
    p.add_argument("--ambition", help="Exceptional craft goal recorded with the guidance")
    p.add_argument("--style", help="Code-drawn style id to include in the guidance skills")
    p.add_argument("--out")
    p.add_argument("--json", action="store_true", help="Accepted for symmetry; plan always prints JSON")
    p = sub.add_parser("new-capability", help="Scaffold a new capability record")
    p.add_argument("id"); p.add_argument("--name"); p.add_argument("--skill")
    p = sub.add_parser("new-route", help="Scaffold a new route in an existing capability")
    p.add_argument("capability"); p.add_argument("route")
    p.add_argument("--name"); p.add_argument("--owner", required=True); p.add_argument("--when", required=True)
    p.add_argument("--strength", action="append"); p.add_argument("--limit", action="append")
    p.add_argument("--command", action="append"); p.add_argument("--source-path", action="append")
    p.add_argument("--scenario", action="append"); p.add_argument("--adapter"); p.add_argument("--skill")
    args = parser.parse_args()
    try:
        if args.cmd == "validate":
            errors = validate()
            if errors:
                for error in errors:
                    print("ERROR:", error, file=sys.stderr)
                if args.json:
                    print(json.dumps({"ok": False, "errors": errors}, indent=2))
                return 1
            if args.json:
                print(json.dumps({"ok": True, "capabilities": len(load_capabilities())}, indent=2))
            else:
                print(f"ok: {len(load_capabilities())} video capabilities valid")
            return 0
        if args.cmd == "list":
            records = load_capabilities()
            if args.json:
                print(json.dumps([{k: r.get(k) for k in ("id", "name", "skill", "concern", "purpose", "selection")} for r in records], indent=2))
            else:
                for r in records:
                    routes = ", ".join(route["id"] for route in r["routes"])
                    print(f"{r['id']:<12} {r['skill']:<18} {r['name']} — routes: {routes}")
            return 0
        if args.cmd == "show":
            for r in load_capabilities():
                if r["id"] == args.id:
                    print(json.dumps(r, indent=2, ensure_ascii=False))
                    return 0
            raise CapabilityError(f"unknown capability {args.id!r}")
        if args.cmd == "sync-skills":
            changed = sync_skill_files()
            print(f"validated {len(load_capabilities())} capabilities; changed {len(changed)} files")
            for item in changed:
                print("  wrote", item)
            return 0
        if args.cmd == "plan":
            text = sys.stdin.read() if args.brief == "-" else Path(args.brief).read_text(encoding="utf-8")
            raw = json.loads(text)
            if getattr(args, "posture", None):
                raw["posture"] = args.posture
            if getattr(args, "ambition", None):
                raw["ambition"] = args.ambition
            if getattr(args, "style", None):
                raw["style"] = args.style
            plan = plan_production(raw, seed_override=args.seed, override_items=args.overrides)
            output = json.dumps(plan, indent=2, ensure_ascii=False) + "\n"
            if args.out:
                Path(args.out).write_text(output, encoding="utf-8")
            print(output, end="")
            return 0
        if args.cmd == "new-capability":
            return new_capability(args)
        if args.cmd == "new-route":
            return new_route(args)
    except (CapabilityError, json.JSONDecodeError, FileNotFoundError) as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
