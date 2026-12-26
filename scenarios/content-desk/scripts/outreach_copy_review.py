#!/usr/bin/env python3
"""Deterministic copy-quality gate for outreach sequences.

Checks the kinds of failure that make otherwise compliant outreach weak:
spam/slop phrases, unsupported performance claims, overlong first touches,
missing questions, raw generic tokens, missing branches and missing send
guards/footer requirements. It is a pre-review aid, not a substitute for the
operator's exact-revision judgment or claim evidence.
"""
from __future__ import annotations

import json
import re
from pathlib import Path

import outreach_reply as reply_mod

SLOP_PATTERNS = [
    (r"\bjust checking in\b", "just checking in"),
    (r"\bjust following up\b", "just following up"),
    (r"\btouch(ing)? base\b", "touch base"),
    (r"\bhope (this|you) (finds|are|is) (you )?well\b", "hope you are well"),
    (r"\bhope (this|you) (finds|are) (you )?well\b", "hope you are well"),
    (r"\bquick question\b", "quick question"),
    (r"\bgame[- ]changer\b", "game-changer"),
    (r"\brevolutionary\b", "revolutionary"),
    (r"\bworld[- ]class\b", "world-class"),
    (r"\bcutting[- ]edge\b", "cutting-edge"),
    (r"\bunlock (the )?potential\b", "unlock potential"),
    (r"\bsupercharge\b", "supercharge"),
    (r"\bsynergy\b", "synergy"),
    (r"\bact now\b", "act now"),
    (r"\blimited time\b", "limited time"),
    (r"\brisk[- ]free\b", "risk-free"),
    (r"\bdear (sir|madam)\b", "dear sir/madam"),
    (r"\bto whom it may concern\b", "to whom it may concern"),
    (r"\bat your earliest convenience\b", "at your earliest convenience"),
    (r"\bas per my last email\b", "as per my last email"),
    (r"\bcircle back\b", "circle back (prefer a dated concrete follow-up)"),
]

CLAIM_PATTERNS = [
    (r"\bproven\b", "proven"),
    (r"\btrusted by\b", "trusted by"),
    (r"\bused by\s+\d", "used by N"),
    (r"\b(thousands|hundreds) of\b", "quantity claim"),
    (r"\bincrease[sd]? (your )?(leads|sales|revenue|bookings)\b", "performance increase claim"),
    (r"\bdouble your\b", "double your"),
    (r"\bguaranteed? results?\b", "guaranteed results"),
    (r"\bcase stud(y|ies)\b", "case study"),
    (r"\bclients? (saw|report)\b", "client result claim"),
    (r"\bbest[- ]in[- ]class\b", "best-in-class"),
    (r"\bleading provider\b", "leading provider"),
    (r"\bguarantee[sd]?\b", "guarantee"),
]

NEGATION_RE = re.compile(r"\b(no|not|never|without|isn't|aren't|don't|do not|can't|cannot)\b", re.I)
GENERIC_TOKEN_RE = re.compile(r"(\[(company|name|business|first name|your name)\]|(?<!\{)\{(company|name|business|first_name)\}(?!\}))", re.I)

REQUIRED_CLASSES = set(reply_mod.CLASSES)


def _word_count(text: str) -> int:
    return len(re.findall(r"[A-Za-z0-9$%']+", text or ""))


def _negated(text: str, start: int, end: int) -> bool:
    window = text[max(0, start - 32):start]
    return bool(NEGATION_RE.search(window))


def _scan_text(text: str) -> list[dict]:
    issues: list[dict] = []
    for pattern, label in SLOP_PATTERNS:
        for m in re.finditer(pattern, text or "", re.I):
            issues.append({"severity": "warn", "code": "slop_phrase", "detail": label,
                           "match": m.group(0)[:60]})
    for pattern, label in CLAIM_PATTERNS:
        for m in re.finditer(pattern, text or "", re.I):
            if _negated(text, m.start(), m.end()):
                continue
            issues.append({"severity": "warn", "code": "unsupported_claim_needs_review", "detail": label,
                           "match": m.group(0)[:60]})
    for m in GENERIC_TOKEN_RE.finditer(text or ""):
        issues.append({"severity": "error", "code": "generic_token", "detail": m.group(0),
                       "match": m.group(0)})
    return issues


def _outbound_nodes(sequence: dict) -> tuple[list[dict], str]:
    if sequence.get("reply_branches") is not None:
        return list(sequence.get("nodes") or []), "scryr.sequence.v1"
    return [n for n in sequence.get("nodes") or [] if n.get("kind") == "outbound"], "vrooli.outreach.sequence/v1"


def _classes_in_sequence(sequence: dict) -> set[str]:
    found: set[str] = set()
    if sequence.get("reply_branches") is not None:
        for br in sequence.get("reply_branches") or []:
            trig = br.get("trigger")
            if trig in REQUIRED_CLASSES:
                found.add(trig)
            elif trig in reply_mod.TRIGGER_TO_CLASS:
                found.add(reply_mod.TRIGGER_TO_CLASS[trig])
    for node in sequence.get("nodes") or []:
        cls = node.get("trigger_class")
        if cls:
            found.add(cls)
    return found


