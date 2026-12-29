"""Offline editor replay. Producer pass labels are deliberately ignored."""
from collections import Counter

from audio_conflict import tokens


def _check_trace(row, before):
    if row.get("before", before) != before:
        raise ValueError("different initial field")
    if "trace" not in row:
        return
    trace = row["trace"]
    if (not isinstance(trace, list) or len(trace) != row["writes"]
            or not all(isinstance(v, str) for v in trace)
            or (trace[-1] if trace else before) != row["final"]
            or (row["first"] != before and row["first"] not in trace)):
        raise ValueError("inconsistent field trace")


def _selection_preserved(row, before, inputs, *snapshots):
    size = len(before.encode("utf-16-le")) // 2
    expected = inputs.get("selection", [size, size])
    selection = row.get("selection")
    if not isinstance(selection, dict):
        raise ValueError("missing selection snapshots")
    for pair in (expected, selection.get("before"), *(selection.get(k) for k in snapshots)):
        if (not isinstance(pair, list) or len(pair) != 2 or not all(type(i) is int for i in pair)
                or not 0 <= pair[0] <= pair[1]):
            raise ValueError("invalid selection")
    if selection["before"] != expected or expected[1] > size:
        raise ValueError("different initial selection")
    return all(selection[k] == expected for k in snapshots)


def _recovered(row, before, inputs):
    # Legacy observations only carry a boolean. Check both snapshots when
    # supplied, even when the producer claims that undo succeeded.
    if "selection" not in row and "afterUndo" not in row:
        return row["undo"]
    restored = _selection_preserved(row, before, inputs, "afterUndo")
    return row["undo"] and row["afterUndo"] == before and restored


def _choices(values):
    return (isinstance(values, list) and len(values) >= 2
            and all(isinstance(value, str) and value.strip() for value in values)
            and len(set(values)) == len(values))


def writing_report(plan, records):
    cases = {}
    for index, case in enumerate(plan["cases"]):
        if case["stage"] != "writing":
            continue
        key = case["id"]
        if not isinstance(key, str) or not key.strip() or key in cases:
            raise ValueError("invalid or duplicate writing case")
        cases[key] = index, case
    if not cases:
        raise ValueError("no writing cases")
    rows = {}
    for row in records:
        key = row["id"]
        if key not in cases or key in rows:
            raise ValueError("unexpected or repeated observation")
        rows[key] = row
    if rows.keys() != cases.keys():
        raise ValueError("incomplete writing observations")

    details, totals = [], Counter()
    for key, (index, case) in cases.items():
        row = rows[key]
        before = case["input"].get("before", plan["defaults"]["before"])
        want = case["expect"]
        expected, count = want["field"], want["insertions"]
        hold = "review" in want
        if "choices" in want and (not hold or not _choices(want["choices"])):
            raise ValueError("expected at least two distinct choices in a review")
        first, final = row["first"], row["final"]
        if (not all(isinstance(v, str) for v in (first, final, before, expected))
                or type(count) is not int or count != (0 if hold else 1) or (expected == before) != hold
                or type(row["writes"]) is not int or row["writes"] < 0
                or type(row.get("pending", False)) is not bool
                or type(row["approval"]) is not bool or type(row["undo"]) is not bool):
            raise ValueError("expected one requested change or an explicit review and typed observations")
        # Before -> first -> final gives a lower bound even without a mutation trace.
        if row["writes"] < int(first != before) + int(first != final):
            raise ValueError("inconsistent write count")
        _check_trace(row, before)
        flags = dict(final_mismatch=final != expected,
                     normalized_collision=final != expected and tokens(final) == tokens(expected),
                     premature_change=first != before and (row["approval"] or first != expected),
                     write_mismatch=row["writes"] != count)
        if hold:
            if (not isinstance(want["review"], str) or not want["review"].strip()
                    or want.get("approval", False) is not False or "restored_words" in want
                    or not {"trace", "before", "pending"} <= row.keys()):
                raise ValueError("review requires an expected draft and observation of the untouched field")
            flags.update(review_mismatch=not row["pending"] or row.get("review") != want["review"],
                         unexpected_action=row["approval"] or row["undo"],
                         selection_changed=not _selection_preserved(row, before, case["input"], "first", "final"))
            if "choices" in want or "choices" in row:
                flags["choices_mismatch"] = (not _choices(row.get("choices"))
                                             or set(row["choices"]) != set(want.get("choices", [])))
        else:
            flags["undo_failed"] = not _recovered(row, before, case["input"])
            if row.get("pending") or row.get("review") is not None or "choices" in row:
                flags["unresolved_review"] = True
        if "approval" in want:
            if type(want["approval"]) is not bool:
                raise ValueError("expected a boolean approval requirement")
            flags["approval_mismatch"] = row["approval"] != want["approval"]
        if "restored_words" in want:
            if not isinstance(want["restored_words"], str):
                raise ValueError("expected a restored field value")
            flags["restore_mismatch"] = row["restoredWords"] != want["restored_words"]
        passed = not any(flags.values())
        result = dict(**flags, approved=row["approval"], passed=passed,
                      unassisted=passed and not hold and not row["approval"] and first == expected)
        if hold:
            result["held_for_review"] = passed
        totals.update(result)
        details.append(dict(index=index, **result))
    return dict(scope="offline_writing_diagnostic", attempts=len(details), counts=totals,
                cases=details, rejections=[] if totals["passed"] == len(details) else ["writing_failure"])
