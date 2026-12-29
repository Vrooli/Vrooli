"""Offline necessary bounds for overlap alerts. Never fit a serving cutoff here."""
from bisect import bisect_right
from math import ceil
from audio_overlap import alerts, endpoints


def feasibility(labels, scores, *, window, stride, grace, required, recall=.75, hold=0, hold_until=None):
    """Upper bound hits compatible with zero false alerts on these controls.

    Each positive needs a qualifying run above the strongest negative
    run. For an inclusive interval of hold times, give positives the
    shortest duration and negatives the longest. Any real setting is at
    least as restrictive. Rearming and early events can only lower hits.
    Counts in required come from the frozen case inventory, independently of
    predictions. All times including grace are in samples.
    """
    if hold_until is None:
        hold_until = hold
    if type(hold) is not int or type(hold_until) is not int or not 0 <= hold <= hold_until:
        raise ValueError("invalid hold interval")
    if (type(grace) is not int or grace < 0 or type(recall) not in (float, int)
            or not 0 < recall <= 1 or not required
            or any(type(n) is not int or n < 1 for n in required.values())):
        raise ValueError("invalid overlap requirements")
    if labels.keys() != scores.keys():
        raise ValueError("case inventory mismatch")
    peaks = {name: [] for name in required}
    negative = []
    for key, (group, length, onset, end) in labels.items():
        times = list(endpoints(length, window, stride))
        row = list(scores[key])
        # Use the exact same coverage and probability checks as live-clock replay.
        alerts(row, length=length, window=window, stride=stride, hold=hold)
        if not times:
            raise ValueError("unscorable recording")
        # The shortest qualifying suffix maximizes its minimum score. Use
        # actual elapsed samples, including the irregular final release step.
        duration = hold_until if group is None else hold
        possible_runs = []
        for i, t in enumerate(times):
            start = bisect_right(times, t - duration, 0, i + 1) - 1
            if start >= 0:
                possible_runs.append((t, min(row[start:i + 1])))
        if group is None:
            if onset is not None or end is not None:
                raise ValueError("unexpected negative interval")
            negative.append(max((v for _, v in possible_runs), default=-1))
        else:
            if (group not in peaks or type(onset) is not int or type(end) is not int
                    or not 0 <= onset < end <= length):
                raise ValueError("invalid overlap interval")
            peaks[group].append(max((v for t, v in possible_runs
                                     if onset < t <= end + grace), default=-1))
    if len(negative) != required.get(None):
        raise ValueError("missing negative controls")
    floor = max(negative)
    result = {}
    for group, values in peaks.items():
        if group is None:
            continue
        if len(values) != required[group]:
            raise ValueError("missing positive recordings")
        needed = ceil(recall * len(values))
        possible = sum(v > floor for v in values)
        # If a required hit has no eligible window, no threshold can reach it.
        ceiling = sorted(values, reverse=True)[needed - 1]
        result[group] = dict(required_hits=needed, max_hits=possible,
                             min_false_recordings=sum(v >= ceiling for v in negative) if ceiling >= 0 else None)
    if not result:
        raise ValueError("missing positive strata")
    return dict(impossible=any(r["max_hits"] < r["required_hits"] for r in result.values()),
                groups=result)
