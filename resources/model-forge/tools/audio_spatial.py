"""Train and replay an offline two-channel speech mask on opposed cardioids."""
import json
import math
import time
from itertools import combinations

import numpy as np
from scipy.ndimage import gaussian_filter1d
from scipy.signal import istft

from audio_array import render_cardioid
from audio_episode import Episode, Frame, Result
from audio_gap_replay import audio, fingerprint
from audio_mask import spectrum, _si_sdr, _WINDOW
from audio_scene import RATE, digest
from audio_speaker_windows import unit

SHAPE = (_WINDOW["nperseg"]//2 + 1, 3)
ARMS = ("mono", "selected", "ratio", "soft", "power", "float32", "int8")
PAIRS = {f"{a}-{b}": (a, b) for a, b in combinations(ARMS[1:], 2) if a != "float32"}


def render(spec, root, settings):
    """A randomized mount shared by both speakers, independent of the requested identity."""
    yaw = settings["max_yaw_deg"]
    if set(settings) != {"max_yaw_deg"} or type(yaw) not in (int, float) or not 0 <= yaw <= 90:
        raise ValueError("expected maximum yaw of 0 to 90 degrees")
    rng = np.random.default_rng(np.random.SeedSequence(spec["seed"], spawn_key=(7,)))
    angle = math.radians(rng.uniform(-yaw, yaw)) + math.pi * rng.integers(2)
    axis = np.array([math.cos(angle), math.sin(angle), 0.])
    paths = []
    for index, forward in enumerate((axis, -axis)):
        mono, channel, data = render_cardioid(spec, root, forward.tolist())
        if index == 0:
            pcm, receipt = mono, data["reference"]
        # A second receiver has independent electronics noise of equal expected power.
        if index and "noise" in channel:
            metrics = receipt["metrics"]
            noise = rng.normal(size=len(channel["mix"])) * metrics["noise_gain"]
            independent = np.rint(noise * (32768 * metrics["capture_gain"])).astype(np.int32)
            channel["mix"] += independent - channel["noise"]
            channel["noise"] = independent
        for name, samples in channel.items():
            if not np.all((samples >= -32768) & (samples <= 32767)):
                raise ValueError("directional receiver exceeds PCM16 headroom")
            pcm[f"mic{index}_{name}"] = samples
        paths.append(dict(axis=forward.tolist(), paths=data["paths"]))
    receipt["receivers"] = paths
    return pcm, receipt


def requests(row, speakers, enrollment):
    """Each dev mixture has both positive identities and one uninvolved profile."""
    yield row
    if row["split"] != "dev" or "receivers" not in row["scene"]:
        return
    rival = row["scene"]["spec"]["interferer"]["speaker_id"]
    outside = sorted(set(speakers) - {row["speaker_id"], rival})
    if not outside:
        raise ValueError("need a third independent profile for negative requests")
    for other, absent in ((rival, False), (outside[int(row["case_id"], 16) % len(outside)], True)):
        yield dict(row, case_id=fingerprint([row["case_id"], other]), requested_speaker_id=other,
                   reference="" if absent else row["other"], other=row["reference"], expected_abstain=absent,
                   enrollment_sha256=[p["sha256"] for p in enrollment[other]])


def _stem(root, row, key):
    return audio((root / row["audio_path"]).with_name(key + ".wav"), row["stems"][key])


def _pair(root, row):
    return tuple(_stem(root, row, f"mic{i}_mix") for i in (0, 1))


def features(first, second):
    """Produce three interference estimates from synchronized mixture channels."""
    x, y = spectrum(first), spectrum(second)
    if x.shape != y.shape or len(first) != len(second):
        raise ValueError("expected synchronized receiver channels")
    p, q = abs(x)**2, abs(y)**2
    # A fixed power-ratio mask and a regularized per-frequency cancellation filter.
    ratio = q / np.maximum(p+q, 1e-15)
    loading = max(1e-15, (p+q).mean() * .001)
    cross = (x*y.conj()).mean(axis=1, keepdims=True) / (q.mean(axis=1, keepdims=True) + loading)
    bounded = cross / np.maximum(1., abs(cross) / .75)
    return x, np.stack([y, bounded*y, ratio*x], axis=-1)


def fit(examples):
    """Fit a regularized real residual predictor per frequency on isolated train stems."""
    gram = np.zeros((*SHAPE, SHAPE[1]))
    cross = np.zeros(SHAPE)
    for first, second, target in examples:
        z, estimates = features(first, second)
        if len(target) != len(first):
            raise ValueError("unaligned supervision")
        scale = max(1e-12, np.mean(abs(z)**2)) * len(first)
        transposed = estimates.conj().transpose(0, 2, 1)
        gram += (transposed @ estimates).real / scale
        residual = z - spectrum(target)
        cross += (transposed @ residual[:, :, None]).squeeze(-1).real / scale
    if not gram.any():
        raise ValueError("empty or silent spatial training corpus")
    # Share statistics over neighboring bands and regularize collinear estimates.
    gram = gaussian_filter1d(gram, 2, axis=0)
    cross = gaussian_filter1d(cross, 2, axis=0)
    loading = np.maximum(1e-10, gram.trace(axis1=1, axis2=2) * .003)
    system = gram + loading[:, None, None] * np.eye(SHAPE[1])
    weights = np.linalg.solve(system, cross[:, :, None]).squeeze(-1)
    return np.clip(weights, -1, 1).astype("<f4")


def enhance(first, second, model):
    x, estimates = features(first, second)
    if isinstance(model, str):
        if model not in ("power", "soft", "ratio"):
            raise ValueError("unsupported spatial control")
        residual = estimates[..., 1] if model == "power" else estimates[..., 2]
        if model == "soft":
            residual = residual * .35
    else:
        weights = model.astype(np.float32) / 127 if model.dtype == np.int8 else model
        residual = np.einsum("ftk,fk->ft", estimates, weights)
    return istft(x - residual, **_WINDOW)[1][:len(first)].astype(np.float32)


def load(path, expected):
    raw = path.read_bytes()
    if digest(raw) != expected:
        raise ValueError("spatial model digest mismatch")
    dtype = {math.prod(SHAPE): "i1", 4*math.prod(SHAPE): "<f4"}.get(len(raw))
    if not dtype:
        raise ValueError("unexpected spatial model size")
    array = np.frombuffer(raw, dtype=dtype).reshape(SHAPE)
    if (dtype == "<f4" and not ((array >= -1) & (array <= 1)).all()) or (dtype == "i1" and -128 in array):
        raise ValueError("invalid spatial gains")
    return array


def train(root, rows):
    def examples():
        for row in rows:
            if row["split"] != "train" or "receivers" not in row["scene"]:
                continue
            pair = _pair(root, row)
            for source in ("target", "interferer"):
                stems = [_stem(root, row, f"mic{i}_{source}") for i in (0, 1)]
                near = int(np.linalg.norm(stems[1]) > np.linalg.norm(stems[0]))
                yield pair[near], pair[1-near], stems[near]
    gains = fit(examples())
    models, pins = {}, {}
    for name, weights in (("float32", gains), ("int8", np.rint(gains * 127).astype("i1"))):
        path = root / f"mask-{name}.bin"
        path.write_bytes(weights.tobytes())
        pin = digest(weights.tobytes())
        models[name] = load(path, pin)
        if not np.array_equal(weights, models[name]):
            raise ValueError("export changed fitted gains")
        pins[name] = dict(file=path.name, sha256=pin, bytes=weights.nbytes)
    return models, pins


def observe(pair, selected, arm, models):
    """No labels, isolated stems or geometry are available at the enhancement boundary."""
    if type(selected) is not int or selected not in (0, 1) or len(pair) != 2:
        raise ValueError("expected a selected channel of a receiver pair")
    first, second = pair[selected], pair[1-selected]
    if arm == "selected":
        return first
    return enhance(first, second, arm if arm in ("power", "ratio", "soft") else models[arm])


def measure(root, rows, models, engine):
    profiles, embed, decode = engine
    for row in rows:
        if row["split"] != "dev":
            continue
        vector = profiles[row["requested_speaker_id"]]
        mono = _stem(root, row, "mix")
        attempts = {"mono": dict(decode(mono, vector, True), pcm_sha256=digest(mono.tobytes()))}
        if "receivers" in row["scene"]:
            pair = _pair(root, row)
            start = time.perf_counter()
            scores = [float(unit(embed(x)) @ vector) for x in pair]
            index = int(np.argmax(scores))
            selection_ms = (time.perf_counter() - start)*1000
            # Counterbalance execution order across requests on a shared host.
            for arm in np.random.default_rng(int(row["case_id"], 16)).permutation(ARMS[1:]):
                start = time.perf_counter()
                x = observe(pair, index, arm, models)
                front_ms = (time.perf_counter()-start)*1000
                result = decode(x, vector, True)
                result["cost_ms"] += selection_ms + front_ms
                result["verified"] = result["verified"] and scores[index] >= .25
                attempts[str(arm)] = dict(result, pcm_sha256=digest(x.tobytes()), selection=scores,
                                          selection_ms=selection_ms, enhancement_ms=front_ms)
        yield dict(case_id=row["case_id"], audio_sha256=row["audio_sha256"], attempts=attempts)


def select_two_pass(attempts, arms):
    """Select by confidence after both calls. Charge shared microphone selection once."""
    first, second = (attempts[name] for name in arms)
    common = first["selection_ms"]
    if (first["selection"] != second["selection"] or common != second["selection_ms"]
            or not 0 <= common <= min(first["cost_ms"], second["cost_ms"])):
        raise ValueError("two passes require the same measured channel selection")

    def priority(name):
        value = attempts[name]
        return bool(value["verified"] and value["text"].strip()), value["confidence"]

    winner = max(arms, key=priority)
    return winner, dict(attempts[winner], cost_ms=first["cost_ms"] + second["cost_ms"] - common)


def compare(plan, output, episodes, traces, models):
    """Rerender estimator outputs and settle each final pass on the same Episode clock."""
    from audio_policy import grade, summarize

    profile = plan["profile"]
    records = {key: [] for key in (*ARMS, *PAIRS)}
    development = (row for row in episodes if row["split"] == "dev")
    for row, trace in zip(development, traces, strict=True):
        if any(trace[k] != row[k] for k in ("case_id", "audio_sha256")):
            raise ValueError("mismatched spatial observation")
        paired = "receivers" in row["scene"]
        attempts = trace["attempts"]
        if set(attempts) != (set(ARMS) if paired else {"mono"}):
            raise ValueError("incomplete matched spatial actions")
        mono = _stem(output, row, "mix")
        if paired:
            pair = _pair(output, row)
            scores = attempts["selected"]["selection"]
            index = int(np.argmax(scores))
            source = "target" if row["requested_speaker_id"] == row["speaker_id"] else "interferer"
            if not row["expected_abstain"]:
                reference = _stem(output, row, source)
        signals = {"mono": mono}
        for arm in records:
            winner = arm if paired else "mono"
            if winner in PAIRS:
                winner, value = select_two_pass(attempts, PAIRS[winner])
            else:
                value = attempts[winner]
            if winner not in signals:
                if value["selection"] != scores:
                    raise ValueError("unmatched channel selection")
                signals[winner] = observe(pair, index, winner, models)
            x = signals[winner]
            if digest(x.tobytes()) != value["pcm_sha256"]:
                raise ValueError("spatial output does not match the decoded PCM")
            result = Result(**{k: value[k] for k in ("text", "cost_ms", "score", "verified", "confidence")})
            env = Episode(profile["budget_ms"])
            env.reset([Frame(len(x) * 1000 / RATE, result)], result)
            obs = env.step("strong")
            if obs.actions:
                env.step("finalize" if obs.verified else "abstain")
            record = grade(env.outcome, row)
            if arm in PAIRS:
                record["chosen"] = winner if env.outcome.text else None
            if paired and not row["expected_abstain"]:
                record["si_sdr_db"] = _si_sdr(reference.astype(float), x.astype(float))
            records[arm].append(record)
    summaries, runs = {}, {}
    for arm, rows in records.items():
        path = output / f"{arm}.jsonl"
        path.write_text("".join(json.dumps(r, sort_keys=True, allow_nan=False)+"\n" for r in rows))
        runs[arm] = dict(file=path.name, sha256=digest(path.read_bytes()))
        cells = {key: summarize([r for r in rows if r["condition"] == key]) for key in plan["conditions"]}
        failed = [k for k, s in cells.items() if s["flagged"] or
                  (s["positive"] and s["coverage"] < profile["min_coverage"])]
        summaries[arm] = dict(summarize(rows), conditions=cells, failed_conditions=failed,
                              median_si_sdr_db=float(np.median([r["si_sdr_db"] for r in rows if "si_sdr_db" in r])),
                              disposition="reject" if failed else "development_only")
    return dict(policies=summaries, policy_runs=runs, two_pass=PAIRS, profile=profile, dev=len(records["mono"]),
                decoder="highpass-parakeet", capture="simulated-opposed-cardioids")
