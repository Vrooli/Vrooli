"""References between MODEL.json parts, the finish line each shape needs, and mode-dwell evidence."""

import hashlib
from pathlib import Path

from .tiers import corpora_of, tiers_of


def cross_reference(model: dict) -> list[str]:
    import model_checks  # noqa: PLC0415 - model_checks imports the evaluator; it judges a check's `results` rule
    wss, blocks, tiers = model["workstreams"], model.get("options", []), tiers_of(model)
    shapes = {w["id"]: w["shape"] for w in wss}
    caps = {c["id"]: c for c in model.get("capabilities", [])}
    checks = {c["id"]: c for c in model.get("checks", [])}
    deliverables = model.get("deliverables", [])
    groups = [("workstream", wss + model.get("later", [])), *((k, model.get(f, [])) for k, f in (
        ("check", "checks"), ("capability", "capabilities"), ("deliverable", "deliverables"),
        ("dimension", "dimensions"), ("decision block", "options")))]
    groups += [(f"{b['id']} option", b.get("items", [])) for b in blocks]
    groups += [(f"{c['id']} {k}", c.get(f, [])) for c in caps.values() for k, f in (("route", "routes"), ("driver", "drivers"))]
    groups.append(("reference tier", [{"id": f"{t.get('lane') or 'no lane'} tier {t['tier']}"} for t in tiers]))
    groups.append(("reference corpus", corpora_of(model)))
    errors = []
    for kind, rows in groups:
        ids = [r["id"] for r in rows]
        errors += [f"duplicate {kind} id {i}" for n, i in enumerate(ids) if i in ids[:n]]
    for b in blocks:
        errors += [f"decision block {b['id']}: unknown workstream {w}" if w not in shapes else
                   f"decision block {b['id']}: {w} is a {shapes[w]} workstream, not answer"
                   for w in b["workstreams"] if shapes.get(w) != "answer"]
    errors += [f"tier {t['tier']}: frozen_on and frozen_by go together" for t in tiers
               if bool(t.get("frozen_on")) != bool(t.get("frozen_by"))]
    dimension_rows = {d["id"]: d for d in model.get("dimensions", [])}
    dims = set(dimension_rows)
    workstreams_by_id = {w["id"]: w for w in wss}
    for ident, dimension in dimension_rows.items():
        owner = dimension.get("evidence_owner")
        if owner is None:
            continue
        scope = f"dimension {ident} evidence_owner"
        if owner.get("owner") != "research-desk.landing" or owner.get("version") != "v1":
            errors.append(f"{scope}: unsupported owner or version")
            continue
        if owner.get("topic") != model.get("topic"):
            errors.append(f"{scope}: topic must match the Research Model topic")
        stream = workstreams_by_id.get(owner.get("workstream"))
        if stream is None:
            errors.append(f"{scope}: unknown workstream {owner.get('workstream')}")
        elif ident not in stream.get("dimensions", []):
            errors.append(f"{scope}: workstream does not declare dimension {ident}")
        else:
            other_streams = [row["id"] for row in wss if row["id"] != stream["id"] and ident in row.get("dimensions", [])]
            if other_streams:
                errors.append(f"{scope}: exact workstream binding cannot be shared with {', '.join(other_streams)}")
    for stream in wss:
        for ident in stream.get("dimension_roles", {}):
            if ident not in stream.get("dimensions", []):
                errors.append(f"{stream['id']}: landing role for undeclared dimension {ident}")
            if dimension_rows.get(ident, {}).get("evidence_owner"):
                errors.append(f"{stream['id']}: dimension {ident} has two evidence bindings")
    for w in wss:
        errors += [f"{w['id']}: unknown dimension {d}" for d in w.get("dimensions", []) if d not in dims]
        if w["state"] == "landed":  # history: only the core fields are needed
            continue
        errors += [f"{w['id']}: an unlanded workstream needs {k}" for k in ("measure", "judge") if k not in w]
        finish = w.get("finish", {})
        for c in finish.get("checks", []):
            if c not in checks:
                errors.append(f"{w['id']}: unknown finish check {c}")
            elif checks[c]["workstream"] != w["id"]:
                errors.append(f"{w['id']}: finish check {c} belongs to {checks[c]['workstream']}")
        need = {"reach": ("finish.checks", finish.get("checks")), "run": ("finish.band", "band" in finish),
                "answer": ("a decision block in options naming it", any(w["id"] in b["workstreams"] for b in blocks))}
        if w["shape"] in need and not need[w["shape"]][1]:
            errors.append(f"{w['id']}: a{'n' if w['shape'] == 'answer' else ''} {w['shape']} workstream needs {need[w['shape']][0]}")
        if "target" in w and (w["shape"] != "climb" or (w["target"].get("lane") or "") != (w.get("lane") or "")):
            errors.append(f"{w['id']}: a target tier belongs to a climb, in the workstream's own lane")
    errors += [f"check {c['id']}: unknown workstream {c['workstream']}" for c in checks.values() if c["workstream"] not in shapes]
    errors += [f"check {c['id']}: {p}" for c in checks.values() if "results" in c for p in model_checks.check_rule(c["results"])]
    for d in deliverables:
        if d.get("workstream") and d["workstream"] not in shapes:
            errors.append(f"deliverable {d['id']}: unknown workstream {d['workstream']}")
        for c in d.get("uses", []):
            if c not in caps:
                errors.append(f"deliverable {d['id']}: unknown capability {c}")
                continue
            drivers = {x["id"]: x for x in caps[c].get("drivers", [])}
            for key, value in (d.get("drivers") or {}).items():
                if key in drivers and drivers[key]["kind"] == "choice" and value not in {o["id"] for o in drivers[key].get("options", [])}:
                    errors.append(f"deliverable {d['id']}: {key} has no option {value}")
    for tier in tiers:
        errors += [f"tier {tier['tier']}: unknown workstream {w}" for w in tier.get("workstreams", []) if w not in shapes]
    lanes = {w["lane"] for w in wss if w.get("lane")} | {t["lane"] for t in tiers if t.get("lane")}
    for c in corpora_of(model):
        errors += [f"corpus {c['id']}: unknown workstream {w}" for w in c.get("workstreams", []) if w not in shapes]
        errors += [f"corpus {c['id']}: unknown lane {lane}" for lane in c.get("lanes", []) if lane not in lanes]
    return errors


def mode_dwell_evidence_problems(model: dict, home: Path) -> list[str]:
    """Mode budgets are authoritative only when their retained evidence hashes resolve."""
    errors = []
    root = home.resolve()
    for workstream in model.get("workstreams", []):
        allocation = workstream.get("mode_dwell")
        if not allocation:
            continue
        if not allocation.get("seconds"):
            errors.append(f"{workstream['id']}: mode_dwell.seconds must allocate at least one mode")
        for item in allocation.get("evidence", []):
            relative = Path(item["path"])
            if relative.is_absolute():
                errors.append(f"{workstream['id']}: mode_dwell evidence path must be research-home relative")
                continue
            path = (root / relative).resolve()
            try:
                path.relative_to(root)
            except ValueError:
                errors.append(f"{workstream['id']}: mode_dwell evidence escapes the research home")
                continue
            try:
                actual = hashlib.sha256(path.read_bytes()).hexdigest()
            except OSError as exc:
                errors.append(f"{workstream['id']}: mode_dwell evidence cannot be read ({exc})")
                continue
            if actual != item["sha256"]:
                errors.append(f"{workstream['id']}: mode_dwell evidence hash changed: {relative}")
    return errors
