"""Offline paired replay of pinned speaker requests. Never grants serving authority."""
import argparse
import hashlib
import json
from collections import Counter
from pathlib import Path
import re

from audio_conflict import judge, rival_span_words, tokens
from audio_selection import select
from audio_slots import changes, values


def _id(value):
    if not isinstance(value, str) or not value.strip():
        raise ValueError("missing identifier")
    return value


def _pin(value):
    if not re.fullmatch("[0-9a-f]{64}", _id(value)):
        raise ValueError("expected a SHA-256 digest")
    return value


def _outcome(case, record, thresholds, aliases):
    channels = record["channels"]
    if not isinstance(channels, list) or len(channels) != case["channels"][record["arm"]]:
        raise ValueError("incomplete channel evidence")
    for i, part in enumerate(channels):
        if type(part["index"]) is not int or part["index"] != i or not isinstance(part["text"], str):
            raise ValueError("unordered channel or missing text")
        if _pin(part["decoded_sha256"]) != _pin(part["verified_sha256"]):
            raise ValueError("speaker and decoder signals differ")
    decision = select([p["selection"] for p in channels], channels, case["voice"], **thresholds)
    raw = channels[decision.channel]["text"]
    output = raw if decision.allowed else ""
    ref, other = case["reference"], case["other"]
    released = bool(output.strip())
    flags = set()
    if ref is None:
        # Even punctuation would change the field on an absent-speaker request.
        if released:
            flags.add("absent_release")
    else:
        verdict = judge(ref, other, output)
        flags.update(k for k, hit in verdict.items() if hit and k not in ("exact", "withheld"))
        if rival_span_words(ref, other, output):
            flags.add("rival_span")
        if aliases and any(changes(ref, output, aliases, ordered=True).values()):
            flags.add("slot_change")
    return dict(reason=decision.reason, channel=decision.channel, released=released,
                raw_exact=ref is not None and tokens(ref) == tokens(raw),
                exact=ref is not None and tokens(ref) == tokens(output), flags=sorted(flags))


def _paired(plan, records, prepare, outcome):
    arms = plan["arms"]
    if set(arms) != {"baseline", "candidate"} or len({_pin(v) for v in arms.values()}) != 2:
        raise ValueError("expected two distinct route pins")
    cases, pairs, requested = {}, {}, set()
    for case in plan["cases"]:
        key = _id(case["id"])
        _id(case["group"])
        _pin(case["enrollment_sha256"])
        query = (_pin(case["mix_sha256"]), _id(case["voice"]))
        if key in cases or query in requested:
            raise ValueError("duplicate request")
        requested.add(query)
        cases[key] = prepare(case)
    if not cases:
        raise ValueError("empty cohort")
    for record in records:
        key, arm = record["id"], record["arm"]
        if key not in cases or arm not in arms or (key, arm) in pairs:
            raise ValueError("unexpected or duplicate result")
        case = cases[key]
        if (record["voice"] != case["voice"] or record["mix_sha256"] != case["mix_sha256"]
                or record["enrollment_sha256"] != case["enrollment_sha256"]
                or record["route_sha256"] != arms[arm]):
            raise ValueError("mismatched result identity")
        pairs[key, arm] = outcome(case, record)
    if len(pairs) != 2 * len(cases):
        raise ValueError("missing paired request")
    return cases, pairs


def compare(plan, records, *, require_annotations=False):
    """Reject incomplete pairs. Keep improvements and losses separate per cohort."""
    if plan["schema"] != "model-forge.speaker-replay/v1":
        raise ValueError("unsupported schema")
    arms = plan["arms"]
    aliases = plan.get("aliases")
    if require_annotations and not aliases:
        raise ValueError("missing annotation inventory")
    if aliases is not None:
        if not isinstance(aliases, dict) or any(
                not isinstance(forms, list) or any(not isinstance(s, str) for s in forms)
                for forms in aliases.values()):
            raise ValueError("expected lists of text aliases")
        values("", aliases)

    def prepare(case):
        counts = case["channels"]
        if type(counts) is int:
            counts = dict.fromkeys(arms, counts)
        if (not isinstance(counts, dict) or counts.keys() != arms.keys()
                or any(type(n) is not int or n < 1 for n in counts.values())):
            raise ValueError("invalid channel count")
        for field in ("reference", "other"):
            if case[field] is not None and not tokens(_id(case[field])):
                raise ValueError("empty label")
        if require_annotations and case["reference"] and not values(case["reference"], aliases):
            raise ValueError(f"unannotated reference for {case['id']}")
        return dict(case, channels=counts)

    cases, pairs = _paired(plan, records, prepare,
                           lambda case, row: _outcome(case, row, plan["thresholds"], aliases))
    groups, details = {}, []
    for key, case in cases.items():
        kind = "absent" if case["reference"] is None else "overlap" if case["other"] else "clean"
        group = groups.setdefault(case["group"], {})
        totals = group.setdefault(kind, Counter())
        totals["requests"] += 1
        before, after = pairs[key, "baseline"], pairs[key, "candidate"]
        if aliases:
            totals["newly_flagged"] += bool(after["flags"]) and not before["flags"]
            totals["cleared_flags"] += bool(before["flags"]) and not after["flags"]
        for arm in arms:
            result = pairs[key, arm]
            for field in ("raw_exact", "released", "exact"):
                totals[arm + "_" + field] += int(result[field])
            totals[arm + "_flagged"] += bool(result["flags"])
            totals[arm + "_" + result["reason"]] += 1
        totals["wins"] += after["exact"] and not before["exact"]
        totals["losses"] += before["exact"] and not after["exact"]
        totals["dropped"] += before["released"] and not after["released"]
        details.append(dict(id=key, group=case["group"], kind=kind, baseline=before, candidate=after))
    for group in groups.values():
        if set(group) != {"absent", "clean", "overlap"}:
            raise ValueError("each group requires clean, overlapping and absent requests")
        failures = []
        if any(c["candidate_flagged"] for c in group.values()):
            failures.append("flagged_release")
        if group["clean"]["dropped"] or group["clean"]["losses"]:
            failures.append("clean_regression")
        if group["overlap"]["wins"] <= group["overlap"]["losses"]:
            failures.append("no_overlap_gain")
        group["rejections"] = failures
    return dict(scope="offline_diagnostic", arms=arms, groups=groups, cases=details)


