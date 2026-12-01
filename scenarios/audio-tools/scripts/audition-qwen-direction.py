#!/usr/bin/env python3
"""Qualify native voice direction against a pinned, locally staged Qwen checkpoint."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import time


def spoken_copy(text, pronunciations):
    if not isinstance(pronunciations, dict) or any(
        not isinstance(term, str) or not isinstance(sound, str)
        or not term or term != term.strip() or not sound or sound != sound.strip()
        for term, sound in pronunciations.items()
    ):
        raise ValueError("Pronunciations require exact terms and nonempty spoken spellings")
    if not pronunciations:
        return text
    terms = sorted(pronunciations, key=len, reverse=True)
    pattern = re.compile(r"(?<!\w)(?:" + "|".join(map(re.escape, terms)) + r")(?!\w)")
    used = set()

    def replace(match):
        term = match.group()
        used.add(term)
        return pronunciations[term]

    spoken = pattern.sub(replace, text)
    if unused := pronunciations.keys() - used:
        raise ValueError(f"Pronunciation terms are absent from the approved line: {', '.join(sorted(unused))}")
    return spoken


def render(recipe, checkpoint, output, device, threads, decoder_device=None):
    import numpy as np
    import soundfile as sf
    import torch
    from qwen_tts import Qwen3TTSModel

    take_id = recipe.get("take_id", "take")
    lines = recipe["lines"]
    ids = [item["id"] for item in lines]
    if (not lines or len(ids) != len(set(ids)) or take_id in ids
            or any(not re.fullmatch("[a-z][a-z0-9-]*", name) for name in [take_id, *ids])
            or any(not item["text"].strip() or not item["direction"].strip() for item in lines)):
        raise ValueError("Use unique slugs and supply transcript and native direction for every line")
    speakers = [item.get("speaker", recipe.get("speaker")) for item in lines]
    if any(not isinstance(speaker, str) or not speaker.strip() for speaker in speakers):
        raise ValueError("Supply a stock speaker for each line or a default speaker for the recipe")
    spoken_lines = [spoken_copy(line["text"], line.get("pronunciations", {})) for line in lines]

    torch.set_num_threads(threads)
    seed = recipe.get("seed", 11)
    torch.manual_seed(seed)
    started = time.monotonic()
    model = Qwen3TTSModel.from_pretrained(str(checkpoint), device_map=device,
                                          dtype=torch.bfloat16, attn_implementation="sdpa")
    if decoder_device and decoder_device != device:
        tokenizer = model.model.speech_tokenizer
        tokenizer.model.to(decoder_device)
        tokenizer.device = torch.device(decoder_device)
    print(f"Checkpoint loaded in {time.monotonic() - started:.1f}s", flush=True)
    output.mkdir(parents=True, exist_ok=True)
    segments = []
    tracks = []
    rate = None
    cursor = 0
    for item, speaker, spoken in zip(lines, speakers, spoken_lines, strict=True):
        name, text, direction = item["id"], item["text"], item["direction"]
        if "seed" in item:
            torch.manual_seed(item["seed"])
        started = time.monotonic()
        wavs, sample_rate = model.generate_custom_voice(
            text=spoken, language="English", speaker=speaker, instruct=direction,
            max_new_tokens=400, top_p=.9, temperature=.75)
        if rate is not None and sample_rate != rate:
            raise ValueError("Model changed sample rate between lines")
        rate = sample_rate
        wave = np.asarray(wavs[0], dtype=np.float32)
        if not wave.size or not np.isfinite(wave).all() or not np.any(wave):
            raise ValueError(f"Invalid synthesis for {name}")
        active = np.flatnonzero(np.abs(wave) > .008)
        if active.size:
            wave = wave[max(0, active[0] - rate // 16):active[-1] + rate // 10]
        tracks.append(wave)
        provider = dict(provider_id="qwen3-customvoice-local-trial", model_id=checkpoint.name,
                        voice_used=speaker, latency_ms=round((time.monotonic()-started)*1000))
        end = cursor + len(wave)
        line_file = output / f"{name}.wav"
        sf.write(line_file, wave, rate, subtype="PCM_16")
        segment = dict(line=name, start=cursor/rate, end=end/rate, text=text,
                       direction=direction, provider=provider, file=line_file.name,
                       sha256=hashlib.sha256(line_file.read_bytes()).hexdigest())
        if "seed" in item:
            segment["seed"] = item["seed"]
        if item.get("pronunciations"):
            segment["spoken_text"] = spoken
            segment["pronunciations"] = item["pronunciations"]
        segments.append(segment)
        cursor = end
        print(f"{name}: {len(wave)/rate:.2f}s in {provider['latency_ms']/1000:.1f}s", flush=True)
    filename = f"{take_id}.wav"
    sf.write(output / filename, np.concatenate(tracks), rate, subtype="PCM_16")
    (output / "takes.json").write_text(json.dumps(
        [dict(file=filename, seed=seed, sample_rate=rate, segments=segments)], indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("recipe", type=Path)
    parser.add_argument("checkpoint", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--device", default="cpu")
    parser.add_argument("--decoder-device", help="Move waveform decoding to a separate device")
    parser.add_argument("--threads", type=int, default=8)
    args = parser.parse_args()
    render(json.loads(args.recipe.read_text()), args.checkpoint.resolve(strict=True), args.output,
           args.device, args.threads, args.decoder_device)
