#!/usr/bin/env python3
"""Import the complete 113-format Motion ad library from the durable research list.

The corpus markdown in `docs/research/video/corpora/` is the provenance source.
This tool parses every format line into the project-owned marketing registry
(`templates/video/marketing/ad-formats.json`) and preserves curated descriptions,
policy notes and mechanics from the previous hand-curated subset.

Usage:
  python3 tools/media-production/ad_formats_import.py extract
  python3 tools/media-production/ad_formats_import.py verify
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SOURCE = (
    ROOT
    / "docs"
    / "research"
    / "video"
    / "corpora"
    / "marketing-creative"
    / "lists"
    / "05-ad-formats-and-hit-rates.md"
)
OUT = ROOT / "templates" / "video" / "marketing" / "ad-formats.json"

FAMILY_MAP = {
    "Offer, product and static-promo formats": "offer-product",
    "Proof, social proof and comparison formats": "proof-comparison",
    "Demonstration, explanation and teaching formats": "demo-teaching",
    "Creator-voice and native-feed video formats": "creator-native",
    "Visual-craft and attention-grabbing formats": "visual-craft",
    "Interface and mockup formats (the ad dressed as a native screen)": "interface-mockup",
}

FUNNEL_MAP = {
    "not stated": "unspecified",
    "top of funnel": "top",
    "top to mid funnel": "top-mid",
    "mid funnel": "mid",
    "mid to bottom of funnel": "mid-bottom",
    "bottom of funnel": "bottom",
    "full funnel": "full",
}

KNOWN_MECHANICS = [
    ("Proof Stack", "proof-stack"),
    ("Social Witness", "social-witness"),
    ("Trojan Horse", "trojan-horse"),
    ("Implied Answer", "implied-answer"),
    ("Reframe", "reframe"),
    ("Sensory Proof", "sensory-proof"),
    ("Pattern Interrupt", "pattern-interrupt"),
    ("Data reframes skepticism", "data-reframes-skepticism"),
]


def slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def parse_medium(raw: str) -> tuple[list[str], bool]:
    if raw == "Video only":
        return ["video"], True
    if raw == "Static only":
        return ["static"], True
    if raw == "Video or Static":
        return ["video", "static"], True
    if raw == "medium not stated":
        return ["video", "static"], False
    raise ValueError(f"unrecognised medium: {raw!r}")


def parse_mechanics(raw: str | None) -> list[str]:
    if not raw:
        return []
    found: list[tuple[int, str]] = []
    for label, ident in KNOWN_MECHANICS:
        index = raw.find(label)
        if index >= 0:
            found.append((index, ident))
    if not found:
        cleaned = raw.split("(")[0].strip().rstrip(".")
        return [slug(cleaned)] if cleaned else []
    return [ident for _, ident in sorted(found)]


def evidence_grade(desc: str) -> str:
    if "Motion 2026 Meta:" in desc:
        return "primary"
    return "directional"


def parse_item(fid: str, raw: str, family: str) -> dict:
    body = raw.split(" Source:")[0].strip()
    tags = re.findall(r"\[([a-z]+)\]", body)
    tags = [t for t in tags if t in {"style", "stat", "check", "judgment", "token", "default", "example"}]
    body = re.sub(r"(\s*\[(?:style|stat|check|judgment|token|default|example)\])+\s*$", "", body).strip()

    record: dict = {
        "id": fid,
        "name": fid.replace("-", " ").title(),
        "family": family,
        "medium": ["video", "static"],
        "funnel": "unspecified",
        "description": body,
        "evidence_grade": evidence_grade(body),
        "source": f"marketing-creative/lists/05-ad-formats-and-hit-rates.md#{fid}",
        "tags": tags,
    }

    # Leading "Name: description"
    name_match = re.match(r"^(.*?):\s+(.*)$", body)
    if name_match:
        record["name"] = name_match.group(1).strip()
        body = name_match.group(2).strip()
        record["description"] = body

    medium_match = re.search(r"Medium\s+([^;]+);\s*funnel\s+([^.]+)\.", body)
    if not medium_match:
        raise ValueError(f"{fid}: could not parse medium/funnel")
    medium, medium_stated = parse_medium(medium_match.group(1).strip())
    record["medium"] = medium
    record["medium_stated"] = medium_stated
    funnel_raw = medium_match.group(2).strip()
    if funnel_raw not in FUNNEL_MAP:
        raise ValueError(f"{fid}: unknown funnel {funnel_raw!r}")
    record["funnel"] = FUNNEL_MAP[funnel_raw]

    description_end = medium_match.start()
    description = body[:description_end].strip().rstrip(".") + "."
    record["description"] = description[:1].upper() + description[1:]

    use_when = re.search(
        r"Use when:\s*(.*?)(?:\s+Pairs with mechanics:|\s+Motion 2026 Meta:|\s+Hit-rate leaderboard|\s+On the spend-use|\s+Vertical signal:|\s+Analysed sample|\s+Note:|$)",
        body,
    )
    if use_when:
        record["use_when"] = use_when.group(1).strip().rstrip(".")
    else:
        record["use_when"] = ""

    mechanics = re.search(
        r"Pairs with mechanics:\s*(.*?)(?:\s+Motion 2026 Meta:|\s+Hit-rate leaderboard|\s+On the spend-use|\s+Vertical signal:|\s+Analysed sample|\s+Note:|$)",
        body,
    )
    record["mechanics"] = parse_mechanics(mechanics.group(1) if mechanics else None)

    note = re.search(
        r"Note:\s*(.*?)(?:\s+Hit-rate leaderboard|\s+Analysed sample|\s+Vertical signal:|\s+Motion 2026|$)",
        body,
    )
    if note:
        record["policy_note"] = note.group(1).strip().rstrip(".") + "."

    hit = re.search(r"Motion 2026 Meta:\s*(\d+(?:\.\d+)?)% hit rate", body)
    if hit:
        record["hit_rate_pct"] = float(hit.group(1))
    rank = re.search(r"leaderboard position\s+(\d+)\s+of\s+25", body)
    if rank:
        record["leaderboard_rank"] = int(rank.group(1))
    spend_use = re.search(r"spend use(?: ratio)?\s+(\d+(?:\.\d+)?)", body)
    if spend_use:
        record["spend_use"] = float(spend_use.group(1))

    vertical = re.search(
        r"Vertical signal:\s*(.*?)(?:\s+Analysed sample|\s+Hit-rate|\s+On the spend-use|\s+Motion|\s+Note:|$)",
        body,
    )
    if vertical:
        record["vertical_signal"] = vertical.group(1).strip().rstrip(".")

    analysed = re.search(r"Analysed sample\s+(\d+)\s+ads", body)
    if analysed:
        sample: dict = {"analysed": int(analysed.group(1))}
        timed = re.search(r"(\d+)\s+timed", body)
        if timed:
            sample["timed"] = int(timed.group(1))
        median = re.search(r"median(?:\s+timed)?\s+(\d+(?:\.\d+)?)\s*s(?:\s*\(quartiles\s+([\d.-]+)\s*s\))?", body)
        if median:
            sample["median_length_s"] = float(median.group(1))
            if median.group(2):
                sample["quartiles_s"] = [float(x) for x in median.group(2).split("-")]
        spoken = re.search(r"spoken hook in\s+(\d+)%", body)
        if spoken:
            sample["spoken_hook_pct"] = int(spoken.group(1))
        no_cta = re.search(r"no stated CTA in\s+(\d+)%", body)
        if no_cta:
            sample["no_cta_pct"] = int(no_cta.group(1))
        record["sample"] = sample

    return record


def evidence_line(record: dict) -> str:
    parts: list[str] = []
    if "hit_rate_pct" in record:
        parts.append(f"Motion 2026 Meta: {record['hit_rate_pct']:g}% hit rate")
    if "leaderboard_rank" in record:
        parts.append(f"leaderboard #{record['leaderboard_rank']} of 25")
    if "spend_use" in record:
        parts.append(f"spend use {record['spend_use']:g}")
    sample = record.get("sample") or {}
    if sample.get("analysed") is not None:
        detail = f"{sample['analysed']} analysed ads"
        if sample.get("timed") is not None:
            detail += f", {sample['timed']} timed"
        if sample.get("median_length_s") is not None:
            detail += f", median {sample['median_length_s']:g} s"
        if sample.get("spoken_hook_pct") is not None:
            detail += f", spoken hook {sample['spoken_hook_pct']}%"
        if sample.get("no_cta_pct") is not None:
            detail += f", no stated CTA {sample['no_cta_pct']}%"
        parts.append(detail)
    if not parts:
        return "Corpus entry; no performance sample recorded (directional)."
    return "; ".join(parts)


def extract() -> int:
    lines = SOURCE.read_text(encoding="utf-8").splitlines()
    starts = [i for i, line in enumerate(lines) if "The 113 formats" in line]
    if not starts:
        raise SystemExit(f"could not find the 113-format section in {SOURCE}")
    family_heading: str | None = None
    records: list[dict] = []
    for line in lines[starts[0] :]:
        if line.startswith("### "):
            family_heading = line[4:].strip()
            continue
        if not (line.startswith("- **") and " — " in line):
            continue
        if family_heading not in FAMILY_MAP:
            continue
        match = re.match(r"- \*\*([^*]+)\*\* — (.*)", line)
        if not match:
            continue
        fid, raw = match.group(1).strip(), match.group(2)
        records.append(parse_item(fid, raw, FAMILY_MAP[family_heading]))
    if len(records) != 113:
        raise SystemExit(f"expected 113 formats, parsed {len(records)}")

    # Preserve curated clarifications from a previous file without keeping stale
    # data. Derived corpus fields always win; curated prose fills gaps.
    if OUT.is_file():
        previous = {f["id"]: f for f in json.loads(OUT.read_text()).get("formats", [])}
        for record in records:
            old = previous.get(record["id"], {})
            if not record.get("use_when") and old.get("use_when"):
                record["use_when"] = old["use_when"]
            if not record.get("mechanics") and old.get("mechanics"):
                record["mechanics"] = old["mechanics"]
            if not record.get("policy_note") and old.get("policy_note"):
                record["policy_note"] = old["policy_note"]

    for record in records:
        record["evidence"] = evidence_line(record)

    payload = {
        "schema": "vrooli.video.ad-formats/v1",
        "source": "docs/research/video/corpora/marketing-creative/lists/05-ad-formats-and-hit-rates.md",
        "note": (
            "Complete 113-format Motion ad library imported from the durable research list. "
            "Hit-rate figures are Motion's 2026 Meta sample (directional, winner-selected); "
            "not guarantees. Confirm brand/policy constraints before using comparison or "
            "before/after formats."
        ),
        "families": [
            {"id": "offer-product", "name": "Offer, product and static-promo"},
            {"id": "proof-comparison", "name": "Proof, social proof and comparison"},
            {"id": "demo-teaching", "name": "Demonstration, explanation and teaching"},
            {"id": "creator-native", "name": "Creator-voice and native-feed"},
            {"id": "visual-craft", "name": "Visual-craft and attention-grabbing"},
            {"id": "interface-mockup", "name": "Interface and mockup"},
        ],
        "formats": sorted(records, key=lambda r: (r["family"], r["id"])),
    }
    OUT.parent.mkdir(parents=True, exist_ok=True)
    OUT.write_text(json.dumps(payload, indent=2, ensure_ascii=False) + "\n")
    print(f"wrote {len(records)} ad formats to {OUT.relative_to(ROOT)}")
    return 0


def verify() -> int:
    if not OUT.is_file():
        raise SystemExit("ad-formats.json is missing; run extract")
    data = json.loads(OUT.read_text())
    formats = data.get("formats", [])
    if len(formats) != 113:
        raise SystemExit(f"expected 113 formats, found {len(formats)}")
    ids = [f["id"] for f in formats]
    if len(set(ids)) != len(ids):
        raise SystemExit("duplicate ad format ids")
    missing = [i for i in ids if not next(f for f in formats if f["id"] == i).get("description")]
    if missing:
        raise SystemExit(f"formats missing description: {missing[:5]}")
    print(f"ok: {len(formats)} ad formats across {len({f['family'] for f in formats})} families")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)
    sub.add_parser("extract").set_defaults(func=extract)
    sub.add_parser("verify").set_defaults(func=verify)
    args = parser.parse_args()
    return args.func()


if __name__ == "__main__":
    sys.exit(main())
