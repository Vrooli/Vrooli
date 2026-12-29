#!/usr/bin/env python3
"""The evidence pipeline: a source-bound claims ledger (research dossier).

Educational, news and commentary films must ship with cited research for fact-checking.
This is the "video research skill" made executable: it structures what a film will claim,
binds every claim to a source, records the sourced assets and their rights, and *gates*
the result so an uncited or unverified claim cannot silently reach a film.

A dossier feeds the rest of the chain:
`research_dossier.py to-citations` -> the citation companion `film_assemble.py` writes with
the master, and `from-episode` scaffolds one claim slot per beat of an episode plan.

Nothing here invents facts. It records provenance; the claims and sources are filled by a
researcher (an agent or the operator), and `validate` refuses to approve a dossier with an
open or uncited claim.

Usage:
    python3 tools/media-production/research_dossier.py new --topic "why the sky is blue" --out dossier.json
    python3 tools/media-production/research_dossier.py from-episode --plan ep.json --out dossier.json
    python3 tools/media-production/research_dossier.py validate dossier.json
    python3 tools/media-production/research_dossier.py to-citations dossier.json --out citations.json
"""
from __future__ import annotations

import argparse
import hashlib
import json
import subprocess
import sys
from pathlib import Path
from typing import Any

SCHEMA = "vrooli.video.research-dossier/v1"
CITATION_SCHEMA = "vrooli.video.citations/v1"
OPEN_STATUSES = {"unverified", "disputed", "rejected"}
ROOT = Path(__file__).resolve().parents[2]
DOSSIER_ROOT = ROOT / "templates" / "video"


class DossierError(Exception):
    pass


def load_json(path: Path) -> Any:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        raise DossierError(f"{path}: {error}") from None


def save_json(path: Path, doc: dict) -> None:
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    Path(path).write_text(json.dumps(doc, indent=2), encoding="utf-8")


def blank_claim(index: int, beat: str = "") -> dict:
    return {
        "id": f"claim-{index}",
        "beat": beat,
        "statement": "",
        "source": {"url": "", "title": "", "retrieved_at": "", "hash": ""},
        "status": "unverified",
        "note": "",
    }


def new_dossier(topic: str, channel: str = "", format_key: str = "", claims: int = 3) -> dict:
    return {
        "schema": SCHEMA,
        "topic": topic,
        "channel": channel,
        "format": format_key,
        "question": "",
        "claims": [blank_claim(i + 1) for i in range(max(0, claims))],
        "sources": [],
        "assets": [],
        "gaps": [],
    }


def from_episode(plan: dict) -> dict:
    if plan.get("schema") != "vrooli.video.episode-plan/v1":
        raise DossierError("not an episode plan (vrooli.video.episode-plan/v1)")
    doc = new_dossier(plan.get("topic", ""), "", (plan.get("spine") or {}).get("format", ""), claims=0)
    doc["claims"] = []
    for i, section in enumerate(plan.get("sections") or [], start=1):
        doc["claims"].append(blank_claim(i, section["role"]))
    if not doc["claims"]:
        doc["claims"] = [blank_claim(1)]
    doc["direction"] = {"spine": (plan.get("spine") or {}).get("source_id", ""),
                        "look": (plan.get("look") or {}).get("source_id", "")}
    return doc


def _claim_errors(claim: dict, index: int) -> list[str]:
    errors = []
    cid = claim.get("id") or f"claim@{index}"
    statement = (claim.get("statement") or "").strip()
    status = claim.get("status", "unverified")
    source = claim.get("source") or {}
    if status not in {"sourced"} | OPEN_STATUSES:
        errors.append(f"{cid}: status {status!r} is not one of sourced/unverified/disputed/rejected")
    if not statement:
        return errors  # placeholder; reported separately as unfilled
    if status == "sourced":
        if not ((source.get("url") or "").strip() or (source.get("title") or "").strip()):
            errors.append(f"{cid}: sourced claim has no source url or title")
        if (source.get("url") or "").strip() and not (source.get("retrieved_at") or "").strip():
            errors.append(f"{cid}: sourced-by-url claim has no retrieved_at date")
    return errors


