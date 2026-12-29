"""Offline causal probes with isolated simulator stems. Never a serving transform."""
import numpy as np
from audio_scene import RATE


def _capture(signal, start, end, pad, fade):
    if (any(type(n) is not int for n in (start, end, pad, fade))
            or not 0 <= start < end or pad < 0 or fade <= 0):
        raise ValueError("invalid interval, padding or fade")
    x = np.asarray(signal)
    if (x.ndim != 1 or end > x.size or x.dtype.kind not in "iuf"
            or not np.isfinite(x).all() or not x.any()
            or x.min() < -32768 or x.max() > 32767):
        raise ValueError("expected non-silent PCM16 signal covering the interval")
    return x.astype(float)


def displaced_interval(signal, start, end, *, pad=RATE * 120 // 1000, fade=RATE // 100,
                       step=RATE // 100):
    """Find a disjoint control of equal width with closest unpadded energy.

    Search a fixed sample grid. Both windows must fit with complete fades.
    Return the earliest equally good start, or None if no control fits.
    """
    x = _capture(signal, start, end, pad, fade)
    if type(step) is not int or step <= 0:
        raise ValueError("expected a positive sample step")
    margin = pad + fade
    if start < margin or end + margin > len(x):
        return None
    width = end - start
    starts = np.arange(margin, len(x) - margin - width + 1, step)
    starts = starts[(starts + width + 2 * margin <= start) | (starts >= end + 2 * margin)]
    if not len(starts):
        return None
    energy = np.r_[0, np.cumsum(x * x)]
    target = energy[end] - energy[start]
    candidates = energy[starts + width] - energy[starts]
    return int(starts[np.argmin(abs(candidates - target))])


def swap_interval(isolated, estimate, start, end, *, pad=RATE * 120 // 1000, fade=RATE // 100):
    """Swap a received-sample interval in both directions with matched controls.

    Start and end are full-weight anchors. A fade starts at the outer
    edge of each padded anchor. Return signed PCM controls, complementary interventions, and mean replacement
    weight. Compare each intervention to its returned control. Normalizing the
    entire channel can by itself change a decoder decision.
    """
    x = _capture(isolated, start, end, pad, fade)
    y = _capture(estimate, start, end, pad, fade)
    if x.shape != y.shape:
        raise ValueError("expected aligned channels")
    # Match polarity and whole-turn RMS before a common headroom adjustment.
    y *= np.sqrt(np.mean(x*x) / np.mean(y*y)) * (-1 if np.mean(x*y) < 0 else 1)
    scale = min(1, 32000 / max(abs(x).max(), abs(y).max()))
    x *= scale
    y *= scale
    t = np.arange(len(x))
    mask = np.clip(np.minimum(t-start+pad+fade, end+pad+fade-t) / fade, 0, 1)
    if mask.min() != 0:
        raise ValueError("intervention must leave control samples untouched")
    signals = dict(isolated=x, channel=y, restore=y*(1-mask)+x*mask, damage=x*(1-mask)+y*mask)
    return {k: np.rint(v).astype("<i2") for k, v in signals.items()}, float(mask.mean())
