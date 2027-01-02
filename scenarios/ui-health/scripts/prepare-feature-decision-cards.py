#!/usr/bin/env python3
"""Enrich browser feature-loss cards with exact build and knip evidence for the Hub.

The script consumes a Device Control `bas-feature-diff/v1` result and an optional
`ui-health.knip-evidence.v1` report. It emits a `ui-health.feature-decisions/v2`
document with one complete Hub decision card for each served feature loss.
It does not infer that missing crawl rows are deleted when coverage is incomplete.
"""
from __future__ import annotations

import argparse
import base64
import binascii
import io
import html
import json
import re
import sys
from pathlib import Path

from feature_evidence import (
    InvalidInput, Observations, interaction_state, bind_finding, measured_viewport,
    read_json, required_text, subject_key as bind_subject, validate_build_pair,
)

DIFF_SCHEMA = "bas-feature-diff/v1"
OUTPUT_SCHEMA = "ui-health.feature-decisions/v2"
KNIP_SCHEMA = "ui-health.knip-evidence/v1"
MAX_CARD_IMAGE_BYTES = 1 << 20
MAX_PAGE_EVIDENCE_BYTES = 1_350_000
MAX_PAGE_PIXELS = 16_000_000


def _check_images(images: list[tuple[str, bytes]], label: str) -> None:
    """Check the actual image streams within the Hub's decoded pixel budget."""
    try:
        from PIL import Image
    except ImportError as exc:
        raise InvalidInput("Install Pillow with PNG, JPEG and WebP support to verify evidence images") from exc
    remaining = MAX_PAGE_PIXELS
    for index, (kind, data) in enumerate(images):
        try:
            with Image.open(io.BytesIO(data), formats=[kind.upper()]) as image:
                remaining -= image.width * image.height
                if remaining < 0:
                    raise InvalidInput(f"{label} evidence exceeds 16 megapixels combined; crop the screenshots")
                image.verify()
            with Image.open(io.BytesIO(data), formats=[kind.upper()]) as image:
                image.load()
        except (OSError, SyntaxError, Image.DecompressionBombError, KeyError) as exc:
            raise InvalidInput(f"{label}.evidence[{index}] needs a complete, readable {kind} image") from exc


def _source_key(value: object) -> str:
    if not isinstance(value, str) or not value.strip():
        return ""
    text = value.replace("\\", "/").split("?", 1)[0].split("#", 1)[0]
    match = re.search(r"(?:^|/)src/(.+)$", text)
    return "src/" + match.group(1) if match else text.lstrip("./")


def _normalize_knip(knip: dict | None, before_features: dict[str, dict]) -> dict[str, list[dict]]:
    by_feature: dict[str, list[dict]] = {}
    if knip is None:
        return by_feature
    if knip.get("schema") == KNIP_SCHEMA:
        rows = knip.get("findings")
        if not isinstance(rows, list):
            raise InvalidInput("knip.findings must be an array")
        for row in rows:
            if not isinstance(row, dict):
                raise InvalidInput("each knip finding must be an object")
            feature_id = required_text(row.get("feature_id"), "knip finding.feature_id")
            by_feature.setdefault(feature_id, []).append(row)
        return by_feature

    # Knip's JSON reporter returns `files` for unused files and `issues` with
    # unused exports/types. Join only by an exact source path and exact
    # component name from the served baseline; never match by basename alone.
    files, issues = knip.get("files"), knip.get("issues")
    if not isinstance(files, list) or not isinstance(issues, list):
        raise InvalidInput("knip must be ui-health.knip-evidence.v1 or Knip JSON reporter output")
    unused_files = {_source_key(path) for path in files if isinstance(path, str)}
    issue_map = {_source_key(row.get("file")): row for row in issues if isinstance(row, dict) and isinstance(row.get("file"), str)}
    for feature_id, feature in before_features.items():
        source_key = _source_key(feature.get("source"))
        if not source_key:
            continue
        if source_key in unused_files:
            by_feature.setdefault(feature_id, []).append({
                "symbol": str(feature.get("label") or feature_id), "file": source_key,
                "reason": "Knip reports this source file as unused.",
            })
            continue
        issue = issue_map.get(source_key)
        if not issue:
            continue
        name = str(feature.get("label") or "").strip()
        for kind in ("exports", "types", "nsExports", "nsTypes", "classMembers", "enumMembers"):
            entries = issue.get(kind) or []
            if isinstance(entries, dict):
                entries = [entry for group in entries.values() for entry in (group if isinstance(group, list) else [group])]
            for entry in entries if isinstance(entries, list) else []:
                if not isinstance(entry, dict) or entry.get("name") != name:
                    continue
                by_feature.setdefault(feature_id, []).append({
                    "symbol": name, "file": source_key, "line": entry.get("line"),
                    "reason": f"Knip reports {kind} `{name}` as unused.",
                })
    return by_feature


