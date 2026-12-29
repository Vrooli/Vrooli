"""Compose a private brief against the same sources used by the edition workers."""
from __future__ import annotations

import json
from pathlib import Path

from .snapshot import SCENARIO_ROOT, _skill_digest, canonical_digest

STYLES = SCENARIO_ROOT.parents[1] / "packages" / "asset-generation" / "styles"


RESEARCH = {
    "first": ("Research first", "Research first. Before outlining, inspect comparable books and verify factual claims with primary sources. Use only public queries online and keep private material local."),
    "local": ("Local sources only", "Before outlining, research comparable books and claims using local sources only. Do not send queries or material online."),
    "provided": ("Supplied material only", "Use only supplied material for the brief. Do no additional research and flag any unsupported claims."),
}


def catalog(ledger, proofs: Path | None = None) -> dict:
    config = ledger.config
    samples = {}
    if proofs:
        for path in sorted(proofs.glob("*/proof.json")):
            try:
                proof = json.loads(path.read_text())
            except (OSError, ValueError):
                continue
            for cover in proof.get("covers", []) + proof.get("scenes", []):
                asset = cover.get("front_asset") or cover.get("asset")
                if asset and (path.parent / "assets" / asset).is_file():
                    samples.setdefault(cover.get("style_id"), {"edition": path.parent.name, "asset": asset})
    styles = []
    for role in ("cover", "illustration", "interactive"):
        for row in json.loads((STYLES / f"{role}.json").read_text())["styles"]:
            styles.append({**{key: row[key] for key in ("id", "name", "role", "summary", "book_types")},
                           "revision": canonical_digest(row), "sample": samples.get(row["id"]),
                           "web": config["web_style_references"].get(row["id"])})
    # Older books may be the only record of a style. Keep their direction
    # selectable without assigning their ratings to a newer shared recipe.
    known = {style["id"] for style in styles}
    for snapshot in sorted(ledger.snapshots(), key=lambda row: row["edition_id"]):
        for scene in snapshot.get("recipe", {}).get("styles", {}).get("illustrations", []):
            key = scene.get("style_id")
            if not key or key in known or not scene.get("prompt"):
                continue
            known.add(key)
            styles.append({"id": key, "name": scene.get("style_name") or key, "role": "illustration",
                           "summary": "Retained direction · " + scene["prompt"].split(". ")[0] + ".",
                           "revision": canonical_digest(scene), "edition": snapshot["edition_id"],
                           "book_types": [snapshot["book"].get("book_type") or "illustrated"],
                           "sample": samples.get(key)})
    skills = []
    for path in sorted((SCENARIO_ROOT / "skills").glob("*/SKILL.md")):
        name = path.parent.name
        text = path.read_text()
        summary = next((line.partition(":")[2].strip().strip('"') for line in text.splitlines()
                        if line.startswith("description:")), name)
        skills.append({"id": name, "summary": summary, "revision": _skill_digest(name),
                       "body": text.split("---\n", 2)[-1].strip()})
    return {"styles": styles, "skills": skills,
            "types": sorted({t for row in styles for t in row["book_types"]}),
            "research": {key: mode[0] for key, mode in RESEARCH.items()},
            "routes": config["commission_routes"],
            "postures": {k: v["label"] for k, v in config["postures"].items() if k != "unrecorded"}}


def compose(ledger, body: dict) -> dict:
    data = catalog(ledger)
    known = {item["id"]: item for item in data["skills"]}
    styles = {item["id"]: item for item in data["styles"]}
    if set(body) - {"brief", "reader", "reference", "route", "edition", "type", "posture", "skills",
                    "cover", "illustration", "interactive", "purpose", "research"}:
        raise ValueError("Unknown request field")
    for key, value in body.items():
        if key == "skills":
            if not isinstance(value, list) or any(not isinstance(s, str) or s not in known for s in value):
                raise ValueError("Unknown skill")
        elif not isinstance(value, str) or len(value) > 8000:
            raise ValueError("Expected a short text field")
    if not body.get("brief", "").strip():
        raise ValueError("Describe the work")
    body = {"research": "first", "purpose": "book", "route": "auto", "posture": "adaptive", "type": "", "edition": "",
            "skills": [], "reader": "", "reference": "", "cover": "", "illustration": "", "interactive": "", **body}
    if body["research"] not in RESEARCH:
        raise ValueError("Unknown research mode")
    kind = body.get("type") or None
    if kind and kind not in data["types"]:
        raise ValueError("Unknown book type")
    route = data["routes"].get(body.get("route") or "auto")
    if not route:
        raise ValueError("Unknown route")
    if body.get("purpose", "book") not in ("book", "study"):
        raise ValueError("Unknown destination")
    practice = body.get("purpose") == "study"
    extra = ["book-studio", *route["skills"], *body.get("skills", [])]
    if practice:
        extra.append("book-studio-improve")
    lines = ["Library experiment. Hold reader and extent constant. Change one variable and test transfer on a fresh brief. Keep it out of production."
             if practice else "Commission a complete book. Retain both directions for private review.",
             body["brief"].strip()]
    if body.get("reader"):
        lines.append("Reader and intended outcome — " + body["reader"])
    lines.append(RESEARCH[body["research"]][1] + " Record sources, gaps and what changed in the book as a result.")
    lines.extend([route["task"], "Earn attention before asking for effort. Test the opening cold, then test navigation, a middle spread and the ending."])
    chosen = []
    for role in ("cover", "illustration", "interactive"):
        if key := body.get(role):
            style = styles.get(key)
            if not style or style["role"] != role:
                raise ValueError("Unknown style for " + role)
            chosen.append(style)
            source = (f"Inspect book-studio quality snapshot {style['edition']} --json for the original direction. Check open concerns before reusing it."
                      if "edition" in style else f"Read packages/asset-generation/styles/{role}.json for the source recipe.")
            lines.append(f"{role.title()} — {style['name']} ({key}@{style['revision'][:12]}). {style['summary']} "
                         f"{source}")
            if role == "interactive":
                extra.append("book-studio-interactive-design")
    if body.get("reference"):
        lines.append("Reference supplied by the commissioner — " + body["reference"])
    result = ledger.resolve_prompt(book_type=kind, template_id=kind, posture=body.get("posture"),
                                   edition_id=body.get("edition") or None, skills=extra,
                                   cover_style=body.get("cover"), illustration_style=body.get("illustration"),
                                   practice=practice)
    revisions = {key: known[key]["revision"] for key in result["skills"] if key in known}
    lines.append("Read the selected sources with prompt-manager skill read <id>. Record only applied revisions, agent, task, execution and model on intake.")
    lines.extend(f"{key}@{rev}" for key, rev in revisions.items())
    prompt = "\n\n".join(lines + [result["prompt"]])
    return {"input": body, "prompt": prompt, "skills": revisions, "styles": chosen,
            "id": canonical_digest({"prompt": prompt, "input": body, "styles": chosen})}
