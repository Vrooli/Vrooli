#!/usr/bin/env python3
"""Check speaker separation and verification on hash-pinned local CPU recordings."""

from __future__ import annotations

import io
import math
from pathlib import Path
from time import perf_counter as clock

from speaker_panel import EXPECTED, PanelError, digest, expose_snapshot, run_panel, wav_bytes

# Official TorchAudio Libri2Mix weights. Only the diagnostic process may use them.
CONVTASNET_SHA256 = "ddf97d8341f616c6d8d1a4b20dd51042760392c6543e9eaac276c9f96eba0f0e"


def conv_tasnet(server, path: Path):
    data = path.read_bytes()
    if digest(data) != CONVTASNET_SHA256:
        raise PanelError("checkpoint_digest")
    model = server.torchaudio.models.conv_tasnet_base(num_sources=2)
    state = server.torch.load(io.BytesIO(data), map_location="cpu", weights_only=True)
    model.load_state_dict(state)
    model.eval()

    class Separator:
        def separate_batch(self, mix):
            # TorchAudio uses [batch, source, time]. SpeechBrain puts time first.
            return model(mix.unsqueeze(1)).transpose(1, 2)

    return Separator()


def probe(server, clips, check, pcm, label, budget_ms):
    """Time source ranking and its required recheck. Score dry input independently."""
    row = {"expected": label, "pcm_sha256": digest(pcm), "samples": len(pcm) // 2}
    try:
        raw = wav_bytes(pcm)
        started = clock()
        waveform, _ = server._decode_to_waveform(raw)
        audio, score = server._extract_target(waveform, clips)
        if len(audio) != len(pcm) or not math.isfinite(score):
            raise PanelError("bad_extraction")
        separated = check(audio) if score >= server.EXTRACTION_MATCH_THRESHOLD else None
        elapsed = 1000 * (clock() - started)
        original = check(pcm)
        error = "error" in (original, separated)
        if label == "target":
            correct = separated == "match"
        else:
            # The caller can fall back to the mixture. Check both paths for exposure.
            correct = separated != "match" and original == "reject"
        row.update(separated=separated, original=original, ms=round(elapsed, 6),
                   over_budget=elapsed > budget_ms, error=error,
                   passed=correct and not error and elapsed <= budget_ms)
    except Exception:
        # Keep the denominator intact and never print model errors or recording paths.
        row.update(error=True, passed=False)
    return row


def measure(server, panel, clips, check, budget_ms):
    cold = probe(server, clips, check, panel["target"][0], "target", budget_ms)
    rows = [probe(server, clips, check, pcm, label, budget_ms)
            for label in EXPECTED for pcm in panel[label]]
    errors = cold["error"] + sum(row["error"] for row in rows)
    return {"cold": cold, "rows": rows, "errors": errors,
            "passed": cold["passed"] and all(row["passed"] for row in rows)}


def configure(parser):
    parser.add_argument("--conv-tasnet", type=Path, metavar="WEIGHTS",
                        help="Use the pinned local TorchAudio checkpoint instead of cached SepFormer")
    parser.add_argument("--budget-ms", type=int, default=500)


def run(args, server, panel, clips, check, pins):
    if args.budget_ms <= 0:
        raise PanelError("budget")
    if server.EXTRACTION_SAMPLE_RATE != 8000:
        raise PanelError("sample_rate")
    pins.update(budget_ms=args.budget_ms, selection_threshold=server.EXTRACTION_MATCH_THRESHOLD,
                sample_rate=server.EXTRACTION_SAMPLE_RATE)
    start = clock()
    if args.conv_tasnet:
        pins.update(separator="torchaudio/conv_tasnet_base_libri2mix",
                    separator_sha256=CONVTASNET_SHA256)
        server._separator = conv_tasnet(server, args.conv_tasnet)
    else:
        snapshot = expose_snapshot(Path.home(), args.hf_home, server.EXTRACTION_MODEL,
                                   server.EXTRACTION_MODEL_REVISION)
        pins.update(separator=server.EXTRACTION_MODEL, revision=server.EXTRACTION_MODEL_REVISION,
                    weights={name: digest((snapshot / name).read_bytes()) for name in
                             ("encoder.ckpt", "decoder.ckpt", "masknet.ckpt", "hyperparams.yaml")})
        server._load_separator()
    load_ms = round(1000 * (clock() - start), 3)
    return dict(load_ms=load_ms, **measure(server, panel, clips, check, args.budget_ms))


if __name__ == "__main__":
    raise SystemExit(run_panel(__doc__, __file__, configure, run))