def build_cards(diff: dict, before_inventory: dict, after_inventory: dict, knip: dict | None = None) -> dict:
    if diff.get("schema") != DIFF_SCHEMA:
        raise InvalidInput(f"diff.schema must be {DIFF_SCHEMA}")
    before, after = diff.get("before"), diff.get("after")
    if not isinstance(before, dict) or not isinstance(after, dict):
        raise InvalidInput("diff must include measured before and after identities")
    scenario = required_text(before.get("scenario"), "before.scenario")
    if scenario != required_text(after.get("scenario"), "after.scenario"):
        raise InvalidInput("before and after must name the same scenario")
    before_build = required_text(before.get("build"), "before.build")
    after_build = required_text(after.get("build"), "after.build")
    validate_build_pair(before_build, after_build)
    viewport = measured_viewport(before)
    if measured_viewport(after) != viewport:
        raise InvalidInput("before and after must name the same viewport")
    for inventory, label, expected_build in ((before_inventory, "before inventory", before_build), (after_inventory, "after inventory", after_build)):
        identity = inventory.get("identity")
        if not isinstance(identity, dict) or identity.get("scenario") != scenario or identity.get("build") != expected_build:
            raise InvalidInput(f"{label} must match the diff's scenario and measured build")
        if measured_viewport(identity) != viewport:
            raise InvalidInput(f"{label} must match the diff viewport")
    before_features = Observations(before_inventory, "before inventory").rows
    observations = Observations(after_inventory, "after inventory")
    knip_by_feature = _normalize_knip(knip, before_features)

    cards = diff.get("cards")
    if not isinstance(cards, list):
        raise InvalidInput("diff.cards must be an array")
    output = []
    seen: set[str] = set()
    for index, raw in enumerate(cards):
        label = f"diff.cards[{index}]"
        if not isinstance(raw, dict):
            raise InvalidInput(f"{label} must be an object")
        feature_id = required_text(raw.get("feature_id"), f"{label}.feature_id")
        if feature_id in seen:
            raise InvalidInput(f"duplicate disappeared feature id: {feature_id}")
        seen.add(feature_id)
        served_feature = before_features.get(feature_id)
        if served_feature is None:
            raise InvalidInput(f"{feature_id} is not present in the before inventory")
        if feature_id in observations.rows:
            raise InvalidInput(f"{feature_id} is still present in the after inventory; this is not a served loss")
        required_text(served_feature.get("screenshot"), "before feature screenshot")
        observations.require_absence_evidence(served_feature)
        location = raw.get("location")
        if not isinstance(location, dict):
            raise InvalidInput(f"{label}.location must be an object")
        finding_rows = knip_by_feature.get(feature_id, [])
        source_rows = []
        for row in finding_rows:
            source_rows.append({
                "tool": "knip",
                "symbol": required_text(row.get("symbol"), f"knip finding for {feature_id}.symbol"),
                "file": required_text(row.get("file"), f"knip finding for {feature_id}.file"),
                "line": row.get("line") if isinstance(row.get("line"), int) and row.get("line") > 0 else None,
                "reason": required_text(row.get("reason"), f"knip finding for {feature_id}.reason"),
            })
        source = source_rows[0] if source_rows else None
        source_file = source["file"] if source else served_feature.get("source")
        component_name = source["symbol"] if source else (served_feature.get("label") if served_feature.get("kind") == "component" else "")
        route = required_text(location.get("screen"), f"{label}.location.screen")
        if route != served_feature.get("route"):
            raise InvalidInput(f"{label}.location.screen must match the served feature route")
        kind = required_text(raw.get("feature_kind", "served feature"), f"{label}.feature_kind")
        finding_version = bind_finding(scenario, feature_id, before_build, after_build, viewport, served_feature)
        card_id = required_text(raw.get("id"), f"{label}.id")
        subject_key = bind_subject(card_id, feature_id, finding_version)
        evidence = raw.get("evidence")
        if not isinstance(evidence, list) or len(evidence) < 2:
            raise InvalidInput(f"{label} must carry both before-feature and after-screen images")
        if not any(isinstance(item, dict) and "after" in str(item.get("alt", "")).lower() for item in evidence):
            raise InvalidInput(f"{label} has no after-screen image; an absent feature is not proof of a served loss")
        images = []
        for evidence_index, item in enumerate(evidence):
            if not isinstance(item, dict) or not isinstance(item.get("image"), str) or not item["image"].startswith("data:image/"):
                raise InvalidInput(f"{label}.evidence[{evidence_index}] must embed an image data URI")
            match = re.fullmatch(r"data:image/(png|jpeg|webp);base64,([A-Za-z0-9+/=]+)", item["image"])
            if not match:
                raise InvalidInput(f"{label}.evidence[{evidence_index}] has an unsupported image data URI")
            try:
                image_bytes = base64.b64decode(match[2], validate=True)
            except (ValueError, binascii.Error) as exc:
                raise InvalidInput(f"{label}.evidence[{evidence_index}] has invalid image base64") from exc
            if not image_bytes or len(image_bytes) > MAX_CARD_IMAGE_BYTES:
                raise InvalidInput(f"{label}.evidence[{evidence_index}] image must be 1 byte to 1 MiB")
            required_text(item.get("alt"), f"{label}.evidence[{evidence_index}].alt")
            images.append((match[1], image_bytes))
        if sum(len(data) for _, data in images) > MAX_PAGE_EVIDENCE_BYTES:
            raise InvalidInput(f"{label} evidence exceeds the phone page's 1.35 MB image budget; use tighter crops or optimized images")
        _check_images(images, label)

        reason = (
            f"The served feature disappeared, and knip also reports {source['symbol']} as unused. Review the source proof before choosing."
            if source else
            "The feature disappeared from the served screen, and no matching knip result confirms that its code is unused."
        )
        output.append({
            "schema": "research-feature-decision/v2",
            "id": card_id,
            "scenario": scenario,
            "feature_id": feature_id,
            "title": required_text(raw.get("title"), f"{label}.title"),
            "location": {
                "screen": route,
                "taps": location.get("taps") if isinstance(location.get("taps"), list) else [],
                "component": component_name or "",
                "source": source_file or "",
            },
            "summary": required_text(raw.get("summary"), f"{label}.summary"),
            "evidence": evidence,
            "options": [
                {"key": "keep", "label": "Keep this feature", "effect": "Restore or retain this feature in the changed build, then verify it on the served screen."},
                {"key": "drop", "label": "Drop this feature", "effect": "Delete or remove the code for this feature, then verify the next inventory no longer finds it."},
            ],
            "recommendation": "keep",
            "recommendation_reason": reason,
            "status": "pending",
            "answer": None,
            "subject_key": subject_key,
            "terms": [{"word": "knip", "meaning": "A code scanner that reports code with no known use. A report is evidence to review, not proof that a feature should be deleted."}],
            "finding": {
                "version": finding_version,
                "viewport": viewport,
                "before_build": before_build,
                "after_build": after_build,
                "kind": str(served_feature.get("kind") or kind),
                "component": component_name or "",
                "source": source_file or "",
                "knip": source_rows,
                "served_feature": {
                    "kind": served_feature["kind"], "identity": served_feature["identity"], "route": route,
                    **({"state": interaction_state(served_feature)} if "state" in served_feature else {}),
                },
            },
        })
    return {"schema": OUTPUT_SCHEMA, "scenario": scenario, "before_build": before_build,
            "after_build": after_build, "cards": output,
            "disposition_policy": "Each answer remains open until a later served inventory confirms restoration (keep) or source deletion (drop)."}


