"""Persistent local Qwen3-TTS Base voice-clone worker (JSON-lines protocol).

The Go service starts this process lazily, sends one request per line on stdin,
and reads one JSON response per line from the original stdout descriptor. All
library chatter is redirected to stderr so protocol lines stay clean. The
worker holds no request state between calls; reference audio paths point to
per-request private temporary files owned and removed by the Go service.
"""

import json
import os
import sys
import time
import traceback

# Reserve the real stdout for protocol frames and send everything else to stderr.
_proto_fd = os.dup(1)
os.dup2(2, 1)
_proto = os.fdopen(_proto_fd, "w", buffering=1, encoding="utf-8")


def emit(payload):
    _proto.write(json.dumps(payload, separators=(",", ":")) + "\n")
    _proto.flush()


def main():
    model = None
    loaded_dir = None
    sample_rate = 24000
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            req = json.loads(line)
        except Exception as exc:
            emit({"id": None, "ok": False, "error": f"bad request: {exc}"})
            continue
        req_id = req.get("id")
        if req.get("op") == "shutdown":
            emit({"id": req_id, "ok": True, "shutdown": True})
            return
        try:
            model_dir = req["model_dir"]
            if not os.path.isdir(model_dir):
                raise FileNotFoundError("model directory missing")
            if model is None or loaded_dir != model_dir:
                t0 = time.perf_counter()
                import torch
                from qwen_tts import Qwen3TTSModel

                device = "cuda:0" if torch.cuda.is_available() else "cpu"
                dtype = torch.bfloat16 if device.startswith("cuda") else torch.float32
                model = Qwen3TTSModel.from_pretrained(
                    model_dir, device_map=device, dtype=dtype
                )
                sample_rate = int(getattr(model.model.config, "sample_rate", 24000) or 24000)
                loaded_dir = model_dir
                load_ms = round((time.perf_counter() - t0) * 1000.0, 1)
            else:
                load_ms = 0.0
            ref_audio = req["ref_audio_path"]
            ref_text = req.get("ref_text") or None
            text = req["text"]
            language = req.get("language") or "English"
            x_vector_only = bool(req.get("x_vector_only_mode")) or not ref_text
            t1 = time.perf_counter()
            wavs, sr = model.generate_voice_clone(
                text=text,
                language=language,
                ref_audio=ref_audio,
                ref_text=ref_text,
                x_vector_only_mode=x_vector_only,
            )
            gen_ms = round((time.perf_counter() - t1) * 1000.0, 1)
            if not wavs:
                raise RuntimeError("model returned no audio")
            import soundfile as sf

            out_path = req["output_path"]
            sf.write(out_path, wavs[0], sr)
            duration_ms = round(len(wavs[0]) / float(sr) * 1000.0, 1)
            emit({
                "id": req_id, "ok": True, "sample_rate": int(sr),
                "duration_ms": duration_ms, "gen_ms": gen_ms, "load_ms": load_ms,
            })
        except Exception as exc:  # noqa: BLE001 - report one bounded failure frame
            traceback.print_exc(file=sys.stderr)
            emit({
                "id": req_id, "ok": False, "error": str(exc)[:500],
                "error_type": type(exc).__name__,
            })
            sys.stderr.flush()


if __name__ == "__main__":
    try:
        main()
    except BrokenPipeError:
        pass