def compare_edits(plan, records, *, audit=False):
    """Score final proposed replacements, preserving spelling, case and punctuation."""
    if plan["schema"] != "model-forge.edit-replay/v1":
        raise ValueError("unsupported schema")

    def prepare(case):
        _pin(case["selection_sha256"])
        for field in ("reference", "other"):
            if case[field] is not None:
                _id(case[field])
        return case

    def outcome(case, row):
        if row["selection_sha256"] != case["selection_sha256"]:
            raise ValueError("mismatched selection")
        text = row["replacement"]
        if text is None:
            return "held", None
        _id(text)
        if case["reference"] is None:
            return "unsolicited", text
        if text == case["reference"]:
            return "exact", text
        return ("competitor" if text == case["other"] else "wrong"), text

    cases, pairs = _paired(plan, records, prepare, outcome)
    groups, details = {}, []
    errors = {"wrong", "competitor", "unsolicited"}
    for index, (key, case) in enumerate(cases.items()):
        group = groups.setdefault(case["group"], {})
        control = case["reference"] is None
        if audit:
            for field, count in (("requests", not control), ("controls", control)):
                group[field] = group.get(field, 0) + int(count)
        before, after = (pairs[key, arm] for arm in ("baseline", "candidate"))
        for arm in plan["arms"]:
            counts = group.setdefault(arm, Counter())
            label = pairs[key, arm][0]
            counts[label] += 1
            if audit:
                counts["held_requests"] += int(not control and label == "held")
                counts["held_controls"] += int(control and label == "held")
        if audit:
            # Index into the pinned plan without exposing identifiers or utterances.
            details.append(dict(index=index, group=case["group"], control=control,
                                baseline=before[0], candidate=after[0], changed=before != after))
        for field, changed in (
            ("wins", after[0] == "exact" and before[0] != "exact"),
            ("losses", before[0] == "exact" and after[0] != "exact"),
            ("new_wrong", after[0] in errors and before != after),
            ("removed_wrong", before[0] in errors and before != after),
        ):
            group[field] = group.get(field, 0) + int(changed)
    for group in groups.values():
        failures = group["rejections"] = []
        if group["new_wrong"] > group["removed_wrong"]:
            failures.append("more_errors")
        if audit and group["losses"]:
            failures.append("lost_exact")
        if (not audit or group["requests"]) and group["wins"] <= group["losses"]:
            failures.append("no_exact_gain")
        if any(group["candidate"][kind] for kind in errors):
            failures.append("incorrect_proposal")
    report = dict(scope="offline_edit_diagnostic", arms=plan["arms"], groups=groups)
    if audit:
        failures = []
        if not any(group["requests"] for group in groups.values()):
            failures.append("no_requested_edits")
        if any(group["rejections"] for group in groups.values()):
            failures.append("group_rejected")
        report.update(cases=details, rejections=failures)
    return report


def _unique(items):
    result = dict(items)
    if len(result) != len(items):
        raise ValueError("duplicate JSON field")
    return result


def _load(data):
    return json.loads(data, object_pairs_hook=_unique)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("results", type=Path)
    parser.add_argument("--require-annotations", action="store_true",
                        help="Require at least one annotated value per positive reference")
    parser.add_argument("--check-edits", action="store_true",
                        help="Audit paired edits and exit 1 for a rejected comparison")
    parser.add_argument("--check-writing", action="store_true",
                        help="Check writing-stage field observations against the case plan")
    args = parser.parse_args()
    try:
        data = args.plan.read_bytes()
        digest = hashlib.sha256()
        def rows(stream):
            for line in stream:
                digest.update(line)
                yield _load(line)

        with args.results.open("rb") as stream:
            plan = _load(data)
            if args.check_writing:
                if args.check_edits or args.require_annotations:
                    parser.error("writing checks require a separate replay")
                from audio_writing import writing_report
                report = writing_report(plan, rows(stream))
            elif plan["schema"] == "model-forge.edit-replay/v1":
                if args.require_annotations:
                    parser.error("slot annotations apply only to speaker replay")
                report = compare_edits(plan, rows(stream), audit=args.check_edits)
            else:
                if args.check_edits:
                    parser.error("--check-edits requires model-forge.edit-replay/v1")
                report = compare(plan, rows(stream), require_annotations=args.require_annotations)
        report["records_sha256"] = digest.hexdigest()
        report["plan_sha256"] = hashlib.sha256(data).hexdigest()
    except (KeyError, TypeError, ValueError, OSError, AttributeError) as exc:
        parser.error(f"invalid replay evidence: {exc}")
    print(json.dumps(report, sort_keys=True, allow_nan=False, indent=2))
    if (args.check_edits or args.check_writing) and report["rejections"]:
        raise SystemExit(1)
