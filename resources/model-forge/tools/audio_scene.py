"""Offline first-order image-source renderer for pinned speech evaluation inputs."""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import math
import os
import tempfile
import wave
from pathlib import Path

import numpy as np
from scipy.ndimage import gaussian_filter1d
from scipy.signal import butter, istft, resample_poly, sosfilt, stft

RATE = 16000
SPEED = 343.0


def digest(data):
    return hashlib.sha256(data).hexdigest()


def read_source(entry, root):
    raw = (root / entry["path"]).read_bytes()
    if digest(raw) != entry["sha256"]:
        raise ValueError("source hash mismatch")
    with wave.open(io.BytesIO(raw)) as reader:
        rate = reader.getframerate()
        n = reader.getnframes()
        if (reader.getnchannels(), reader.getsampwidth()) != (1, 2) or not 8000 <= rate <= 96000 or not 0 < n <= 60 * rate:
            raise ValueError("expected mono PCM16 speech up to 60 seconds")
        samples = np.frombuffer(reader.readframes(n), dtype="<i2").astype(float) / 32768
    if samples.size != n or not np.any(samples):
        raise ValueError("truncated or silent source")
    if rate == RATE:
        return samples
    factor = math.gcd(rate, RATE)
    return resample_poly(samples, RATE // factor, rate // factor)


def noise_excitation(samples, seed):
    """Noise vocoder proxy for loss of periodic excitation, independent of gain."""
    # 32 ms Hann windows at 8 ms hops. Smooth across harmonics (125 Hz
    # standard deviation) while retaining broad, time-varying resonances.
    options = dict(fs=RATE, nperseg=512, noverlap=384)
    length = len(samples)
    padded = np.pad(samples, (0, max(0, 512 - length)))
    spectrum = stft(padded, **options)[2]
    power = gaussian_filter1d(abs(spectrum)**2, sigma=4, axis=0)
    rng = np.random.default_rng(seed)
    carrier = stft(rng.standard_normal(len(padded)), **options)[2]
    shaped = carrier * np.sqrt(power)
    output = istft(shaped, **options)[1][:length]
    # Broad high-frequency emphasis for aspiration before matching level.
    output = np.diff(output, prepend=0.) * .55 + .45 * output
    if not rms(output):
        raise ValueError("no excitation energy")
    return output * (rms(samples) / rms(output))


def source_signal(spec, name, root):
    """Prepare one dry source identically for every propagation path."""
    entry = spec[name]
    samples = read_source(entry, root)
    if "excitation" in entry:
        if entry["excitation"] != "noise-v1":
            raise ValueError("unsupported source excitation")
        stream = 2 if name == "target" else 3
        samples = noise_excitation(samples, np.random.SeedSequence(spec["seed"], spawn_key=(stream,)))
    offset = entry.get("start_sample", 0)
    return np.pad(samples, (offset, 0)) if offset else samples


def point(xyz, room):
    vector = np.asarray(xyz, dtype=float)
    if vector.shape != (3,) or not np.all((vector > 0) & (vector < room)):
        raise ValueError("position must be inside the room")
    return vector


def images(source, room, reflection):
    yield "direct", source, 1.0
    if reflection:
        for axis, name in enumerate("xyz"):
            for side, wall in enumerate((0, room[axis])):
                image = source.copy()
                image[axis] = 2 * wall - source[axis]
                yield name + str(side), image, reflection


def gait_motion(spec, room, mic, target, frames):
    """Vertical oscillation about a common linear translation on the scene clock."""
    fields = {"step_hz", "mouth_amplitude_m", "mic_amplitude_m", "mic_phase_rad"}
    if not isinstance(spec, dict) or spec.keys() != fields or any(
            type(x) not in (int, float) or not math.isfinite(x) for x in spec.values()):
        raise ValueError("invalid gait parameters")
    hz, phase = spec["step_hz"], spec["mic_phase_rad"]
    if not 0 < hz <= 6 or abs(phase) > math.tau:
        raise ValueError("invalid gait cadence or phase")
    travel = mic[1] - mic[0]
    speed = np.linalg.norm(travel) * RATE / (frames - 1)
    for start, amp in ((mic[0], spec["mic_amplitude_m"]), (target, spec["mouth_amplitude_m"])):
        if not 0 <= amp <= 0.5 or speed + math.tau * hz * amp > 12:
            raise ValueError("invalid gait amplitude or speed")
        for center in (start, start + travel):
            for sign in (-1, 1):
                point(center + [0, 0, sign * amp], room)
    return dict(omega=math.tau * hz / RATE, phase=phase, mouth=spec["mouth_amplitude_m"],
                receiver=spec["mic_amplitude_m"], step=travel / (frames - 1))


def moving_path(track, mic, image, wall, motion, follows, axis):
    """Solve c(t_r - t_e) = |mic(t_r) - image(t_e)| in bounded blocks."""
    step = motion["step"]
    omega = motion["omega"]
    amplitude = motion["mouth"] * (-1 if wall.startswith("z") else 1)
    velocity = step.copy()
    if wall != "direct":
        velocity["xyz".index(wall[0])] *= -1
    result = np.empty_like(track)
    cosine = np.empty_like(track) if axis is not None else None
    for offset in range(0, len(track), RATE):
        t = track[offset:offset + RATE]
        relative = mic[0] - image + t[:, None] * step
        relative[:, 2] += motion["receiver"] * np.sin(omega * t + motion["phase"])
        distance = np.linalg.norm(relative, axis=1)
        if follows:
            # Source motion is capped at 12 m/s, so each iteration contracts
            # delay error by at least a factor of 343/12.
            for _ in range(10):
                emitted = np.maximum(0, t - distance * (RATE / SPEED))
                delta = relative - emitted[:, None] * velocity
                delta[:, 2] -= amplitude * np.sin(omega * emitted)
                updated = np.linalg.norm(delta, axis=1)
                if np.max(np.abs(updated - distance)) < 1e-9:
                    distance = updated
                    break
                distance = updated
            else:
                raise ValueError("emission time did not converge")
        if distance.min() < 0.05:
            raise ValueError("microphone passes too close to a source")
        result[offset:offset + len(t)] = distance
        if axis is not None:
            # The arrival direction points back to the image at emission time.
            ray = delta if follows else relative
            projection = ray @ axis if axis.ndim == 1 else np.einsum(
                "ij,ij->i", ray, axis[offset:offset + len(t)])
            cosine[offset:offset + len(t)] = -projection / distance
    return result, cosine


def propagate(signal, source, mic, room, reflection, frames, motion=None, follows=False, axis=None):
    """Interpolate delay at receiver time for each acoustic path."""
    track = np.arange(frames, dtype=float)
    travel = mic[1] - mic[0]
    length = np.linalg.norm(travel)
    fraction = track / max(1, frames - 1)
    output = np.zeros(frames)
    paths = []
    for wall, position, gain in images(source, room, reflection):
        if motion is not None:
            distance, cosine = moving_path(track, mic, position, wall, motion, follows, axis)
        else:
            delta = mic[0] - position
            # Squared distance along the receiver segment, without a frames x 3 array.
            dot = np.dot(delta, travel)
            closest = np.clip(-dot / length**2, 0, 1) if length else 0
            if np.linalg.norm(delta + closest * travel) < 0.05:
                raise ValueError("microphone passes too close to a source")
            distance = np.sqrt(np.dot(delta, delta) + fraction * (2 * dot + fraction * length**2))
            if axis is not None:
                forward = axis.T
                cosine = -(delta @ forward + fraction * (travel @ forward)) / distance
        delay = distance * (RATE / SPEED)
        # Linear fractional-delay interpolation with silence outside the source.
        samples = np.interp(track - delay, np.arange(-1, len(signal) + 1),
                            np.pad(signal, 1), left=0, right=0)
        if axis is not None:
            response = (1 + np.clip(cosine, -1, 1)) / 2
            samples *= response
        output += samples * (gain / distance)
        paths.append(dict(path=wall, image_m=position.tolist(), reflection=gain,
                          delay_samples=[float(delay[0]), float(delay[-1])]))
        if axis is not None:
            paths[-1]["pressure_range"] = [float(response.min()), float(response.max())]
        if motion is not None:
            paths[-1].update(delay_range_samples=[float(delay.min()), float(delay.max())],
                             follows_receiver=follows)
    return output, paths


def wind_pressure(spec, motion, frames, metrics, offset=None):
    """Receiver pressure for validated scene parameters on a rigid pair."""
    wind = spec["wind"]["velocity_mps"]
    cutoff = spec["wind"]["cutoff_hz"]
    t = np.arange(frames)
    x, y, z = motion["step"] * RATE - wind
    z = z + RATE * motion["receiver"] * motion["omega"] * np.cos(
        motion["omega"] * t + motion["phase"])
    speed2 = x*x + y*y + z*z
    if speed2.max() < 1e-12:
        raise ValueError("no relative airflow")
    metrics["air_speed_mps"] = [float(np.sqrt(x)) for x in (speed2.min(), speed2.max())]
    # Separate seeded stream keeps the white-noise control independent.
    rng = np.random.default_rng(np.random.SeedSequence(spec["seed"], spawn_key=(1,)))
    sos = butter(2, cutoff, fs=RATE, output="sos")
    carrier = sosfilt(sos, rng.normal(size=frames))
    if offset is None:
        return speed2 * carrier

    # Locally frozen flow. The relative air velocity is the negative of
    # receiver velocity in the air frame. Project spacing onto that flow
    # for transit time. Model transverse coherence with one length scale,
    # the distance travelled in one filter time constant.
    speed = np.sqrt(np.maximum(speed2, 1e-12))
    along = -(x * offset[0] + y * offset[1] + z * offset[2]) / speed
    delay = RATE * along / speed
    transverse = np.maximum(0., offset @ offset - along**2)
    coherence = np.exp(-.5 * transverse * (math.tau * cutoff / speed)**2)
    source_time = t - delay
    # Outside the captured interval use independent turbulence, never wrap.
    coherence[(source_time < 0) | (source_time > frames - 1)] = 0.
    shared = np.interp(source_time, t, carrier)
    local = np.random.default_rng(np.random.SeedSequence(spec["seed"], spawn_key=(4,)))
    independent = sosfilt(sos, local.normal(size=frames))
    metrics["delay_samples"] = [float(delay.min()), float(delay.max())]
    metrics["mean_coherence"] = float(coherence.mean())
    return speed2 * (coherence * shared + np.sqrt(1 - coherence**2) * independent)


def receiver_noise(spec, motion, frames, metrics):
    """Contact and airflow proxies on the microphone clock, after room propagation."""
    stems = {}
    t = np.arange(frames)
    for key, fields in (("impact", {"frequency_hz", "decay_ms"}),
                        ("wind", {"velocity_mps", "cutoff_hz"})):
        if key not in spec:
            continue
        params = spec[key]
        if motion is None or not isinstance(params, dict) or params.keys() != fields | {"snr_db"}:
            raise ValueError(f"invalid {key} parameters or missing gait")
        if any(type(params[k]) not in (int, float) or not math.isfinite(params[k])
               for k in params if k != "velocity_mps"):
            raise ValueError(f"invalid {key} value")
        if key == "impact":
            hz, decay = params["frequency_hz"], params["decay_ms"] / 1000
            if not 20 <= hz <= 1000 or not .005 <= decay <= .5:
                raise ValueError("invalid contact resonance or decay")
            # One impulse per vertical minimum of the mouth trajectory.
            period = math.tau / motion["omega"]
            events = np.rint(np.arange(.75 * period, frames, period)).astype(int)
            events = events[events < frames]
            if not events.size:
                raise ValueError("no contact during scene")
            response = np.exp(-t / (RATE * decay)) * np.sin(t * math.tau * hz / RATE)
            signal = np.zeros(frames)
            for event in events:
                length = min(frames - event, math.ceil(16 * decay * RATE))
                signal[event:event + length] += response[:length]
            metrics["impact_samples"] = events.tolist()
        else:
            wind, cutoff = params["velocity_mps"], params["cutoff_hz"]
            if (not isinstance(wind, list) or len(wind) != 3 or
                    any(type(x) not in (int, float) or not math.isfinite(x) for x in wind) or
                    np.linalg.norm(wind) > 40 or not 20 <= cutoff <= 2000):
                raise ValueError("invalid wind vector or cutoff")
            signal = wind_pressure(spec, motion, frames, metrics)
        stems[key] = signal
    return stems


def active(samples):
    """20 ms target frames above -35 dB relative to peak frame RMS."""
    size = RATE // 50
    frames = np.pad(samples, (0, -len(samples) % size)).reshape(-1, size)
    energy = np.mean(frames**2, axis=1)
    return np.repeat(energy > energy.max() * 10**-3.5, size)[:len(samples)]


def rms(x):
    return math.sqrt(float(np.mean(x**2)))


def ratio(target, other, mask, other_mask=None):
    a, b = rms(target[mask]), rms(other[mask if other_mask is None else other_mask])
    if not a or not b:
        raise ValueError("cannot calibrate without active overlap")
    return 20 * math.log10(a / b)


def recorded_noise(entry, root, frames):
    """Take one pinned receiver-clock window. Never loop, pad or reverb it."""
    if not isinstance(entry, dict) or entry.keys() != {"path", "sha256", "start_sample"}:
        raise ValueError("expected recorded background path, hash and offset")
    start = entry["start_sample"]
    if type(start) is not int or start < 0:
        raise ValueError("invalid background offset")
    raw = (root / entry["path"]).read_bytes()
    if digest(raw) != entry["sha256"]:
        raise ValueError("background hash mismatch")
    with wave.open(io.BytesIO(raw)) as reader:
        if reader.getparams()[:3] != (1, 2, RATE) or start + frames > reader.getnframes():
            raise ValueError("expected a complete mono PCM16 16 kHz background window")
        reader.setpos(start)
        samples = np.frombuffer(reader.readframes(frames), dtype="<i2")
    if len(samples) != frames:
        raise ValueError("truncated background window")
    return samples.astype(float) / 32768


def render(spec, root):
    keys = {"schema", "environment_id", "seed", "target", "interferer", "room_m",
            "mic_m", "reflection", "background", "speaker_level_db", "sir_db", "snr_db", "gait", "impact", "wind"}
    if spec.keys() - keys:
        raise ValueError("unsupported scene parameter")
    if type(spec.get("seed")) is not int or spec["seed"] < 0:
        raise ValueError("expected a non-negative integer seed")
    room = np.asarray(spec["room_m"], dtype=float)
    if room.shape != (3,) or not np.all((room > 0) & (room <= 100)):
        raise ValueError("invalid room")
    start, end = spec["mic_m"]
    mic = (point(start, room), point(end, room))
    reflection = float(spec["reflection"])
    if not 0 <= reflection <= 1:
        raise ValueError("invalid pressure reflection coefficient")
    sources = {"target": spec["target"]}
    if "interferer" in spec:
        sources["interferer"] = spec["interferer"]
    if len(spec.keys() & {"sir_db", "speaker_level_db"}) != int("interferer" in sources):
        raise ValueError("interferer requires exactly one of sir_db and speaker_level_db")
    separate = "speaker_level_db" in spec
    if separate and type(spec["speaker_level_db"]) not in (int, float):
        raise ValueError("expected numeric speaker_level_db")
    for entry in sources.values():
        if entry.keys() - {"speaker_id", "path", "sha256", "position_m", "text", "start_sample", "excitation"}:
            raise ValueError("unsupported source parameter")
        if not isinstance(entry.get("speaker_id"), str) or not entry["speaker_id"].strip():
            raise ValueError("missing speaker identity")
        offset = entry.get("start_sample", 0)
        if type(offset) is not int or not 0 <= offset <= 60 * RATE:
            raise ValueError("expected start_sample on the 16 kHz clock within 60 seconds")
    signals = {name: source_signal(spec, name, root) for name in sources}
    if any(len({v[key] for v in sources.values()}) != len(sources) for key in ("speaker_id", "sha256")):
        raise ValueError("expected distinct speaker identities")
    # Bound first-order propagation by twice the room diagonal. Keep the tail.
    frames = max(map(len, signals.values())) + math.ceil(2 * np.linalg.norm(room) * RATE / SPEED) + 1
    if np.linalg.norm(mic[1] - mic[0]) * RATE > 12 * (frames - 1):
        raise ValueError("receiver speed exceeds 12 m/s")
    motion = None
    if "gait" in spec:
        motion = gait_motion(spec["gait"], room, mic, point(sources["target"]["position_m"], room), frames)
    stems, paths = {}, {}
    for k, signal in signals.items():
        stems[k], paths[k] = propagate(signal, point(sources[k]["position_m"], room), mic,
                                      room, reflection, frames, motion, k == "target")
    mask = active(stems["target"])
    if not mask.any():
        raise ValueError("silent target")
    if "background" in spec:
        if type(spec.get("snr_db")) not in (int, float):
            raise ValueError("recorded background requires numeric snr_db")
        stems["noise"] = recorded_noise(spec["background"], root, frames)
    elif "snr_db" in spec:
        stems["noise"] = np.random.default_rng(spec["seed"]).normal(size=frames)
    metrics = {"active_samples": int(mask.sum())}
    if "impact" in spec or "wind" in spec:
        stems.update(receiver_noise(spec, motion, frames, metrics))
    speech_level = "speaker_level_db" if separate else "sir_db"
    masks = {}
    levels = {key: (level, float(spec[level]))
              for key, level in (("noise", "snr_db"), ("interferer", speech_level)) if key in stems}
    for key in ("impact", "wind"):
        if key in stems:
            levels[key] = (key + "_snr_db", spec[key]["snr_db"])
    for key, (level, requested) in levels.items():
        if not -40 <= requested <= 60:
            raise ValueError("level outside calibration range")
        if key == "interferer":
            speech = active(stems[key])
            metrics["overlap"] = float(speech[mask].mean())
            if separate:
                if not speech.any():
                    raise ValueError("silent interferer")
                masks[key] = speech
        gain = 10 ** ((ratio(stems["target"], stems[key], mask, masks.get(key)) - requested) / 20)
        stems[key] *= gain
        metrics[key + "_gain"] = gain
    # One common gain only for headroom. Quantize stems first for exact summation.
    peak = max(np.abs(x).max() for x in [*stems.values(), sum(stems.values())])
    scale = min(32768.0, 32000 / peak)
    metrics["capture_gain"] = float(scale / 32768)
    pcm = {k: np.rint(v * scale).astype(np.int32) for k, v in stems.items()}
    pcm["mix"] = sum(pcm.values())
    for key, (level, requested) in levels.items():
        measured = ratio(pcm["target"].astype(float), pcm[key].astype(float), mask,
                         masks.get(key))
        if abs(measured - requested) > 0.1:
            raise ValueError("quantized mix misses level tolerance")
        metrics[level] = measured
    return pcm, dict(frames=frames, paths=paths, metrics=metrics, sample_rate=RATE)


def capture_views(pcm, origins):
    """Slice a shared receiver timeline without changing any speech samples."""
    if (not isinstance(origins, list) or not 2 <= len(origins) <= 64
            or any(type(x) is not int or not 0 <= x <= RATE for x in origins)
            or origins[0] != 0 or origins != sorted(set(origins))):
        raise ValueError("expected 2–64 increasing capture origins starting at zero within one second")
    span = origins[-1]
    frames = len(pcm["mix"]) - span
    for key in ("target", "interferer"):
        if key in pcm and (frames <= 0 or pcm[key][:span].any() or pcm[key][frames:].any()):
            raise ValueError(f"capture origins would truncate {key}")
    return {start: pcm["mix"][start:start + frames] for start in origins}


def write_pcm(path, signal):
    with wave.open(str(path), "wb") as w:
        w.setparams((1, 2, RATE, 0, "NONE", ""))
        w.writeframes(signal.astype("<i2").tobytes())
    return digest(path.read_bytes())


def build(spec_path, output):
    spec = json.loads(spec_path.read_text())
    if spec.get("schema") != "model-forge.audio-scene/v1":
        raise ValueError("unsupported scene schema")
    for field in ("environment_id", "text"):
        value = spec["environment_id"] if field == "environment_id" else spec["target"][field]
        if not isinstance(value, str) or not value.strip():
            raise ValueError("blank " + field)
    acoustic = spec.copy()
    origins = acoustic.pop("capture_origins", None)
    pcm, report = render(acoustic, spec_path.parent)
    views = capture_views(pcm, origins) if "capture_origins" in spec else {}
    if output.exists():
        raise FileExistsError(output)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        folder = Path(tmp) / "scene"
        folder.mkdir()
        pins = {}
        for name, signal in pcm.items():
            path = folder / (name + ".wav")
            pins[path.name] = write_pcm(path, signal)
        row = dict(audio="mix.wav", text=spec["target"]["text"],
                   speaker_id=spec["target"]["speaker_id"], environment_id=spec["environment_id"])
        manifest = folder / "samples.jsonl"
        manifest.write_text(json.dumps(row, sort_keys=True) + "\n")
        pins[manifest.name] = digest(manifest.read_bytes())
        if views:
            rows = []
            for start, signal in views.items():
                name = f"capture-{start}.wav"
                pins[name] = write_pcm(folder / name, signal)
                rows.append(json.dumps(dict(row, audio=name), sort_keys=True))
            captures = folder / "captures.jsonl"
            captures.write_text("\n".join(rows) + "\n")
            pins[captures.name] = digest(captures.read_bytes())
            report["capture_frames"] = len(views[0])
        receipt = dict(report, spec=spec, files=pins, renderer_sha256=digest(Path(__file__).read_bytes()))
        (folder / "scene.json").write_text(json.dumps(receipt, sort_keys=True, indent=2, allow_nan=False) + "\n")
        os.rename(folder, output)
    return receipt


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("spec", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    print(json.dumps(build(args.spec, args.output)["metrics"]))
