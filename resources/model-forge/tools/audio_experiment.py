"""Build reproducible offline speech episodes and compare sequential policies on CPU."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import time
from collections import defaultdict
from difflib import SequenceMatcher
from importlib.metadata import version
from pathlib import Path

import numpy as np
from scipy.signal import butter, sosfilt

import audio_scene as scene
from audio_array import render_cardioid
from audio_conflict import tokens
from audio_ctc_lora_train import read_manifest_rows
from audio_gap_replay import audio, fingerprint, wespeaker
from audio_replay import _id, _load, _pin
from audio_speaker_windows import unit


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def pinned(root, pin):
    path = (root / pin["path"]).resolve(strict=True)
    if sha(path) != _pin(pin["sha256"]):
        raise ValueError(f"file digest mismatch for {path.name}")
    return path


def lines(path):
    with path.open() as stream:
        for line in stream:
            yield _load(line)


def dump(value):
    return json.dumps(value, sort_keys=True, allow_nan=False) + "\n"


def cohort(dataset_path):
    """Check the datasetbuild overlap split again at consumption, before mixing."""
    data = _load(dataset_path.read_bytes())
    rights = data["rights"]
    evidence = _load(pinned(dataset_path.parent, dict(path=rights["ref"], sha256=rights["sha256"])).read_bytes())
    if (data["schema"] != "model-variant-dataset/v1" or set(data["splits"]) != {"train", "dev"}
            or rights["classification"] not in ("conditional", "unrestricted")
            or not isinstance(rights["uses"], list) or "model_training" not in rights["uses"]
            or data["scrub"]["license_reviewed"] is not True
            or evidence["schema"] != "model-forge-dataset-rights/v1"
            or not isinstance(evidence["allowed_use"], list) or "local_model_training" not in evidence["allowed_use"]
            or _id(evidence["license"]) != rights["license"] or not _id(evidence["attribution"])):
        raise ValueError("expected reviewed local model training rights and train/dev partitions")
    groups, seen, queries, enrollment = {}, set(), {}, defaultdict(list)
    examples = []
    for split in ("train", "dev"):
        pins = [(dataset_path.parent / f["path"], f["sha256"], f["bytes"])
                for f in data["splits"][split]["files"]]
        manifest, = [p for p, _, _ in pins if p.suffix == ".jsonl"]
        files = {p.resolve(): digest for p, digest, _ in pins}
        queries[split] = []
        rows = read_manifest_rows([manifest], pins)
        for row, fields in zip(rows, lines(manifest), strict=True):
            source = _id(fields["source_id"])
            digest = files[row.audio_path]
            if (fields.get("internal_partition", split) != split or fields.get("model_forge_split", "train") != "train"
                    or fields.get("audio_sha256", digest) != digest or source in seen or digest in seen):
                raise ValueError("invalid source partition or reused utterance")
            seen.update((source, digest))
            identities = dict(speaker_id=row.speaker_id, environment_id=row.environment_id)
            for field in ("session_id", "microphone_channel", "template_id", "voice_family", "paraphrase_id"):
                if field in fields:
                    identities[field] = _id(fields[field])
            for field, value in identities.items():
                if groups.setdefault((field, value), split) != split:
                    raise ValueError(f"{field} crosses partitions")
            # Catch repackaging, gain changes and small transcript edits independently of IDs.
            signal = audio(row.audio_path, digest)
            words = tokens(row.text)
            if not words or not np.any(signal) or len(signal) > scene.RATE * 60:
                raise ValueError("empty or overlong example")
            signature = unit(np.interp(np.linspace(0, len(signal)-1, 512), np.arange(len(signal)), signal))
            role = fields["role"]
            for previous, kind, text, vector in examples:
                if previous != split or kind != role:
                    if (abs(signature @ vector) > .995 or
                            SequenceMatcher(None, text, words, autojunk=False).ratio() >= .92):
                        raise ValueError("similar audio or text crosses partitions or enrollment roles")
            examples.append((split, role, words, signature))
            item = dict(path=str(row.audio_path), sha256=digest, speaker_id=row.speaker_id, text=row.text)
            if role == "enrollment":
                enrollment[row.speaker_id].append(item)
            elif role == "query":
                queries[split].append((source, item))
            else:
                raise ValueError("expected enrollment or query")
        if len({x["speaker_id"] for _, x in queries[split]}) < 2:
            raise ValueError("each split needs two different query speakers")
        if any(len(enrollment[x["speaker_id"]]) < 3 for _, x in queries[split]):
            raise ValueError("each query requires three independent enrollment utterances")
    return queries, enrollment, evidence


def profile_controls(plan):
    """Resolve paired absence requests before generating any waveforms."""
    controls = {}
    for name, settings in plan["conditions"].items():
        if "paired_with" in settings and "expected_abstain" in settings:
            parent = _id(settings["paired_with"])
            base = plan["conditions"].get(parent)
            if (set(settings) != {"paired_with", "expected_abstain"} or settings["expected_abstain"] is not True
                    or base is None or base.get("expected_abstain") or "sir_db" in base or "paired_with" in base
                    or parent in controls or "spatial" in plan):
                raise ValueError("pair one absent profile with a single-speaker condition")
            controls[parent] = _id(name)
    return controls


def render(plan, queries, enrollment, output):
    """Produce matched conditions for each source. The alternate identity stays in-split."""
    if "spatial" in plan:
        import audio_spatial
    controls = profile_controls(plan)
    conditions = sorted((k, v) for k, v in plan["conditions"].items() if k not in controls.values())
    for split, items in queries.items():
        for i, (source, target) in enumerate(items):
            other = next(x for _, x in items[i+1:] + items[:i] if x["speaker_id"] != target["speaker_id"])
            for condition, settings in conditions:
                key = fingerprint([plan["seed"], source, _id(condition)])
                directory = output / key
                directory.mkdir()
                direction = settings.get("cardioid")
                paired = settings.get("paired_with")
                if paired is not None and (set(settings) != {"cardioid", "paired_with"} or not direction
                                           or not plan["conditions"].get(paired)
                                           or "paired_with" in plan["conditions"][paired]):
                    raise ValueError("pair a cardioid with a physical omnidirectional condition")
                config = dict(plan["conditions"][paired] if paired else settings)
                absent = config.pop("expected_abstain", False)
                overlap = "sir_db" in config
                if type(absent) is not bool or (overlap and absent):
                    raise ValueError("invalid target absence condition")
                voice = (other if absent else target)["speaker_id"]
                if config:
                    seed = int(fingerprint([plan["seed"], source, paired or condition])[:16], 16)
                    rng = np.random.default_rng(seed)
                    room = rng.uniform([5, 4, 2.6], [8, 7, 3.6]).tolist()
                    end = 3.2 if "gait" in config else 2.
                    explicit_distance = "travel_m" in config
                    if explicit_distance:
                        travel = config.pop("travel_m")
                        if "gait" not in config or type(travel) not in (int, float) or not 0 <= travel <= 92:
                            raise ValueError("expected 0–92 m of travel with gait")
                        end = 2. + travel
                        room[0] += travel
                    if config.keys() - {"reflection", "sir_db", "snr_db", "gait", "impact", "wind", "excitation"}:
                        raise ValueError("unsupported condition parameter")
                    speech = dict(target, position_m=[1.4, 2., 1.6])
                    if "excitation" in config:
                        speech["excitation"] = config.pop("excitation")
                    spec = dict(seed=seed, room_m=room, mic_m=[[2., 2., 1.4], [end, 2., 1.4]],
                                target=speech, **config)
                    if overlap:
                        spec["interferer"] = dict(other, position_m=[3.6, 2.5, 1.5])
                    if "spatial" in plan and overlap:
                        pcm, receipt = audio_spatial.render(spec, directory, plan["spatial"])
                    elif direction:
                        _, pcm, receipt = render_cardioid(spec, directory, direction)
                        if any(np.max(np.abs(v.astype(float))) > 32767 for v in pcm.values()):
                            raise ValueError("directional mix exceeds PCM16 headroom")
                        receipt.update(frames=len(pcm["mix"]), paired_with=paired)
                    else:
                        pcm, receipt = scene.render(spec, directory)
                    receipt.update(spec=spec)
                    if explicit_distance:
                        receipt["speed_mps"] = (end - 2.) * scene.RATE / (receipt["frames"] - 1)
                else:
                    signal = audio(Path(target["path"]), target["sha256"])
                    dry = (signal * 32768).astype("<i2")
                    pcm, receipt = {"mix": dry, "target": dry}, dict(frames=len(dry), spec=None)
                pins = {name: scene.write_pcm(directory / (name + ".wav"), x) for name, x in pcm.items()}
                row = dict(case_id=key, source_id=source, speaker_id=target["speaker_id"],
                           requested_speaker_id=voice, split=split, condition=condition,
                           audio_path=f"{key}/mix.wav", audio_sha256=pins["mix"], sample_rate=scene.RATE,
                           source_sha256=target["sha256"], stems=pins, scene=receipt,
                           reference="" if absent else target["text"], expected_abstain=absent,
                           other=target["text"] if absent else other["text"] if overlap else None,
                           enrollment_sha256=[item["sha256"] for item in enrollment[voice]])
                if "spatial" in plan:
                    yield from audio_spatial.requests(row, (x["speaker_id"] for _, x in items), enrollment)
                else:
                    yield row
                    if condition in controls:
                        control = controls[condition]
                        requested = other["speaker_id"]
                        yield dict(row, condition=control, case_id=fingerprint([plan["seed"], source, control]),
                                   requested_speaker_id=requested, expected_abstain=True, reference="",
                                   other=target["text"], enrollment_sha256=[p["sha256"] for p in enrollment[requested]])


def models(root, specs):
    """Require local files, including model cards. Leave unpinned assets out of discovery."""
    assets = {name: pinned(root, entry) for name, entry in specs["asr"].items()}
    directory = assets["config.json"].parent
    if (set(assets) != {"README.md", "config.json", "vocab.txt", "encoder-model.int8.onnx",
                       "decoder_joint-model.int8.onnx", "nemo128.onnx"}
            or {path.name: path.resolve() for path in directory.iterdir()} != assets):
        raise ValueError("expected an exact local Parakeet int8 model directory")
    for card in (assets["README.md"], pinned(root, specs["speaker_card"])):
        header = card.read_text().split("---", 2)
        if len(header) != 3 or header[0].strip() or "license: cc-by-4.0" not in header[1].splitlines():
            raise ValueError("expected an attributed CC BY 4.0 model card")
    return directory, pinned(root, specs["speaker"])


def engine(paths, profile, enrollment):
    import onnx_asr
    import onnxruntime as ort

    options = ort.SessionOptions()
    options.intra_op_num_threads = options.inter_op_num_threads = 1
    model = onnx_asr.load_model(path=str(paths[0]), quantization="int8",
                                providers=["CPUExecutionProvider"], sess_options=options).with_timestamps()
    embed = wespeaker(paths[1], options)
    profiles = {voice: unit(sum(unit(embed(audio(Path(p["path"]), p["sha256"]))) for p in takes))
                for voice, takes in enrollment.items()}
    # A second independent decode after low-frequency wind/contact suppression.
    highpass = butter(3, 160, "highpass", fs=scene.RATE, output="sos")

    def observe(samples, filtered):
        start = time.perf_counter()
        if filtered:
            samples = sosfilt(highpass, samples).astype(np.float32)
        result = model.recognize(samples, sample_rate=scene.RATE)
        embedding = unit(embed(samples))
        seconds = scene.active(samples).sum() / scene.RATE
        confidence = float(np.exp(np.mean(result.logprobs))) if result.logprobs else 0.
        return result.text, confidence, embedding, seconds, time.perf_counter() - start

    def decode(samples, vector, filtered, *, observations=None):
        # Paired profile requests share only the audio-dependent computation.
        if observations is None:
            result = observe(samples, filtered)
        else:
            key = (scene.digest(samples.tobytes()), filtered)
            if key not in observations:
                observations[key] = observe(samples, filtered)
            result = observations[key]
        text, confidence, embedding, seconds, elapsed = result
        start = time.perf_counter()
        similarity = float(np.clip(embedding @ vector, -1., 1.))
        verified = bool(seconds >= 1 and similarity >= profile["verification_floor"])
        return dict(text=text, cost_ms=1000 * (elapsed + (time.perf_counter() - start)),
                    score=max(0., similarity), verified=verified, confidence=confidence)

    return profiles, embed, decode


def measure(paths, profile, enrollment, episodes, output, cache):
    profiles, _, decode = engine(paths, profile, enrollment)
    previous = None
    for row in episodes:
        if row["case_id"] in cache:
            original, record = cache.pop(row["case_id"])
            if row != original:
                raise ValueError("cached measurement belongs to a different request")
            yield record
            continue
        x = audio(output / row["audio_path"], row["audio_sha256"])
        if row["audio_sha256"] != previous:
            previous, observations = row["audio_sha256"], {}
        vector = profiles[row["requested_speaker_id"]]
        stride = profile["prefix_ms"] * (scene.RATE // 1000)
        ends = [*range(stride, len(x), stride), len(x)]
        frames = [dict(samples=n, pcm_sha256=scene.digest(x[:n].tobytes()),
                       fast=decode(x[:n], vector, False, observations=observations))
                  for n in ends]
        yield dict(case_id=row["case_id"], audio_sha256=row["audio_sha256"],
                   frames=frames, stronger=decode(x, vector, True, observations=observations))
    if cache:
        raise ValueError("missing original cases in extended plan")


def write_rows(path, records):
    with path.open("x") as stream:
        for record in records:
            stream.write(dump(record))
            stream.flush()


def checked_capture(directory):
    saved = _load((directory / "measurements.json").read_bytes())
    for name in ("episodes", "traces"):
        if sha(directory / f"{name}.jsonl") != saved[name + "_sha256"]:
            raise ValueError(f"saved {name} digest mismatch")
    if fingerprint(_load((directory / "plan.json").read_bytes())) != saved["plan_sha256"]:
        raise ValueError("saved plan digest mismatch")
    return saved


def calibrated_release(output, profile, *, frozen=None):
    """Fit two release thresholds on training controls or replay a frozen pair."""
    from audio_policy import grade, replay, summarize, traces
    from audio_presence_calibration import release_floor, release_route

    groups = traces(lines(output / "episodes.jsonl"), lines(output / "traces.jsonl"), output, profile)
    budget = {k: profile[k] for k in ("budget_ms", "preview_holdback")}
    routes = {}

    def route(row):
        pin = row["audio_sha256"]
        if pin not in routes:
            routes[pin] = release_route(audio(output / row["audio_path"], pin))
        return routes[pin]

    if frozen is None:
        scores = {"fast": ([], []), "strong": ([], [])}
        for (frames, strong), row in groups["train"]:
            arm = route(row)
            result = strong if arm == "strong" else frames[-1].fast
            scores[arm][int(row["expected_abstain"])].append(result.score)
        frozen = {arm: release_floor(*pair, profile["verification_floor"]) for arm, pair in scores.items()}

    def decide(obs):
        if not obs.released:
            return "wait"
        if obs.route == "none":
            return selected
        floor = frozen[obs.route]
        return "finalize" if obs.verified and floor is not None and obs.score >= floor else "abstain"

    records = []
    for trace, row in groups["dev"]:
        selected = route(row)
        outcome, path = replay(trace, budget, decide, history=True)
        records.append(dict(grade(outcome, row), actions=[action for _, action in path]))
    cells = {name: summarize([r for r in records if r["condition"] == name])
             for name in sorted({r["condition"] for r in records})}
    return dict(floors=frozen, conditions=cells, **summarize(records)), records


def run(plan_path, output, *, replay=None, extend=None, render_only=False):
    plan = _load(plan_path.read_bytes())
    if (plan.keys() - {"spatial"} != {"schema", "dataset", "seed", "training_seeds", "models", "conditions", "profile"}
            or plan["schema"] != "model-forge.audio-experiment/v1" or type(plan["seed"]) is not int):
        raise ValueError("unsupported audio experiment or seed")
    seeds = plan["training_seeds"]
    if (not isinstance(seeds, list) or any(type(seed) is not int or not 0 <= seed <= 2**32-1 for seed in seeds)
            or len(set(seeds)) != len(seeds) or len(seeds) < 3):
        raise ValueError("expected at least three distinct unsigned training seeds")
    profile = plan["profile"]
    if (profile.keys() != {"prefix_ms", "budget_ms", "verification_floor", "min_coverage", "preview_holdback"}
            or any(type(v) not in (int, float) for v in profile.values())
            or type(profile["preview_holdback"]) is not int or profile["preview_holdback"] < 0
            or type(profile["prefix_ms"]) is not int or not 200 <= profile["prefix_ms"] <= 10000
            or not 0 < profile["budget_ms"] <= 60000 or not .4 <= profile["verification_floor"] <= 1
            or not .90 <= profile["min_coverage"] <= 1
            or not any(c.get("expected_abstain") for c in plan["conditions"].values())
            or {} not in plan["conditions"].values()):
        raise ValueError("invalid profile or missing positive and absent controls")
    root = plan_path.parent
    spatial = "spatial" in plan
    if spatial:
        import audio_spatial
        if (extend or any("paired_with" in c for c in plan["conditions"].values())
                or not any("sir_db" in c for c in plan["conditions"].values())):
            raise ValueError("spatial fitting requires a fresh or replayed cohort with competing speech")
    queries, enrollment, evidence = cohort(pinned(root, plan["dataset"]))
    if not render_only:
        paths = models(root, plan["models"])
    output.mkdir(mode=0o700)
    (output / "plan.json").write_text(dump(plan))
    (output / "ATTRIBUTION.json").write_text(dump(evidence))
    episodes, traces = output / "episodes.jsonl", output / "traces.jsonl"
    write_rows(episodes, render(plan, queries, enrollment, output))
    receipt = dict(plan_sha256=fingerprint(plan), episodes_sha256=sha(episodes),
                   renderer_sha256=sha(Path(scene.__file__)), serving_authorized=False)
    if render_only:
        (output / "render.json").write_text(dump(receipt))
        return receipt
    if spatial:
        masks, receipt["masks"] = audio_spatial.train(output, lines(episodes))
    if replay:
        saved = checked_capture(replay)
        if any(saved[k] != v for k, v in receipt.items()):
            raise ValueError("replay plan, renderer, episodes or measured traces changed")
        traces.write_bytes((replay / traces.name).read_bytes())
        receipt = saved
    else:
        start = time.perf_counter()
        cache = {}
        if extend:
            previous = checked_capture(extend)
            base = _load((extend / "plan.json").read_bytes())
            if (not base["conditions"].keys() < plan["conditions"].keys()
                    or dict(plan, conditions=base["conditions"]) != base
                    or any(plan["conditions"][k] != v for k, v in base["conditions"].items())):
                raise ValueError("extension may only add new conditions")
            cache = {e["case_id"]: (e, t) for e, t in zip(lines(extend / episodes.name),
                                                            lines(extend / traces.name), strict=True)}
            receipt.update(reused=len(cache), source=previous)
        if spatial:
            results = audio_spatial.measure(output, lines(episodes), masks, engine(paths, profile, enrollment))
        else:
            results = measure(paths, profile, enrollment, lines(episodes), output, cache)
        write_rows(traces, results)
        receipt.update(traces_sha256=sha(traces), acquisition_seconds=time.perf_counter()-start,
                       versions={n: version(n) for n in ("onnx-asr", "onnxruntime", "kaldi-native-fbank", "numpy", "scipy")},
                       producer_sha256=sha(Path(__file__)))
    (output / "measurements.json").write_text(dump(receipt))
    if spatial:
        report = audio_spatial.compare(plan, output, lines(episodes), lines(traces), masks)
        report["spatial_sha256"] = sha(Path(audio_spatial.__file__))
    else:
        from audio_policy import compare
        report = compare(plan, output, lines(episodes), lines(traces))
        if profile_controls(plan):
            summary, rows = calibrated_release(output, profile)
            path = output / "calibrated.jsonl"
            write_rows(path, rows)
            report["calibration"] = dict(summary, file=path.name, sha256=sha(path),
                                         scope="offline_diagnostic_only",
                                         calibration_sha256=sha(Path(__file__).with_name("audio_presence_calibration.py")),
                                         mask_sha256=sha(Path(__file__).with_name("audio_mask.py")))
    report.update(receipt, evaluation_sha256={name: sha(Path(__file__).with_name(name + ".py"))
                  for name in ("audio_episode", "audio_conflict", "audio_feasibility", "audio_route_value")})
    (output / "report.json").write_text(dump(report))
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("output", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--replay", type=Path, help="Reuse a pinned capture including measured CPU costs")
    mode.add_argument("--extend", type=Path, help="Keep a measured cohort intact and acquire only added conditions")
    mode.add_argument("--render-only", action="store_true")
    args = parser.parse_args()
    os.umask(0o077)
    print(dump(run(args.plan, args.output, replay=args.replay, extend=args.extend,
                   render_only=args.render_only)), end="")
