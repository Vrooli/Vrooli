"""Synchronous two-receiver extension to the offline audio scene renderer."""
import numpy as np

import audio_scene as scene


def render_pair(spec, root, offset_m):
    """Return int32 stems in PCM16 units with headroom. Preserve the reference microphone and source gains on a rigid translating pair.

    The second receiver has independent white sensor noise with the same gain.
    A rigid mount shares the contact resonance. Wind follows the local
    relative airflow with spacing-dependent transit and coherence.
    """
    if "background" in spec:
        raise ValueError("unsupported array receiver noise")
    offset = np.asarray(offset_m, dtype=float)
    if offset.shape != (3,) or not np.isfinite(offset).all() or not np.any(offset):
        raise ValueError("expected a finite nonzero microphone offset")
    return _comparison(spec, root, offset, None)


def _direction(forward):
    if not isinstance(forward, (list, tuple)) or len(forward) != 3 or any(
            type(v) not in (int, float) for v in forward):
        raise ValueError("expected three numeric forward components")
    axis = np.asarray(forward, dtype=float)
    length = np.linalg.norm(axis)
    if not np.isfinite(length) or length == 0:
        raise ValueError("expected finite nonzero forward direction")
    return axis / length


def render_cardioid(spec, root, forward, *, turn=None):
    """Compare an omni with a co-located cardioid, optionally rotating on the receiver clock."""
    return _comparison(spec, root, np.zeros(3), _direction(forward), turn)


def _rotate(forward, turn, frames):
    if not isinstance(turn, dict) or turn.keys() != {"axis", "radians", "start_sample", "end_sample"}:
        raise ValueError("expected rotation axis, angle and sample interval")
    start, end, angle = turn["start_sample"], turn["end_sample"], turn["radians"]
    if type(start) is not int or type(end) is not int or not 0 <= start < end < frames:
        raise ValueError("expected turn interval within receiver samples")
    if type(angle) not in (int, float) or not 0 < abs(angle) <= 2 * np.pi:
        raise ValueError("expected a nonzero turn of at most one revolution")
    axis = _direction(turn["axis"])
    # Rodrigues rotation about a room-fixed axis. Hold pose outside the turn.
    theta = np.clip((np.arange(frames) - start) / (end - start), 0, 1)[:, None] * angle
    parallel = axis * (axis @ forward)
    return parallel + (forward - parallel) * np.cos(theta) + np.cross(axis, forward) * np.sin(theta)


def _comparison(spec, root, offset, axis, turn=None):
    primary, report = scene.render(spec, root)
    room = np.asarray(spec["room_m"], dtype=float)
    mic = tuple(scene.point(p + offset, room) for p in spec["mic_m"])
    frames = report["frames"]
    geometry = dict(cardioid_axis=axis.tolist()) if axis is not None else dict(offset_m=offset.tolist())
    if turn is not None:
        axis = _rotate(axis, turn, frames)
        geometry["turn"] = dict(turn, axis=_direction(turn["axis"]).tolist())
    motion = None
    if "gait" in spec:
        target = scene.point(spec["target"]["position_m"], room)
        motion = scene.gait_motion(spec["gait"], room, mic, target, frames)
    gains = report["metrics"]
    secondary, paths = {}, {}
    for name in primary:
        if name == "mix":
            continue
        if name == "impact" or (axis is not None and name not in ("target", "interferer")):
            # These stems already live on the receiver clock.
            secondary[name] = primary[name].astype(float)
            continue
        if name == "wind":
            geometry["wind"] = {}
            signal = scene.wind_pressure(spec, motion, frames, geometry["wind"], offset)
        elif name == "noise":
            signal = np.random.default_rng([spec["seed"], 1]).normal(size=frames)
        else:
            source = spec[name]
            dry = scene.source_signal(spec, name, root)
            signal, paths[name] = scene.propagate(
                dry, scene.point(source["position_m"], room), mic, room,
                float(spec["reflection"]), frames, motion, name == "target", axis=axis)
        gain = 1 if name == "target" else gains[name + "_gain"]
        secondary[name] = np.rint(signal * gain * (32768 * gains["capture_gain"]))
    secondary["mix"] = sum(secondary.values())
    if any(not np.all((x >= -2147483648) & (x <= 2147483647)) for x in secondary.values()):
        raise ValueError("secondary receiver exceeds int32 headroom")
    return primary, {k: x.astype(np.int32) for k, x in secondary.items()}, dict(
        reference=report, paths=paths, **geometry)


def _dependent_receivers(x):
    peaks = np.max(np.abs(x), axis=1)
    if not peaks.all():
        return bool(peaks.any())
    # Compare waveforms after scaling each by its own peak. This detects
    # dual mono even with inverted polarity without rejecting quiet channels.
    left, right = x / peaks[:, None]
    anchor = np.argmax(np.abs(left))
    if left[anchor] * right[anchor] < 0:
        right = -right
    # Capture may already have been widened from single precision.
    return np.max(np.abs(left - right)) <= 2 * np.finfo(np.float32).eps