def render_card(card: dict) -> str:
    esc = lambda value: html.escape(str(value), quote=True)
    finding = card["finding"]
    evidence = "".join(
        f'<figure><img src="{esc(item["image"])}" alt="{esc(item.get("alt", "Feature evidence"))}"><figcaption>{esc(item.get("alt", "Feature evidence"))}</figcaption></figure>'
        for item in card["evidence"]
    )
    choices = "".join(
        f'<section><h2>{esc(option["label"])}</h2><p>{esc(option["effect"])}</p><button type="button" data-od-answer="{esc(option["key"])}">Choose {esc(option["key"])}</button></section>'
        for option in card["options"]
    )
    terms = "".join(f"<dt>{esc(term['word'])}</dt><dd>{esc(term['meaning'])}</dd>" for term in card["terms"])
    terms_html = f"<h2>Words used</h2><dl>{terms}</dl>" if terms else ""
    location = card["location"]
    path = " → ".join(esc(step) for step in location["taps"])
    component = f"<p>Component: {esc(location['component'])}</p>" if location["component"] else ""
    source = f"<p>Source: {esc(location['source'])}</p>" if location["source"] else ""
    return (
        '<!doctype html><html lang="en"><head><meta charset="utf-8">'
        '<meta name="viewport" content="width=device-width, initial-scale=1">'
        '<style> :root{color-scheme:light;font-family:Inter,ui-sans-serif,system-ui,-apple-system,sans-serif;color:#172033;background:#f4f6fa}*{box-sizing:border-box}body{margin:0;padding:16px}main{max-width:760px;margin:0 auto;padding:clamp(20px,5vw,40px);background:#fff;border:1px solid #e2e7f0;border-radius:22px;box-shadow:0 16px 48px #17203312}h1{font-size:clamp(1.5rem,4vw,2rem);line-height:1.15;margin:0 0 12px}h2{font-size:1rem;margin:0 0 8px}p{line-height:1.55;color:#46536b}figure{margin:18px 0;padding:10px;background:#f7f8fb;border:1px solid #e6eaf1;border-radius:14px}img{display:block;width:100%;height:auto;border-radius:8px}figcaption{font-size:.8rem;color:#68758b;margin:8px 2px 0}main>p:first-of-type{font-size:1.05rem}main>p:nth-of-type(2){padding:12px 14px;background:#f7f8fb;border-radius:10px;font-size:.9rem}main>p:nth-of-type(4){padding:14px;border-left:3px solid #5369d8;background:#f4f6ff;border-radius:0 10px 10px 0}section{border:1px solid #dfe5ef;border-radius:14px;padding:16px;margin:12px 0}section p{margin:0 0 14px}button{width:100%;min-height:48px;border:0;border-radius:10px;background:#304fc7;color:white;font:inherit;font-size:1rem;font-weight:600;padding:12px 16px;cursor:pointer}section+section button{background:#fff;border:1px solid #aeb9cc;color:#28364e}dl{display:grid;grid-template-columns:minmax(80px,130px) 1fr;gap:8px 14px;padding:14px;background:#f7f8fb;border-radius:12px}dt{font-weight:650}dd{margin:0;color:#46536b;line-height:1.45}@media(min-width:640px){body{padding:32px}main{padding:40px}main>h2{margin-top:28px}section{display:grid;grid-template-columns:1fr auto;gap:4px 20px;align-items:center}section h2,section p{grid-column:1}section button{grid-column:2;grid-row:1/3;width:auto;min-width:170px}}</style>'
        f'<title>{esc(card["title"])}</title></head><body>'
        f'<main data-research-feature-card="v2" data-card-id="{esc(card["id"])}" '
        f'data-feature-id="{esc(card["feature_id"])}" data-finding-version="{esc(finding["version"])}" '
        f'data-before-build="{esc(finding["before_build"])}" data-after-build="{esc(finding["after_build"])}">'
        f'<h1>{esc(card["title"])}</h1><p>{esc(card["summary"])}</p>'
        f'<p>Where: {esc(location["screen"])} · {esc(finding["viewport"])} · How to get there: {path}</p>{component}{source}'
        f'{evidence}<p>Recommended: {esc(card["recommendation"])}. {esc(card["recommendation_reason"])}</p>'
        f'<h2>Your choices</h2>{choices}{terms_html}</main>'
        '<script>document.addEventListener("click",function(e){var b=e.target.closest&&e.target.closest("[data-od-answer]");if(b&&window.hub&&window.hub.prefill)window.hub.prefill("answer",b.getAttribute("data-od-answer"))});</script>'
        '</body></html>'
    )


