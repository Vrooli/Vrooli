"""Deterministic checks for one candidate and its metadata."""
import json
import re

def as_text(value) -> str:
    return value if isinstance(value, str) else json.dumps(value)


def check_rule(text: str, rule: dict) -> tuple[bool, str]:
    kind = rule.get("kind")
    words = text.split()
    if kind == "words_max":
        n = len(words)
        return n <= int(rule["value"]), f"{n} words (max {rule['value']})"
    if kind == "words_min":
        n = len(words)
        return n >= int(rule["value"]), f"{n} words (min {rule['value']})"
    if kind == "regex_required":
        flags = re.I | re.M if rule.get("case_insensitive", True) else re.M
        matches = re.findall(rule["pattern"], text, flags)
        need = int(rule.get("min_count", 1))
        return len(matches) >= need, f"{len(matches)} match(es), need {need}"
    if kind == "regex_forbidden":
        flags = re.I | re.M if rule.get("case_insensitive", True) else re.M
        matches = list(re.finditer(rule["pattern"], text, flags))
        if rule.get("allow_negated"):
            negation = re.compile(
                r"\b(?:not|no|never|without|doesn['’]t|don['’]t|isn['’]t|aren['’]t|cannot|can['’]t|does not|do not|is not)\b",
                re.I,
            )
            matches = [
                m for m in matches
                if not negation.search(text[max(0, m.start() - 70): m.start()])
            ]
        detail = ""
        if matches:
            detail = f"matched {matches[0].group(0)!r}"[:160]
        return len(matches) == 0, detail or "no forbidden match"
    if kind == "subject_line":
        max_chars = int(rule.get("max_chars", 78))
        lines = [line.strip() for line in text.splitlines() if line.strip()]
        for line in lines:
            if line.lower().startswith("subject:"):
                value = line.split(":", 1)[1].strip()
                return bool(value) and len(value) <= max_chars, f"{len(value)} chars (max {max_chars})"
        return False, "missing Subject: line"
    if kind == "bullet_count":
        lines = [line for line in text.splitlines() if re.match(r"^\s*(?:[-*•]|\d+[.)])\s+\S", line)]
        need = int(rule.get("min", 3))
        return len(lines) >= need, f"{len(lines)} bullet/numbered line(s), need {need}"
    if kind == "timed_beats":
        colon = r"(?<![\d:])(\d{1,2}):(\d{2})\s*[\-–—]\s*(\d{1,2}):(\d{2})(?![\d:])"
        seconds = r"(?<![\d])(\d{1,3})\s*[\-–—]\s*(\d{1,3})\s*(?:s\b|sec\b|secs\b|seconds?\b)"
        raw = []
        for m in re.finditer(colon + "|" + seconds, text, re.I):
            if m.group(1) is not None:
                start = int(m.group(1)) * 60 + int(m.group(2))
                end = int(m.group(3)) * 60 + int(m.group(4))
            else:
                start, end = int(m.group(5)), int(m.group(6))
            raw.append((m, start, end))
        need = int(rule.get("min", 4))
        min_seconds = int(rule.get("min_seconds", 25))
        primary = []
        for item in raw:
            if not primary:
                primary.append(item)
                continue
            _, start, end = item
            _, last_start, last_end = primary[-1]
            if start < last_start:
                # Production notes often repeat the beat list after the script.
                break
            if start < last_end - 1:
                if last_end >= min_seconds:
                    break
                continue
            primary.append(item)
        if len(primary) < need:
            return False, f"{len(primary)} timed beat(s), need {need}"
        starts = [item[1] for item in primary]
        ends = [item[2] for item in primary]
        if starts[0] > 0:
            return False, f"first beat starts at {starts[0]}s"
        for i in range(len(primary)):
            if ends[i] <= starts[i]:
                return False, f"beat {i+1} has non-positive duration"
        last_end = ends[-1]
        max_seconds = int(rule.get("max_seconds", 30))
        if last_end > max_seconds:
            return False, f"last beat ends at {last_end}s (max {max_seconds}s)"
        if last_end < min_seconds:
            return False, f"last beat ends at {last_end}s (min {min_seconds}s)"
        required = rule.get("segment_patterns") or {}
        boundaries = [item[0].start() for item in primary] + [len(text)]
        for i in range(len(primary)):
            segment = text[boundaries[i] : boundaries[i + 1]]
            for key, pattern in required.items():
                if not re.search(pattern, segment, re.I | re.S):
                    return False, f"beat {i+1} missing {key}"
        return True, f"{len(primary)} timed beats through {last_end}s"
    if kind == "segment_words":
        pattern = rule["split_pattern"]
        match = re.search(pattern, text, re.I | re.M) if pattern else None
        if rule.get("must_split", True) and not match:
            return False, f"missing split marker {pattern!r}"
        segment = text[: match.start()] if match else text
        n = len(segment.split())
        lo, hi = int(rule.get("min", 0)), int(rule.get("max", 10**9))
        return lo <= n <= hi, f"{n} words before split (want {lo}–{hi})"
    if kind == "placeholders":
        patterns = rule.get("patterns") or []
        missing = []
        for i, entry in enumerate(patterns, 1):
            if isinstance(entry, dict):
                label = entry.get("label", f"placeholder {i}")
                pattern = entry.get("pattern", "")
            else:
                label, pattern = f"placeholder {i}", entry
            if not re.search(pattern, text, re.I | re.M):
                missing.append(label)
        return not missing, ("missing " + ", ".join(missing)) if missing else "all placeholders present"
    if kind == "equals_no_duplicate":
        return text.strip() != str(rule.get("other", "\0")).strip(), "distinct from sibling draft"
    raise ValueError(f"unknown rule kind {kind!r}")


def evaluate_draft(text: str, rules: list[dict], meta_rules: list[dict]) -> dict:
    checks = []
    for rule in list(meta_rules) + list(rules):
        passed, detail = check_rule(text, rule)
        checks.append(
            {
                "id": rule.get("id", rule.get("kind")),
                "label": rule.get("label", rule.get("id", rule.get("kind"))),
                "passed": passed,
                "detail": detail,
                "severity": rule.get("severity", "error"),
            }
        )
    passed = sum(1 for c in checks if c["passed"])
    total = len(checks)
    return {
        "words": len(text.split()),
        "checks": checks,
        "passed": passed,
        "total": total,
        "pass_rate": round(100.0 * passed / total, 1) if total else 0.0,
    }
