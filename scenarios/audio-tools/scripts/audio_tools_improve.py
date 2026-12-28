#!/usr/bin/env python3
"""Per-job improve loop for Audio Tools.

The skill in `skills/audio-tools-improve/SKILL.md` points here.  This module is
deliberately small and data-driven:

* `critique` applies the dictation rubric to one reference/hypothesis pair.
* `calibrate` checks the critic against planted defects and clean controls.
* `materialize` turns raw producer captures into candidate producer records.
* `climb` judges one candidate version against a frozen reference tier and a
  locked evidence snapshot, then emits a keep or reject decision with reasons.

It never invents a transcript or a reading.  Candidate text comes from a raw
producer capture, measured values come from the shared AU4 SQLite store, and
the database snapshot, reference tier and frozen cases are checked against a lock file before a
verdict is issued.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
import sqlite3
import sys
import unicodedata
from pathlib import Path
from typing import Any

from dictation_alignment import align

SCHEMA = "audio-tools.improve/v1"
CRITIC_ID = "critic:au5-dictation-v4"
DEFAULT_TARGET = 0.5
DEFAULT_MIN_COMPARISONS = 4
PUNCTUATION_OR_SYMBOL = ("P", "S")


def read_json(path: str | Path) -> Any:
    return json.loads(Path(path).read_text(encoding="utf-8"))


def write_json(path: str | Path, value: Any) -> None:
    p = Path(path)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False) + "\n", encoding="utf-8")


def sha256_file(path: str | Path) -> str:
    h = hashlib.sha256()
    with Path(path).open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def normalized_tokens(text: str) -> list[str]:
    """Match the product's transcriptmetrics v1 normalizer (lowercase, remove
    punctuation and symbols, collapse whitespace)."""
    text = unicodedata.normalize("NFKC", text or "").lower()
    text = "".join(ch for ch in text if not unicodedata.category(ch).startswith(PUNCTUATION_OR_SYMBOL))
    return text.split()


def surface_tokens(text: str) -> list[str]:
    """Whitespace tokens with edge punctuation removed, for protected-term
    discovery without changing case."""
    out = []
    for raw in (text or "").split():
        word = "".join(ch for ch in raw if not unicodedata.category(ch).startswith(PUNCTUATION_OR_SYMBOL))
        if word:
            out.append(word)
    return out


def protected_term_keys(reference: str, lexicon: set[str] | None = None) -> set[str]:
    """Terms the dictation rubric says must not be swapped: proper nouns,
    numbers/versions, mixed-case technical terms, and an explicit lexicon."""
    lexicon_lower = {t.lower() for t in (lexicon or set())}
    keys: set[str] = set()
    for word in surface_tokens(reference):
        lower = word.lower()
        has_inner_upper = any(ch.isupper() for ch in word[1:])
        has_digit = any(ch.isdigit() for ch in word)
        is_capitalized = word[0].isupper()
        if lower in lexicon_lower or has_inner_upper or has_digit or is_capitalized:
            keys.add(lower)
    return keys


def wrap_separator(left: str, right: str) -> str:
    """Keep Han and Japanese provider wraps consistent with the live normalizer."""
    def compact(char: str) -> bool:
        return char == "ー" or unicodedata.name(char, "").startswith(
            ("CJK UNIFIED IDEOGRAPH-", "CJK COMPATIBILITY IDEOGRAPH-", "HIRAGANA LETTER ", "KATAKANA LETTER "))

    marks = "、。，！？：；）】」』"
    if right in marks or (compact(right) and (compact(left) or left in marks)):
        return ""
    return " "


def unwrap_prose(text: str) -> str:
    """Match serving cleanup, retaining intentional paragraph and list breaks."""
    parts = []
    paragraph = False
    for line in text.replace("\r\n", "\n").split("\n"):
        line = " ".join(line.split())
        if not line:
            paragraph = True
            continue
        if parts:
            item = re.match(r"(?:[0-9]+[.)]|[-*•]) ", line)
            parts.append("\n\n" if paragraph else "\n" if item else wrap_separator(parts[-1][-1], line[0]))
        parts.append(line)
        paragraph = False
    return "".join(parts)


def writing_surface(reference: str, text: str, lexicon: set[str] | None) -> str:
    """Allow sentence capitalization only on an ordinary first word."""
    source = unwrap_prose(unicodedata.normalize("NFC", reference))
    value = unwrap_prose(unicodedata.normalize("NFC", text))
    first = source.partition(" ")[0]
    if any(c.isupper() or c.isdigit() for c in first[1:]):
        return value
    for term in lexicon or ():
        key = " ".join(unicodedata.normalize("NFC", term).split())
        if key and re.match(re.escape(key) + r"(?!\w)", source, re.IGNORECASE):
            return value
    return value[:1].lower() + value[1:]


def matched_surface_changed(source: str, draft: str, ops: list) -> bool:
    """Check retained words even when an unrelated lexical edit already failed."""
    def parts(text: str) -> tuple[list[str], list[str]]:
        words, standalone = [], []
        for piece in text.split():
            keys = normalized_tokens(piece)
            if keys:
                words.extend([piece] * len(keys))
            else:
                standalone.append(piece)
        return words, standalone

    left, marks = parts(source)
    right, other_marks = parts(draft)
    if marks != other_marks:
        return True
    i = j = 0
    for kind, a, b in ops:
        if kind == "match" and left[i] != right[j]:
            return True
        i += a is not None
        j += b is not None
    return False


def critique(reference: str, hypothesis: str, *, lexicon: set[str] | None = None) -> dict[str, Any]:
    """The dictation critic.  It is explainable: every defect names the edit
    and token, and every clean result lists the exact token path."""
    ref = normalized_tokens(reference)
    hyp = normalized_tokens(hypothesis)
    ops = align(ref, hyp)
    edits = [op for op in ops if op[0] != "match"]
    protected = protected_term_keys(reference, lexicon)
    defects: list[dict[str, Any]] = []
    if not ref and hypothesis.strip():
        defects.append({"code": "hallucinated_from_empty_reference", "detail": "reference is empty"})
    if ref and not hyp:
        defects.append({"code": "empty_transcript", "detail": "candidate transcript is empty"})
    elif ref and hyp and len(hyp) < len(ref) and hyp == ref[: len(hyp)] and edits:
        defects.append({"code": "tail_truncated", "detail": f"missing: {' '.join(ref[len(hyp):])}"})
    elif ref and hyp and len(hyp) > len(ref) and hyp[: len(ref)] == ref and edits:
        defects.append({"code": "hallucinated_tail", "detail": f"extra: {' '.join(hyp[len(ref):])}"})
    changed_protected = []
    for kind, r, h in edits:
        if r is not None and r in protected:
            changed_protected.append({"kind": kind, "reference": r, "hypothesis": h})
    if changed_protected:
        defects.append({
            "code": "protected_term_changed",
            "detail": changed_protected,
        })
    if edits and not defects:
        defects.append({
            "code": "word_edit",
            "detail": [{"kind": k, "reference": r, "hypothesis": h} for k, r, h in edits],
        })
    # Preserve lexical defects before adding the independent writing check.
    if ref and hyp:
        source = writing_surface(reference, reference, lexicon)
        draft = writing_surface(reference, hypothesis, lexicon)
        if source != draft and (not edits or matched_surface_changed(source, draft, ops)):
            defects.append({"code": "surface_mismatch", "detail": "retained text or punctuation differs"})
    zero_edit = 1.0 if not edits and len(ref) == len(hyp) else 0.0
    return {
        "critic": CRITIC_ID,
        "reference_tokens": ref,
        "hypothesis_tokens": hyp,
        "ops": [{"kind": k, "reference": r, "hypothesis": h} for k, r, h in ops],
        "edit_count": len(edits),
        "wer": round(len(edits) / len(ref), 6) if ref else None,
        "zero_edit_rate": zero_edit if ref else None,
        "false_insertion": None if ref else bool(hypothesis.strip()),
        "ready_to_send": bool(ref) and not defects,
        "requires_review": any(d["code"] == "surface_mismatch" for d in defects),
        "critical_defects": sum(d["code"] != "surface_mismatch" for d in defects),
        "defects": defects,
    }


def cmd_critique(args: argparse.Namespace) -> int:
    lexicon = set(args.lexicon or [])
    out = critique(args.reference, args.hypothesis, lexicon=lexicon)
    print(json.dumps(out, indent=2, sort_keys=True))
    return 0 if out["ready_to_send"] else 1


def craft_score(reference: str, hypothesis: str, *, lexicon: set[str] | None = None) -> dict[str, Any]:
    """Explainable 0-10 craft score for the dictation critic.

    A zero-edit, ready-to-send transcript scores 10. Any critical defect caps
    the score at 5.0 and subtracts a WER penalty, so every clean output ranks
    strictly above every defective output without hidden weights."""
    result = critique(reference, hypothesis, lexicon=lexicon)
    if result["wer"] is None or result["requires_review"]:
        score = None
    elif result["ready_to_send"]:
        score = 10.0
    else:
        score = max(0.0, min(5.0, 10.0 - 4.0 * result["critical_defects"] - 6.0 * result["wer"]))
    return {
        "schema": SCHEMA,
        "critic": CRITIC_ID,
        "rubric": "knowledge/DICTATE.md: ready-to-send zero-edit = 10; any critical defect <= 5 with WER penalty; no hidden weights",
        "reference": reference,
        "hypothesis": hypothesis,
        "score": round(score, 2) if score is not None else None,
        "false_insertion": result["false_insertion"],
        "requires_review": result["requires_review"],
        "critical_defects": result["critical_defects"],
        "wer": result["wer"],
        "zero_edit_rate": result["zero_edit_rate"],
        "defects": result["defects"],
    }


def cmd_score(args: argparse.Namespace) -> int:
    lexicon = set(args.lexicon or [])
    out = craft_score(args.reference, args.hypothesis, lexicon=lexicon)
    if args.out:
        write_json(args.out, out)
    print(json.dumps(out, indent=2, sort_keys=True))
    return 0


def cmd_calibrate(args: argparse.Namespace) -> int:
    fixture = read_json(args.fixtures)
    lexicon = set(fixture.get("lexicon", []))
    rows = []
    seeded = found = clean = clean_pass = 0
    for case in fixture["cases"]:
        result = critique(case["reference"], case["hypothesis"], lexicon=lexicon)
        codes = [d["code"] for d in result["defects"]]
        if case["kind"] == "planted":
            seeded += 1
            ok = case["expected_defect"] in codes
            found += int(ok)
        else:
            clean += 1
            ok = result["ready_to_send"]
            clean_pass += int(ok)
        rows.append({
            "id": case["id"],
            "kind": case["kind"],
            "expected_defect": case.get("expected_defect"),
            "found": ok,
            "critical": case.get("critical", False),
            "defect_codes": codes,
            "critical_defects": result["critical_defects"],
            "wer": result["wer"],
            "ready_to_send": result["ready_to_send"],
        })
    rate = found / seeded if seeded else 0.0
    passed = seeded >= 3 and rate >= 0.8 and clean > 0 and clean_pass == clean and all(
        row["found"] for row in rows if row["kind"] == "planted" and row["critical"]
    )
    out = {
        "schema": SCHEMA,
        "critic": CRITIC_ID,
        "fixtures": str(args.fixtures),
        "fixtures_sha256": sha256_file(args.fixtures),
        "seeded": seeded,
        "seeded_found": found,
        "detection_rate": round(rate, 6),
        "clean_controls": clean,
        "clean_controls_passed": clean_pass,
        "false_positives": clean - clean_pass,
        "passed": passed,
        "cases": rows,
    }
    write_json(args.out, out)
    print(json.dumps(out, indent=2, sort_keys=True))
    return 0 if passed else 1


def apply_transform(text: str, transforms: list[str], dictionary: dict[str, str]) -> str:
    value = text or ""
    for transform in transforms:
        if transform == "cleanup":
            value = re.sub(r"\bversion [0-9]+\. +[0-9]+\. ?[0-9]+\b",
                           lambda m: m.group().replace(". ", "."), unwrap_prose(value), flags=re.I | re.ASCII)
        elif transform == "dictionary":
            def word_part(ch: str) -> bool:
                return ch == "_" or ch.isalnum() or unicodedata.category(ch).startswith("M")

            for source, target in dictionary.items():
                def replace(match):
                    start, end = match.span()
                    if (start and word_part(value[start - 1])) or (end < len(value) and word_part(value[end])):
                        return match.group()
                    return target
                value = re.sub(re.escape(source), replace, value, flags=re.IGNORECASE)
        elif transform == "first_line_only":
            value = value.strip().splitlines()[0] if value.strip() else ""
        elif transform == "identity":
            pass
        else:
            raise SystemExit(f"unknown transform: {transform}")
    return value.strip()


def cmd_materialize(args: argparse.Namespace) -> int:
    cases = read_json(args.cases)
    candidate = read_json(args.candidate)
    dictionary = read_json(args.dictionary) if args.dictionary else {}
    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    emitted = []
    for case in cases["cases"]:
        key = case["case_key"]
        raw_path = Path(args.raw_dir) / f"{key}.stt.json"
        raw = read_json(raw_path)
        raw_text = raw.get("text") or ""
        hypothesis = apply_transform(raw_text, candidate["transforms"], dictionary)
        record_id = f"{candidate['id']}-{key}"
        record = {
            "producer": "stt.transcribe",
            "record_id": record_id,
            "job": "dictate",
            "case_key": key,
            "route_id": candidate["route_id"],
            "platform": candidate.get("platform", "linux/amd64"),
            "condition": candidate.get("condition", "gpu"),
            "latency_ms": raw.get("latency_ms", 0),
            "audio_path": case["audio_path"],
            "reference_text": case["reference"],
            "hypothesis_text": hypothesis,
            "metadata": {
                "candidate_version": candidate["id"],
                "transforms": candidate["transforms"],
                "raw_capture": str(raw_path),
                "raw_capture_sha256": sha256_file(raw_path),
                "raw_text": raw_text,
                "reference_text": case["reference"],
                "hypothesis_text": hypothesis,
            },
            "observed_at": args.observed_at,
        }
        path = out_dir / f"{candidate['id']}-{key}.json"
        write_json(path, record)
        emitted.append({
            "case_key": key,
            "record": str(path),
            "record_sha256": sha256_file(path),
            "raw_text": raw_text,
            "hypothesis_text": hypothesis,
        })
    summary = {
        "schema": SCHEMA,
        "candidate": candidate,
        "cases_sha256": sha256_file(args.cases),
        "dictionary_sha256": sha256_file(args.dictionary) if args.dictionary else None,
        "records": emitted,
    }
    write_json(Path(args.out_dir) / "materialized.json", summary)
    print(json.dumps(summary, indent=2, sort_keys=True))
    return 0


def verify_lock(lock_path: str | Path) -> dict[str, Any]:
    lock = read_json(lock_path)
    for entry in lock["files"]:
        path = Path(entry["path"])
        if not path.is_file():
            raise SystemExit(f"lock file missing: {path}")
        actual = sha256_file(path)
        if actual != entry["sha256"]:
            raise SystemExit(f"lock mismatch for {path}: expected {entry['sha256']} got {actual}")
    return lock


def load_store_candidate(db_path: str, job: str, route_id: str, platform: str, condition: str) -> tuple[list[dict], dict[str, list[dict]]]:
    path = Path(db_path).resolve()
    for suffix in ("-wal", "-journal"):
        sidecar = Path(str(path) + suffix)
        if sidecar.exists() and sidecar.stat().st_size:
            raise SystemExit("climb requires a standalone database snapshot")
    con = sqlite3.connect(path.as_uri() + "?mode=ro&immutable=1", uri=True)
    con.row_factory = sqlite3.Row
    takes = [dict(r) for r in con.execute(
        """SELECT t.id, t.case_id, t.route_id, t.platform, t.condition, t.producer_ref, t.latency_ms,
                  t.metadata_json, c.case_key, c.frozen
           FROM evidence_takes t JOIN evidence_cases c ON c.id=t.case_id
           WHERE t.job=? AND t.route_id=? AND t.platform=? AND t.condition=?
           ORDER BY c.case_key""", (job, route_id, platform, condition))]
    readings: dict[str, list[dict]] = {}
    for take in takes:
        rows = [dict(r) for r in con.execute(
            "SELECT sensor_id, metric, value, passed, kind, detail_json FROM evidence_readings WHERE take_id=?",
            (take["id"],))]
        readings[take["id"]] = rows
    con.close()
    return takes, readings


def cmd_climb(args: argparse.Namespace) -> int:
    lock = verify_lock(args.lock)
    pinned = {Path(entry["path"]).resolve() for entry in lock["files"]}
    if not {Path(args.tier).resolve(), Path(args.frozen_cases).resolve()} <= pinned:
        raise SystemExit("lock must pin both the evaluated tier and frozen cases")
    if Path(args.db).resolve() not in pinned:
        raise SystemExit("lock must pin the database snapshot")
    tier = read_json(args.tier)
    cases_doc = read_json(args.frozen_cases)
    case_by_key = {c["case_key"]: c for c in cases_doc["cases"]}
    lexicon = set(cases_doc.get("lexicon", [])) | set(tier.get("lexicon", []))
    ref_ids = [item["id"] for item in tier["items"]]
    if not ref_ids:
        raise SystemExit("frozen tier has no items")
    takes, readings = load_store_candidate(args.db, args.job, args.route, args.platform, args.condition)
    keys = [t["case_key"] for t in takes]
    if (not keys or len(case_by_key) != len(cases_doc["cases"])
            or len(keys) != len(case_by_key) or set(keys) != set(case_by_key)):
        raise SystemExit("frozen cohort requires exactly one take per distinct case")
    if any(not normalized_tokens(c["reference"]) for c in case_by_key.values()):
        raise SystemExit("no-target controls require false-insertion scoring outside the writing cohort")
    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    comparisons = []
    critical_total = 0
    accepted = 0
    for take in takes:
        key = take["case_key"]
        if key not in case_by_key:
            raise SystemExit(f"store case {key} is not in frozen cases file")
        if not take["frozen"]:
            raise SystemExit(f"case {key} is not frozen")
        case = case_by_key[key]
        metadata = json.loads(take["metadata_json"] or "{}") or {}
        hypothesis = metadata.get("hypothesis_text")
        if hypothesis is None:
            raise SystemExit(f"take {take['id']} metadata lacks hypothesis_text")
        critic = critique(case["reference"], hypothesis, lexicon=lexicon)
        stored = readings[take["id"]]
        floors = [r for r in stored if r["kind"] == "defect_floor"]
        if not floors:
            raise SystemExit(f"take {key} lacks defect floor readings")
        floor_failures = sorted(r["metric"] for r in floors if r["passed"] != 1)
        accuracy = {}
        for metric in ("zero_edit_rate", "wer"):
            matches = [r for r in stored if r["metric"] == metric]
            if (len(matches) != 1 or matches[0]["sensor_id"] != "dictate_accuracy"
                    or matches[0]["kind"] != "quality" or matches[0]["passed"] not in (0, 1)
                    or not isinstance(matches[0]["value"], (float, int))
                    or not math.isfinite(matches[0]["value"])):
                raise SystemExit(f"take {key} lacks valid accuracy evidence for {metric}")
            accuracy[metric] = matches[0]["value"]
        stored_zero = accuracy["zero_edit_rate"]
        stored_wer = accuracy["wer"]
        conflicts = []
        if abs(stored_zero - critic["zero_edit_rate"]) > 1e-6:
            conflicts.append(f"zero_edit store={stored_zero} critic={critic['zero_edit_rate']}")
        if abs(stored_wer - critic["wer"]) > 1e-4:
            conflicts.append(f"wer store={stored_wer} critic={critic['wer']}")
        critical = critic["critical_defects"] + len(floor_failures) + len(conflicts)
        ready = critic["ready_to_send"] and not floor_failures and not conflicts and stored_zero >= 1.0
        accepted += int(ready)
        critical_total += critical
        comparison = {
            "case_key": key,
            "take_id": take["id"],
            "hypothesis_text": hypothesis,
            "reference_text": case["reference"],
            "critic": critic,
            "stored": {
                "wer": stored_wer,
                "zero_edit_rate": stored_zero,
                "defect_floor_failures": floor_failures,
            },
            "evidence_conflicts": conflicts,
            "critical": critical,
            "accepted": ready,
        }
        comparisons.append(comparison)
        write_json(out_dir / "controls" / f"{key}#t={take['latency_ms'] / 1000:.2f}.json", comparison)
    n = len(comparisons)
    review_count = sum(c["critic"]["requires_review"] for c in comparisons)
    acceptance_rate = accepted / n
    kept = (
        n >= args.min_comparisons
        and critical_total == 0
        and acceptance_rate >= args.target
        and all(c["accepted"] for c in comparisons)
    )
    reasons: list[str] = []
    if n < args.min_comparisons:
        reasons.append(f"only {n} frozen comparisons, need {args.min_comparisons}")
    if critical_total:
        reasons.append(f"{critical_total} critical defects across {sum(1 for c in comparisons if c['critical'])} cases")
    if review_count:
        reasons.append(f"{review_count} surface mismatches require independent writing evaluation")
    if acceptance_rate < args.target:
        reasons.append(f"control acceptance rate {acceptance_rate:.3f} below bar {args.target:.3f}")
    if kept:
        decision = "keep"
        reasons = [f"all {n} frozen cases ready to send with zero critical defects; control acceptance rate {acceptance_rate:.3f} >= {args.target:.3f}"]
    else:
        decision = "reject"
    result = {
        "schema": "audio-tools.control-result/v2",
        "scope": "fixed_reference",
        "job": args.job,
        "version": args.version,
        "route_id": args.route,
        "platform": args.platform,
        "condition": args.condition,
        "critic": CRITIC_ID,
        "reference_tier": tier.get("id") or tier.get("tier"),
        "reference_items": ref_ids,
        "lock": {"path": str(args.lock), "sha256": sha256_file(args.lock), "verified_files": len(lock["files"])},
        "evidence_db": {"path": str(args.db), "sha256": sha256_file(args.db)},
        "frozen_cases": {"path": str(args.frozen_cases), "sha256": sha256_file(args.frozen_cases)},
        "tier_file": {"path": str(args.tier), "sha256": sha256_file(args.tier)},
        "decision": decision,
        "promoted": False,
        "reasons": reasons,
        "comparisons": len(comparisons),
        "accepted": accepted,
        "requires_review": review_count,
        "acceptance_rate": round(acceptance_rate, 6),
        "critical_defects": critical_total,
        "cases": comparisons,
    }
    write_json(out_dir / "result.json", result)
    write_json(out_dir / "decision.json", {
        "schema": "audio-tools.control-result/v2",
        "scope": "fixed_reference",
        "version": args.version,
        "route_id": args.route,
        "decision": decision,
        "reasons": reasons,
        "comparisons": n,
        "accepted": accepted,
        "requires_review": review_count,
        "acceptance_rate": round(acceptance_rate, 6),
        "critical_defects": critical_total,
        "result_sha256": sha256_file(out_dir / "result.json"),
    })
    print(json.dumps(result, indent=2, sort_keys=True))
    return 0 if kept else 2


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="command", required=True)

    c = sub.add_parser("critique")
    c.add_argument("--reference", required=True)
    c.add_argument("--hypothesis", required=True)
    c.add_argument("--lexicon", action="append", default=[])
    c.set_defaults(func=cmd_critique)

    c = sub.add_parser("calibrate")
    c.add_argument("--fixtures", required=True)
    c.add_argument("--out", required=True)
    c.set_defaults(func=cmd_calibrate)

    c = sub.add_parser("score")
    c.add_argument("--reference", required=True)
    c.add_argument("--hypothesis", required=True)
    c.add_argument("--lexicon", action="append", default=[])
    c.add_argument("--out")
    c.set_defaults(func=cmd_score)

    c = sub.add_parser("materialize")
    c.add_argument("--cases", required=True)
    c.add_argument("--raw-dir", required=True)
    c.add_argument("--candidate", required=True)
    c.add_argument("--dictionary")
    c.add_argument("--out-dir", required=True)
    c.add_argument("--observed-at", required=True)
    c.set_defaults(func=cmd_materialize)

    c = sub.add_parser("climb")
    c.add_argument("--db", required=True)
    c.add_argument("--job", default="dictate")
    c.add_argument("--platform", default="linux/amd64")
    c.add_argument("--condition", default="gpu")
    c.add_argument("--version", required=True)
    c.add_argument("--route", required=True)
    c.add_argument("--tier", required=True)
    c.add_argument("--frozen-cases", required=True)
    c.add_argument("--lock", required=True)
    c.add_argument("--out-dir", required=True)
    c.add_argument("--target", type=float, default=DEFAULT_TARGET)
    c.add_argument("--min-comparisons", type=int, default=DEFAULT_MIN_COMPARISONS)
    c.set_defaults(func=cmd_climb)
    return p


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
