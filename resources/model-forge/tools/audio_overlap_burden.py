"""Measure how long an overlap alert stays active on the recorded audio clock."""
from audio_overlap import alerts, endpoints


def burden(scores, *, length, window, stride, hold, threshold=.5):
    """Count rising edges and active samples, excluding initial window warmup.

    Each alert lasts until the first subthreshold observation or release.
    An alert exactly at release still counts as an event with zero duration.
    Keep zero observed time distinct from evidence of no alerts.
    """
    values = tuple(scores)
    starts = set(alerts(values, length=length, window=window, stride=stride,
                        hold=hold, threshold=threshold))
    start = None
    durations = []
    for t, score in zip(endpoints(length, window, stride), values, strict=True):
        if t in starts:
            start = t
        if start is not None and score < threshold:
            durations.append(t - start)
            start = None
    if start is not None:
        durations.append(length - start)
    return dict(events=len(starts), observed_samples=max(0, length - window),
                active_samples=sum(durations), longest_samples=max(durations, default=0))