def _asset_errors(asset: dict, index: int) -> list[str]:
    errors = []
    aid = asset.get("id") or asset.get("description") or f"asset@{index}"
    status = asset.get("status", "planned")
    if status in {"collected", "cleared"} and not (asset.get("licence") or "").strip():
        errors.append(f"asset {aid}: {status} with no licence/rights note")
    return errors


def validate(doc: dict, allow_open: bool = False) -> dict:
    """Return {errors, warnings, open, unfilled, approvable}."""
    errors: list[str] = []
    warnings: list[str] = []
    open_claims: list[str] = []
    unfilled: list[str] = []
    if doc.get("schema") != SCHEMA:
        errors.append(f"schema must be {SCHEMA!r}")
    if not (doc.get("topic") or "").strip():
        errors.append("topic is required")
    claims = doc.get("claims")
    if not isinstance(claims, list) or not claims:
        errors.append("a dossier needs at least one claim")
        claims = []
    for i, claim in enumerate(claims):
        cid = claim.get("id") or f"claim@{i}"
        if not (claim.get("statement") or "").strip():
            unfilled.append(cid)
        errors.extend(_claim_errors(claim, i))
        if claim.get("status") in OPEN_STATUSES and (claim.get("statement") or "").strip():
            open_claims.append(cid)
    for i, asset in enumerate(doc.get("assets") or []):
        errors.extend(_asset_errors(asset, i))
    if open_claims and not allow_open:
        warnings.append(f"{len(open_claims)} open claim(s) (unverified/disputed/rejected): {', '.join(open_claims)}")
    if unfilled and not allow_open:
        warnings.append(f"{len(unfilled)} unfilled claim slot(s): {', '.join(unfilled)}")
    approvable = not errors and not open_claims and not unfilled
    return {"errors": errors, "warnings": warnings, "open": open_claims,
            "unfilled": unfilled, "approvable": approvable}


def to_citations(doc: dict) -> dict:
    claims = []
    for claim in doc.get("claims") or []:
        source = claim.get("source") or {}
        title = (source.get("title") or "").strip()
        url = (source.get("url") or "").strip()
        retrieved = (source.get("retrieved_at") or "").strip()
        parts = []
        if title:
            parts.append(title)
        if url:
            parts.append(url)
        citation = " — ".join(parts)
        if retrieved:
            citation = f"{citation} (retrieved {retrieved})" if citation else f"(retrieved {retrieved})"
        claims.append({
            "id": claim.get("id", ""),
            "section": claim.get("beat", ""),
            "text": (claim.get("statement") or "").strip(),
            "citation": citation,
            "status": "sourced" if claim.get("status") == "sourced" else claim.get("status", "unverified"),
        })
    return {"schema": CITATION_SCHEMA, "film": doc.get("topic", ""), "topic": doc.get("topic", ""),
            "claims": claims,
            "uncited": sum(1 for c in claims if c["text"] and not c["citation"])}


