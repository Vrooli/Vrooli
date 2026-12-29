"""Audio-clock replay of trailing-window overlap scores, in samples."""
from math import isfinite


def endpoints(length, window, stride):
    """Only complete windows, including the final window on release."""
    if any(type(n) is not int for n in (length, window, stride)) or not (length >= 0 and 0 < stride <= window):
        raise ValueError("expected nonnegative length and a positive stride within the window")
    yield from range(window, length + 1, stride)
    if length >= window and (length - window) % stride:
        yield length


def alerts(scores, *, length, window, stride, hold, threshold=.5):
    """Emit once per uninterrupted run after enough observed audio time."""
    if type(hold) is not int or hold < 0:
        raise ValueError("expected nonnegative hold time in samples")
    def probability(x):
        if type(x) not in (float, int) or not isfinite(x) or not 0 <= x <= 1:
            raise ValueError("expected probability")
        return x

    probability(threshold)
    start = None
    emitted = False
    events = []
    for t, value in zip(endpoints(length, window, stride), scores, strict=True):
        if probability(value) < threshold:
            start, emitted = None, False
            continue
        if start is None:
            start = t
        if not emitted and t - start >= hold:
            events.append(t)
            emitted = True
    return events
