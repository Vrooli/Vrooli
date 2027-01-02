"""Run local Parakeet gap recovery and emit paired Audio Tools evidence."""
import argparse
import hashlib
import io
import json
import platform
import re
import time
import wave
from pathlib import Path

import numpy as np

from audio_gap import recover_gaps, context_similarity
import audio_speaker_windows


def audio(path, digest):
    raw = path.read_bytes()
    if hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError("audio fingerprint mismatch")
    with wave.open(io.BytesIO(raw)) as reader:
        if reader.getparams()[:3] != (1, 2, 16000) or reader.getnframes() <= 0:
            raise ValueError("expected 16 kHz mono PCM16")
        n = reader.getnframes()
        x = np.frombuffer(reader.readframes(n), dtype="<i2")
    if x.size != n:
        raise ValueError("truncated recording")
    return x.astype(np.float32) / 32768


def wespeaker(path, opts):
    import kaldi_native_fbank as knf
    import onnxruntime as ort

    session = ort.InferenceSession(str(path), sess_options=opts, providers=["CPUExecutionProvider"])
    options = knf.FbankOptions()
    options.frame_opts.dither = 0
    options.mel_opts.num_bins = 80

    def embed(x):
        bank = knf.OnlineFbank(options)
        bank.accept_waveform(16000, (x * 32768).tolist())
        bank.input_finished()
        f = np.stack([bank.get_frame(i) for i in range(bank.num_frames_ready)])
        return session.run(None, {"feats": (f - f.mean(0))[None]})[0][0]

    return embed


def replay(x, recognize, percent, context=None):
    if type(percent) is not int or not 0 <= percent <= 100:
        raise ValueError("expected an integer retry budget of 0 to 100 percent")

    def decode(clip):
        value = recognize(clip)
        return value.tokens or [], value.timestamps or []

    def accept(gap):
        embed, threshold = context
        score = context_similarity(x, gap, embed)
        return score is not None and score > threshold

    start = time.perf_counter()
    first = recognize(x)
    baseline = time.perf_counter() - start
    tokens = first.tokens or []
    if "".join(tokens).lstrip(" ") != first.text:
        raise ValueError("token pieces do not reconstruct baseline")
    result = recover_gaps(x, tokens, first.timestamps or [], decode,
                          budget_samples=len(x) * percent // 100,
                          accept_gap=accept if context else None)
    return (first.text, baseline), (result, time.perf_counter() - start)


def records(plan, root, recognize, percent, context=None):
    seen = set()
    for case in plan["cases"]:
        pin = case["audio_sha256"]
        key = (case["case_key"], case["condition"])
        if not re.fullmatch("[a-f0-9]{64}", pin) or key in seen:
            raise ValueError("invalid audio pin or duplicate case")
        seen.add(key)
        path = root / (pin + ".wav")
        x = audio(path, pin)
        (text, elapsed), (result, total) = replay(x, recognize, percent, context)
        for name, hypothesis, seconds in [
            ("original", text, elapsed), ("recovered", result.text, total)
        ]:
            metadata = dict(audio_samples=len(x))
            if name == "recovered":
                metadata.update(retry_samples=result.samples, retry_calls=result.calls,
                                proposed_insertions=result.insertions)
            yield dict(completed=True, producer="onnx-asr", job="dictate",
                       record_id=fingerprint([name, plan["routes"][name], pin, key]),
                       route_id=name,
                       fingerprint=plan["routes"][name], platform=plan["platform"],
                       case_key=key[0], condition=key[1], audio_sha256=pin,
                       audio_path=str(path.resolve()), reference_text=case["reference_text"],
                       no_target=case.get("no_target", False), hypothesis_text=hypothesis,
                       latency_ms=seconds * 1000, metadata=metadata)
    if not seen:
        raise ValueError("empty cohort")


def fingerprint(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def main():
    import onnx_asr
    import onnxruntime as ort

    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("cohort", "audio_dir", "model", "output"):
        parser.add_argument(arg, type=Path)
    parser.add_argument("--budget-percent", type=int, default=25)
    parser.add_argument("--wespeaker", type=Path)
    parser.add_argument("--context-floor", type=float)
    args = parser.parse_args()
    if (args.wespeaker is None) != (args.context_floor is None):
        parser.error("--wespeaker and --context-floor must be supplied together")
    if args.context_floor is not None and not -1 <= args.context_floor <= 1:
        parser.error("--context-floor must be a cosine similarity")
    cases = json.loads(args.cohort.read_bytes())["cases"]
    arch = platform.machine().lower()
    machine = {"x86_64": "amd64", "aarch64": "arm64"}.get(arch, arch)
    host = f"{platform.system().lower()}/{machine}-cpu"
    assets = {}
    for path in args.model.iterdir():
        if path.is_file() and path.name != "README.md":
            with path.open("rb") as stream:
                assets[path.name] = hashlib.file_digest(stream, "sha256").hexdigest()
    provenance = dict(assets=assets, quantization="int8", runtime=ort.__version__,
                      numpy=np.__version__, onnx_asr=onnx_asr.__version__,
                      threads=[2, 1], runner=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())
    base = fingerprint(provenance)
    provenance.update(budget_percent=args.budget_percent,
                      speaker_windows=hashlib.sha256(Path(audio_speaker_windows.__file__).read_bytes()).hexdigest(),
                      recovery=hashlib.sha256(Path(__file__).with_name("audio_gap.py").read_bytes()).hexdigest())
    if args.wespeaker:
        from importlib.metadata import version
        with args.wespeaker.open("rb") as stream:
            provenance.update(wespeaker=hashlib.file_digest(stream, "sha256").hexdigest(),
                              fbank=version("kaldi-native-fbank"), context_floor=args.context_floor)
    plan = dict(cases=cases, platform=host, baseline="original",
                routes=dict(original=base, recovered=fingerprint(provenance)))
    opts = ort.SessionOptions()
    opts.intra_op_num_threads, opts.inter_op_num_threads = provenance["threads"]
    model = onnx_asr.load_model(path=str(args.model), quantization="int8",
                                providers=["CPUExecutionProvider"], sess_options=opts).with_timestamps()
    context = (wespeaker(args.wespeaker, opts), args.context_floor) if args.wespeaker else None
    args.output.mkdir(mode=0o700)
    with (args.output / "records.jsonl").open("x") as stream:
        for row in records(plan, args.audio_dir, lambda x: model.recognize(x, sample_rate=16000),
                           args.budget_percent, context):
            print(json.dumps(row), file=stream, flush=True)
    (args.output / "provenance.json").write_text(json.dumps(provenance, sort_keys=True))
    (args.output / "plan.json").write_text(json.dumps(plan))


if __name__ == "__main__":
    main()