def hash_text(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def validation_errors(root: Path | None = None) -> list[str]:
    """Validate every shipped dossier under templates/video ([] means clean)."""
    base = Path(root) if root else DOSSIER_ROOT
    errors: list[str] = []
    for path in sorted(base.rglob("dossier.json")):
        try:
            doc = load_json(path)
        except DossierError as error:
            errors.append(f"research dossier {path}: {error}")
            continue
        result = validate(doc)
        for problem in result["errors"]:
            errors.append(f"research dossier {path.relative_to(ROOT)}: {problem}")
        if not result["approvable"]:
            errors.append(f"research dossier {path.relative_to(ROOT)}: not approvable "
                          f"({len(result['open'])} open, {len(result['unfilled'])} unfilled)")
    return errors


def search(topic: str, limit: int = 8) -> dict:
    """Record candidate internal references from search-hub (relevance not judged)."""
    try:
        completed = subprocess.run(["search-hub", "query", topic], capture_output=True, text=True, timeout=60)
    except (FileNotFoundError, subprocess.SubprocessError) as error:
        raise DossierError(f"search-hub unavailable: {error}") from None
    if completed.returncode != 0:
        raise DossierError(f"search-hub failed: {completed.stderr.strip()}")
    candidates = [line.strip() for line in completed.stdout.splitlines()
                  if line.strip().startswith("#")][:limit]
    return {"query": topic, "candidates": candidates, "raw": completed.stdout[:4000]}


def cmd_new(args) -> int:
    doc = new_dossier(args.topic, args.channel or "", args.format or "", args.claims)
    if args.search:
        doc["search"] = search(args.topic)
    save_json(Path(args.out), doc)
    print(f"wrote {args.out} ({len(doc['claims'])} claim slot(s))")
    return 0


def cmd_from_episode(args) -> int:
    doc = from_episode(load_json(Path(args.plan)))
    if args.out:
        save_json(Path(args.out), doc)
        print(f"wrote {args.out} ({len(doc['claims'])} claim slot(s), one per beat)")
    else:
        print(json.dumps(doc, indent=2))
    return 0


def cmd_validate(args) -> int:
    result = validate(load_json(Path(args.dossier)), allow_open=args.allow_open)
    if args.json:
        print(json.dumps(result, indent=2))
        return 0 if not result["errors"] and (result["approvable"] or args.allow_open) else 1
    if result["errors"]:
        print(f"FAIL: {len(result['errors'])} error(s)")
        for error in result["errors"]:
            print(f"  - {error}")
    for warning in result["warnings"]:
        print(f"  ! {warning}")
    if not result["errors"] and not result["warnings"]:
        print(f"ok: dossier approvable ({len(result['open'])} open, {len(result['unfilled'])} unfilled)")
    if result["errors"]:
        return 1
    if result["approvable"] or args.allow_open:
        print("ok: approvable")
        return 0
    print("NOT approvable: resolve the warnings above (or pass --allow-open to draft)")
    return 1 if not args.allow_open else 0


def cmd_to_citations(args) -> int:
    citations = to_citations(load_json(Path(args.dossier)))
    if args.out:
        save_json(Path(args.out), citations)
        print(f"wrote {args.out} ({len(citations['claims'])} claims, {citations['uncited']} uncited)")
    else:
        print(json.dumps(citations, indent=2))
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_new = sub.add_parser("new", help="Scaffold a dossier")
    p_new.add_argument("--topic", required=True)
    p_new.add_argument("--channel", default=None)
    p_new.add_argument("--format", default=None)
    p_new.add_argument("--claims", type=int, default=3)
    p_new.add_argument("--search", action="store_true", help="Record candidate internal references from search-hub")
    p_new.add_argument("--out", required=True)
    p_new.set_defaults(func=cmd_new)

    p_ep = sub.add_parser("from-episode", help="Scaffold one claim slot per episode beat")
    p_ep.add_argument("--plan", required=True)
    p_ep.add_argument("--out", default=None)
    p_ep.set_defaults(func=cmd_from_episode)

    p_val = sub.add_parser("validate", help="Gate the dossier (uncited/open claims)")
    p_val.add_argument("dossier")
    p_val.add_argument("--allow-open", action="store_true", help="Draft mode: warn instead of blocking open claims")
    p_val.add_argument("--json", action="store_true")
    p_val.set_defaults(func=cmd_validate)

    p_cit = sub.add_parser("to-citations", help="Convert a dossier into the film citation companion")
    p_cit.add_argument("dossier")
    p_cit.add_argument("--out", default=None)
    p_cit.set_defaults(func=cmd_to_citations)

    args = parser.parse_args()
    try:
        return args.func(args)
    except DossierError as error:
        print(f"error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