def _receiver_pair(samples, window):
    x = np.asarray(samples, dtype=float)
    if (type(window) is not int or window < 4 or window % 4):
        raise ValueError("expected a window divisible by four")
    if x.ndim != 2 or x.shape[0] != 2 or x.shape[1] < window or not np.isfinite(x).all():
        raise ValueError("expected two finite channels with at least one full window")
    if _dependent_receivers(x):
        raise ValueError("expected two independent receiver signals")
    return x


def cancel_off_axis(samples, *, window=1024):
    """Offline broadside sum/difference beamformer for a synchronized pair.

    Assumes the desired direct path is aligned in time and gain. An off-axis
    target can itself be suppressed. The full recording determines each
    frequency's cancellation weight. No identity or release decision.
    """
    from scipy import signal

    x = _receiver_pair(samples, window)
    params = dict(nperseg=window, noverlap=window * 3 // 4)
    left, right = signal.stft(x, **params)[2]
    center = (left + right) / 2
    side = (left - right) / 2
    # Regularize the least-squares fit when the difference channel is weak.
    power = (abs(side)**2 + .02 * abs(center)**2).sum(axis=1)
    weight = (center * side.conj()).sum(axis=1) / (power + 1e-12)
    cleaned = center - weight[:, None] * side
    return signal.istft(cleaned, **params)[1][:x.shape[1]]


def separate_pair(samples, *, window=1024, iterations=15, speech_weighting=False):
    """Blind offline AuxIVA with projection back onto receiver zero.

    The two outputs have no guaranteed speaker order. Neither is authorized
    for release. Input is synchronized float audio shaped (2, frames).
    With speech_weighting, only 300–4000 Hz drives the frame norms at
    16 kHz. All bins still participate in separation and projection.
    Silence yields silence. A dead receiver or a gain-scaled copy of the
    other receiver raises ValueError before any separation is attempted.
    """
    from scipy import signal

    if type(iterations) is not int or iterations < 1:
        raise ValueError("expected a positive iteration count")
    if type(speech_weighting) is not bool:
        raise ValueError("expected a boolean speech weighting option")
    x = _receiver_pair(samples, window)
    band = slice(None)
    if speech_weighting:
        frequencies = np.fft.rfftfreq(window, 1 / scene.RATE)
        band = slice(frequencies.searchsorted(300), frequencies.searchsorted(4000, side="right"))
    if not x.any():
        return np.zeros_like(x)
    params = dict(nperseg=window, noverlap=window * 3 // 4)
    spectrum = signal.stft(x, **params)[2].transpose(1, 0, 2)
    bins, channels, frames = spectrum.shape
    identity = np.eye(channels)
    weights = np.tile(identity.astype(complex), (bins, 1, 1))
    adjoint = spectrum.conj().transpose(0, 2, 1)
    for _ in range(iterations):
        norms = np.maximum(np.linalg.norm((weights @ spectrum)[band], axis=0), 1e-8)
        for j in range(channels):
            covariance = (spectrum / norms[j]) @ adjoint / frames + identity * 1e-10
            axis = np.broadcast_to(identity[:, j, None], (bins, channels, 1))
            column = np.linalg.solve(weights @ covariance, axis)
            row = column.conj().transpose(0, 2, 1)
            weights[:, j:j+1] = row / np.sqrt((row @ covariance @ column).real)
    projected = (weights @ spectrum) * np.linalg.inv(weights)[:, 0, :, None]
    return signal.istft(projected.transpose(1, 0, 2), **params)[1][:, :x.shape[1]]


def near_center_lag(samples):
    """Estimate second-channel delay correction in samples for a 6 cm pair.

    Offline 16 kHz diagnostic. Assumes a static desired source within 30
    degrees of broadside and a competitor outside that sector. A peak
    indicates neither target presence nor identity.
    """
    from scipy import signal

    x = _receiver_pair(samples, 1024)
    # 1–2.72 kHz, below spatial aliasing at this spacing.
    bins = np.arange(64, 175)
    left, right = signal.stft(x, nperseg=1024, noverlap=768)[2][:, bins]
    cross = right * left.conj()
    delays = np.angle(cross) * 1024 / (2 * np.pi * bins[:, None])
    edges = np.linspace(-1.8, 1.8, 145)
    counts, _ = np.histogram(delays, edges, weights=abs(cross)**.5)
    # Smooth by 0.1 sample and search only the central +/-1.4 samples.
    kernel = np.exp(-.5 * (np.arange(-15, 16) / 4)**2)
    sector = np.convolve(counts, kernel, 'same')[16:-16]
    if not sector.any():
        return None
    index = 16 + sector.argmax()
    return float((edges[index] + edges[index + 1]) / 2)