def render_brief(card: dict) -> str:
    location = card["location"]
    finding = card["finding"]
    taps = " → ".join(location["taps"])
    source = f"`{location['source']}`" if location["source"] else "not identified by source maps or Knip"
    return (
        f"# {card['id']} · keep or drop {card['title']}\n\n"
        f"{card['summary']}\n\n"
        f"**Where:** `{location['screen']}` ({taps}) at {finding['viewport']}. **Component:** {location['component'] or 'not identified'}. **Source:** {source}.\n\n"
        f"**Finding version:** `{finding['version']}`. **Before:** `{finding['before_build']}`. **After:** `{finding['after_build']}`.\n\n"
        "## Work after the operator answers\n\n"
        "- **Keep:** restore or retain this exact feature, then take a new served inventory that shows it present.\n"
        "- **Drop:** remove the code that provides this exact feature, review Knip results for leftover code, then take a new served inventory that shows it absent.\n\n"
        "## Close the finding\n\n"
        "Join the Hub resolution event by the card's `subject_key`. Keep this finding open until the answer has been applied and the new inventory proves the result. Record the final inventory build ID and any source deletion proof with this card ID and finding version. Do not use a missing or uncovered route as proof of deletion.\n"
    )


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--diff", required=True, type=Path)
    parser.add_argument("--before", required=True, type=Path, help="the exact before inventory used by the diff")
    parser.add_argument("--after", required=True, type=Path, help="the exact after inventory used by the diff")
    parser.add_argument("--knip", required=True, type=Path, help="the read-only Knip JSON report for the same source build")
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--pages-dir", type=Path, help="where phone-ready Hub explainer pages are written")
    args = parser.parse_args()
    try:
        result = build_cards(read_json(args.diff, "browser feature comparison"), read_json(args.before, "before inventory"),
                             read_json(args.after, "after inventory"), read_json(args.knip, "knip evidence"))
        args.output.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        pages_dir = args.pages_dir or args.output.with_name(args.output.stem + "-pages")
        pages_dir.mkdir(parents=True, exist_ok=True)
        for card in result["cards"]:
            (pages_dir / f"{card['id']}.json").write_text(json.dumps(card, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            (pages_dir / f"{card['id']}.html").write_text(render_card(card), encoding="utf-8")
            (pages_dir / f"{card['id']}.BRIEF.md").write_text(render_brief(card), encoding="utf-8")
    except (InvalidInput, OSError) as exc:
        print(f"feature decision cards rejected: {exc}", file=sys.stderr)
        return 2
    print(json.dumps({"status": "ok", "cards": len(result["cards"]), "scenario": result["scenario"], "output": str(args.output), "pages": str(pages_dir)}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