def review_sequence(sequence_id: str, sequence: dict) -> dict:
    issues: list[dict] = []
    nodes, variant = _outbound_nodes(sequence)
    if not nodes:
        issues.append({"severity": "error", "code": "no_outbound_nodes", "detail": "sequence has no outbound nodes"})
    if not sequence.get("send_guard") and not sequence.get("global_safety"):
        # v1 stores send_guard on nodes, SC2 stores global_safety; check node-level too.
        pass
    is_v1 = variant == "vrooli.outreach.sequence/v1"
    if is_v1 and not sequence.get("footer_requirements"):
        issues.append({"severity": "warn", "code": "missing_footer_requirements",
                       "detail": "v1 sequence has no footer_requirements"})
    if not is_v1 and not sequence.get("global_safety"):
        issues.append({"severity": "error", "code": "missing_global_safety",
                       "detail": "SCRYR sequence has no global_safety"})

    for idx, node in enumerate(nodes):
        nid = node.get("id") or f"node-{idx}"
        body = node.get("body") or ""
        subject_options = node.get("subject_options") or []
        if not body.strip():
            issues.append({"severity": "error", "code": "empty_body", "node": nid})
        words = _word_count(body)
        if words > 120:
            severity = "error" if idx == 0 else "warn"
            issues.append({"severity": severity, "code": "over_word_limit", "node": nid,
                           "detail": f"{words} words (limit 120)"})
        if not subject_options:
            issues.append({"severity": "warn", "code": "missing_subject", "node": nid})
        for subj in subject_options:
            if len(subj) > 78:
                issues.append({"severity": "warn", "code": "long_subject", "node": nid,
                               "detail": f"{len(subj)} chars: {subj[:60]}"})
            if "!!" in subj or subj.isupper():
                issues.append({"severity": "warn", "code": "spammy_subject", "node": nid,
                               "detail": subj[:60]})
        if idx == 0 and "?" not in body:
            issues.append({"severity": "warn", "code": "first_touch_no_question", "node": nid,
                           "detail": "first outbound has no question mark; check the single ask is clear"})
        for issue in _scan_text(body):
            issue.setdefault("node", nid)
            issues.append(issue)
        for issue in _scan_text(" | ".join(subject_options)):
            issue.setdefault("node", nid)
            issues.append(issue)
        if len(body) > 2500:
            issues.append({"severity": "warn", "code": "long_body", "node": nid, "detail": f"{len(body)} chars"})
        if not node.get("send_guard") and not sequence.get("global_safety"):
            issues.append({"severity": "error", "code": "missing_send_guard", "node": nid})

    # Branch coverage.
    found = _classes_in_sequence(sequence)
    missing = sorted(REQUIRED_CLASSES - found)
    if missing:
        issues.append({"severity": "error", "code": "missing_branch_classes", "detail": ", ".join(missing)})

    # Branch bodies and guards.
    if is_v1:
        branches = [n for n in sequence.get("nodes") or [] if n.get("kind") in {"branch", "terminal"}]
    else:
        branches = list(sequence.get("reply_branches") or [])
    for br in branches:
        bid = br.get("id") or "branch"
        if not (br.get("body") or "").strip():
            issues.append({"severity": "error", "code": "empty_branch_body", "node": bid})
        for issue in _scan_text(br.get("body") or ""):
            issue.setdefault("node", bid)
            issues.append(issue)
        if not br.get("send_guard") and not sequence.get("global_safety"):
            issues.append({"severity": "error", "code": "missing_branch_send_guard", "node": bid})
        if not (br.get("next_state") or br.get("exit_state")):
            issues.append({"severity": "warn", "code": "branch_missing_next_state", "node": bid})

    errors = sum(1 for i in issues if i["severity"] == "error")
    warnings = sum(1 for i in issues if i["severity"] == "warn")
    return {
        "sequence": sequence_id,
        "variant": variant,
        "outbound_nodes": len(nodes),
        "branches": len(branches),
        "errors": errors,
        "warnings": warnings,
        "issues": issues,
    }


def review_campaign(campaign_id: str, campaign: dict, sequences: dict[str, dict]) -> dict:
    seq_ids = []
    for sid in campaign.get("sequence_ids") or []:
        stem = sid.removeprefix("scryr-")
        if stem in sequences:
            seq_ids.append((sid, stem))
    results = [review_sequence(sid, sequences[stem]) for sid, stem in seq_ids]
    return {
        "campaign": campaign_id,
        "sequences": results,
        "errors": sum(r["errors"] for r in results),
        "warnings": sum(r["warnings"] for r in results),
    }


def review_all(campaigns: dict[str, dict], sequences: dict[str, dict]) -> dict:
    campaigns_report = [review_campaign(cid, c, sequences) for cid, c in sorted(campaigns.items())]
    errors = sum(c["errors"] for c in campaigns_report)
    warnings = sum(c["warnings"] for c in campaigns_report)
    return {
        "schema": "vrooli.outreach.copy-review/v1",
        "note": "Deterministic pre-review gate; not a substitute for claim evidence or operator exact-revision review. Warnings require judgment; errors should be fixed before packet generation/approval.",
        "campaigns": campaigns_report,
        "summary": {
            "campaigns": len(campaigns_report),
            "sequences": sum(len(c["sequences"]) for c in campaigns_report),
            "errors": errors,
            "warnings": warnings,
        },
    }
