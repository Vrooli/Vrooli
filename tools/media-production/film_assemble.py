#!/usr/bin/env python3
"""Assemble a real narrated master from a long-form episode plan and a beat script.

This is the step between "plan" and "film". Given an `episode_plan.py` plan and a script
(one narration line per beat), it:

1. synthesises each beat's narration through the local TTS route (`audio-tools tts`),
2. lays the narration segments onto one timeline at the beat offsets the plan defined,
3. renders the picture with the deterministic `html_film.py` compositor (audited), and
4. muxes picture + narration into an MP4 master, writing the **citation companion** the
   episode ships with and a build receipt (hashes of picture, narration and master).

Nothing here publishes; it produces the master and its evidence for review.

Usage:
    python3 tools/media-production/film_assemble.py scaffold-script --plan ep.json --out script.json
    python3 tools/media-production/film_assemble.py check --plan ep.json --script script.json
    python3 tools/media-production/film_assemble.py build --plan ep.json --script script.json \\
        --composition templates/video/code-film/examples/<id> --out films/<id> --title "..." --citations citations.json
"""
from __future__ import annotations

import argparse
import array
import hashlib
import json
import math
import os
import shutil
import subprocess
import sys
import wave
from pathlib import Path
from typing import Any

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
HTML_FILM = HERE / "html_film.py"
RATE = 24000  # local TTS egress rate
SCHEMA = "vrooli.media.film-build-receipt/v1"


class AssembleError(Exception):
    pass


def find_audio_tools() -> str:
    found = shutil.which("audio-tools")
    if found:
        return found
    candidate = Path.home() / ".vrooli" / "bin" / "audio-tools"
    if candidate.exists():
        return str(candidate)
    raise AssembleError("audio-tools not found (install it or put it on PATH)")


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def load_json(path: Path) -> Any:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        raise AssembleError(f"{path}: {error}") from None


def synth(text: str, voice: str, out: Path, emotion: str | None = None, audio_tools: str | None = None,
          speed: float | None = None) -> None:
    out.parent.mkdir(parents=True, exist_ok=True)
    command = [audio_tools or find_audio_tools(), "tts", "synthesize",
               "--text", text, "--voice", voice, "--format", "wav", "--out", str(out)]
    if emotion:
        command += ["--emotion", emotion]
    if speed:
        command += ["--speed", str(speed)]
    completed = subprocess.run(command, capture_output=True, text=True)
    if completed.returncode != 0 or not out.exists():
        raise AssembleError(f"tts failed for {out.name}: {completed.stderr.strip() or completed.stdout.strip()}")


def wav_info(path: Path) -> tuple[int, int, int]:
    with wave.open(str(path), "rb") as handle:
        return handle.getframerate(), handle.getnchannels(), handle.getnframes()


def read_mono_24k(path: Path) -> array.array:
    rate, channels, _ = wav_info(path)
    if rate != RATE or channels != 1:
        raise AssembleError(f"{path.name}: expected {RATE}Hz mono, got {rate}Hz {channels}ch")
    with wave.open(str(path), "rb") as handle:
        data = array.array("h")
        data.frombytes(handle.readframes(handle.getnframes()))
    return data


def mix_timeline(segments: list[tuple[Path, float]], total_seconds: float) -> array.array:
    """Lay mono segments onto a silent timeline at their offsets, clipping overlaps."""
    total = int(round(total_seconds * RATE))
    buffer = array.array("h", bytes(total * 2))
    for path, offset in segments:
        data = read_mono_24k(path)
        start = max(0, int(round(offset * RATE)))
        end = min(total, start + len(data))
        if start >= total:
            continue
        for i in range(end - start):
            value = buffer[start + i] + data[i]
            buffer[start + i] = max(-32768, min(32767, value))
    return buffer


def write_wav(path: Path, samples: array.array) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with wave.open(str(path), "wb") as handle:
        handle.setnchannels(1)
        handle.setsampwidth(2)
        handle.setframerate(RATE)
        handle.writeframes(samples.tobytes())


# --- procedural music bed (deterministic, non-billable, no third-party assets) ---

_TABLE = 8192
_SIN_TABLE = [math.sin(2.0 * math.pi * k / _TABLE) for k in range(_TABLE)]


def _sin_cycles(cycles: float) -> float:
    return _SIN_TABLE[int(cycles * _TABLE) % _TABLE]


# A minor i–VI–III–VII loop: the pad swells on each chord, the bass holds the root.
_CHORDS = {
    "Am": (220.00, (261.63, 329.63)),
    "F": (174.61, (220.00, 261.63)),
    "C": (261.63, (329.63, 392.00)),
    "G": (196.00, (246.94, 293.66)),
}
_PROGRESSION = ("Am", "F", "C", "G")


def synth_music_bed(seconds: float, chord_seconds: float = 9.0, amp: float = 0.16) -> array.array:
    """A slow ambient minor pad: swelled triads, a root bass, air and reverb."""
    total = int(round(seconds * RATE))
    buf = array.array("h", bytes(total * 2))
    chord_len = max(1, int(chord_seconds * RATE))
    attack = int(1.8 * RATE)
    release = int(2.4 * RATE)
    noise = 0.012
    state = 123456789
    i = 0
    index = 0
    while i < total:
        root, (third, fifth) = _CHORDS[_PROGRESSION[index % len(_PROGRESSION)]]
        tones = (root, third, fifth)
        seg = min(chord_len, total - i)
        for n in range(seg):
            if n < attack:
                env = n / attack
            elif n > seg - release:
                env = max(0.0, (seg - n) / release)
            else:
                env = 1.0
            env = env * env * (3.0 - 2.0 * env)
            cycles = n / RATE
            pad = _sin_cycles(root * cycles) + _sin_cycles(third * cycles) + _sin_cycles(fifth * cycles)
            bass = _sin_cycles(root * 0.5 * cycles)
            # cheap LCG noise for air/texture
            state = (state * 1103515245 + 12345) & 0x7FFFFFFF
            air = ((state / 0x3FFFFFFF) - 1.0) * noise
            value = amp * env * (pad / 3.0 + 0.7 * bass) + air * env
            buf[i + n] = max(-32768, min(32767, int(value * 32767)))
        i += seg
        index += 1
    add_reverb(buf)
    # gentle overall fade-in / fade-out so the bed never starts or ends abruptly.
    fade = int(4.0 * RATE)
    for n in range(min(fade, total)):
        buf[n] = int(buf[n] * (n / fade))
        buf[total - 1 - n] = int(buf[total - 1 - n] * (n / fade))
    return buf


def add_reverb(buf: array.array) -> None:
    total = len(buf)
    for delay, decay in ((int(0.11 * RATE), 0.30), (int(0.19 * RATE), 0.22), (int(0.31 * RATE), 0.14)):
        if delay <= 0:
            continue
        for i in range(delay, total):
            value = buf[i] + int(decay * buf[i - delay])
            buf[i] = max(-32768, min(32767, value))


def duck_and_mix(narration: array.array, music: array.array, music_gain_db: float = -14.0,
                 duck_db: float = -7.0) -> array.array:
    """Mix music under the narration, ducking the bed while the voice is present."""
    n = len(narration)
    out = array.array("h", bytes(n * 2))
    gain = 10.0 ** (music_gain_db / 20.0)
    duck = 10.0 ** (duck_db / 20.0)
    envelope = 1.0
    # ~40 ms smoothing at 24 kHz
    coeff = 0.0011
    for i in range(n):
        target = duck if abs(narration[i]) > 1200 else 1.0
        envelope += (target - envelope) * coeff
        m = int(music[i] * gain * envelope) if i < len(music) else 0
        value = narration[i] + m
        out[i] = max(-32768, min(32767, value))
    return out


def prepare_music_file(path: Path, seconds: float, tmp: Path) -> array.array:
    """Load an external music file as 24 kHz mono for the given duration (via ffmpeg)."""
    tmp.parent.mkdir(parents=True, exist_ok=True)
    completed = subprocess.run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-i", str(path),
                                "-ac", "1", "-ar", str(RATE), "-t", f"{seconds:.3f}", str(tmp)],
                               capture_output=True, text=True)
    if completed.returncode != 0:
        raise AssembleError(f"music transcode failed: {completed.stderr.strip()[-300:]}")
    data = read_mono_24k(tmp)
    if len(data) < int(seconds * RATE):
        data.extend(array.array("h", bytes((int(seconds * RATE) - len(data)) * 2)))
    return data[: int(seconds * RATE)]


def _script_for(doc: dict, section: dict) -> dict:
    script = doc.get("beats") or {}
    entry = script.get(section["role"])
    if entry is None:
        raise AssembleError(f"script has no narration for beat {section['role']!r}")
    if isinstance(entry, str):
        return {"text": entry}
    return entry


def check(plan: dict, script: dict) -> list[str]:
    problems = []
    beats = script.get("beats") or {}
    for section in plan.get("sections") or []:
        role = section["role"]
        if role not in beats:
            problems.append(f"beat {role!r} has no narration")
    return problems


def build(plan_path: Path, script_path: Path, composition: Path, out_dir: Path, title: str,
          citations_path: Path | None, voice: str, fps: int, width: int, height: int,
          allow_silent: bool, audio_tools: str | None, reuse_picture: bool = False,
          music_path: str | None = None, music_bed: bool = True, music_gain_db: float = -14.0,
          duck_db: float = -7.0) -> dict:
    plan = load_json(plan_path)
    script = load_json(script_path)
    if plan.get("schema") != "vrooli.video.episode-plan/v1":
        raise AssembleError("plan is not an episode plan (vrooli.video.episode-plan/v1)")
    problems = check(plan, script)
    if problems and not allow_silent:
        raise AssembleError("script is incomplete: " + "; ".join(problems))

    out_dir.mkdir(parents=True, exist_ok=True)
    voice_dir = out_dir / "voice"
    runtime = float(plan["runtime_seconds"]["target"])

    segments: list[tuple[Path, float]] = []
    beat_report = []
    for section in plan["sections"]:
        role = section["role"]
        entry = _script_for(script, section)
        text = (entry.get("text") or "").strip()
        start = float(section["start_seconds"])
        window = float(section["duration_seconds"])
        if not text:
            beat_report.append({"role": role, "start": start, "window": window, "narration": 0.0, "silent": True})
            continue
        seg = voice_dir / f"{role}.wav"
        synth(text, entry.get("voice", voice), seg, entry.get("emotion"), audio_tools, entry.get("speed"))
        rate, _, frames = wav_info(seg)
        duration = frames / rate
        segments.append((seg, start))
        beat_report.append({"role": role, "start": start, "window": round(window, 2),
                            "narration": round(duration, 2), "overflow": round(max(0.0, duration - window), 2),
                            "silent": False})

    narration_buf = mix_timeline(segments, runtime + 1.0)
    narration = out_dir / "narration.wav"
    write_wav(narration, narration_buf)

    audio_path = narration
    music_meta: dict[str, Any] = {"enabled": False}
    if music_path:
        music = prepare_music_file(Path(music_path), runtime + 1.0, out_dir / "music-24k.wav")
        music_meta = {"enabled": True, "source": str(music_path), "gain_db": music_gain_db, "duck_db": duck_db}
    elif music_bed:
        music = synth_music_bed(runtime + 1.0)
        music_meta = {"enabled": True, "source": "procedural-bed", "key": "A minor i-VI-III-VII",
                      "gain_db": music_gain_db, "duck_db": duck_db}
    else:
        music = None
    if music is not None:
        audio_path = out_dir / "mix.wav"
        write_wav(audio_path, duck_and_mix(narration_buf, music, music_gain_db, duck_db))

    picture = out_dir / "picture"
    picture_mp4 = picture / "silent.mp4"
    if reuse_picture and picture_mp4.exists():
        pass  # keep the existing audited picture; only the audio is rebuilt
    else:
        if picture.exists():
            shutil.rmtree(picture)  # html_film refuses a non-empty output directory
        render = subprocess.run([sys.executable, str(HTML_FILM), "render", str(composition),
                                 "--out", str(picture), "--duration", f"{runtime:.3f}", "--fps", str(fps),
                                 "--width", str(width), "--height", str(height), "--title", title, "--audit"],
                                capture_output=True, text=True)
        if render.returncode != 0:
            raise AssembleError(f"picture render failed: {render.stderr.strip()[-400:]}")

    master = out_dir / "master.mp4"
    mux = subprocess.run(["ffmpeg", "-nostdin", "-y", "-v", "error",
                          "-i", str(picture_mp4), "-i", str(audio_path),
                          "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k",
                          "-t", f"{runtime:.3f}", "-movflags", "+faststart", str(master)],
                         capture_output=True, text=True)
    if mux.returncode != 0:
        raise AssembleError(f"mux failed: {mux.stderr.strip()[-400:]}")

    citations = []
    if citations_path and citations_path.exists():
        doc = load_json(citations_path)
        citations = doc.get("claims") or (doc if isinstance(doc, list) else [])
    else:
        citations = plan.get("claims") or []
    uncited = [c for c in citations if c.get("text") and not (c.get("citation") or "").strip()]
    companion = out_dir / "citations.json"
    companion.write_text(json.dumps({
        "schema": "vrooli.video.citations/v1",
        "film": title,
        "topic": plan.get("topic", ""),
        "claims": citations,
        "uncited": len(uncited),
    }, indent=2), encoding="utf-8")

    receipt = {
        "schema": SCHEMA,
        "title": title,
        "runtime_seconds": runtime,
        "fps": fps, "width": width, "height": height,
        "voice": voice,
        "picture": {"file": picture_mp4.name, "sha256": sha256_file(picture_mp4)},
        "narration": {"file": narration.name, "sha256": sha256_file(narration)},
        "music": music_meta,
        "audio": {"file": audio_path.name, "sha256": sha256_file(audio_path)},
        "master": {"file": master.name, "sha256": sha256_file(master), "bytes": master.stat().st_size},
        "beats": beat_report,
        "citations": {"file": companion.name, "count": len(citations), "uncited": len(uncited)},
        "note": "Silent picture master is stream-copied; narration is placed at the plan's beat offsets and the "
                "music bed is ducked under the voice. A receipt proves reproducibility, not aesthetic quality.",
    }
    (out_dir / "build-receipt.json").write_text(json.dumps(receipt, indent=2), encoding="utf-8")
    return receipt


def cmd_scaffold_script(args) -> int:
    plan = load_json(Path(args.plan))
    beats = {}
    for section in plan.get("sections", []):
        beats[section["role"]] = {
            "text": "",
            "voice": args.voice,
            "emotion": args.emotion,
            "note": f"~{section['narration_words']} words for a {section['duration_seconds']:.0f}s beat",
        }
    doc = {"schema": "vrooli.video.episode-script/v1", "topic": plan.get("topic", ""),
           "voice": args.voice, "beats": beats}
    Path(args.out).write_text(json.dumps(doc, indent=2), encoding="utf-8")
    print(f"wrote {args.out} ({len(beats)} beats)")
    return 0


def cmd_check(args) -> int:
    plan = load_json(Path(args.plan))
    script = load_json(Path(args.script))
    problems = check(plan, script)
    if args.json:
        print(json.dumps({"ok": not problems, "problems": problems}, indent=2))
        return 1 if problems else 0
    if problems:
        print("FAIL: " + "; ".join(problems))
        return 1
    print(f"ok: {len(plan['sections'])} beats all scripted")
    return 0


def cmd_build(args) -> int:
    receipt = build(Path(args.plan), Path(args.script), Path(args.composition), Path(args.out), args.title,
                    Path(args.citations) if args.citations else None, args.voice, args.fps, args.width,
                    args.height, args.allow_silent, args.audio_tools, args.reuse_picture,
                    args.music, not args.no_music_bed, args.music_gain_db, args.duck_db)
    overflows = [b for b in receipt["beats"] if b.get("overflow", 0) > 0.5]
    if args.json:
        print(json.dumps(receipt, indent=2))
    else:
        print(f"master: {Path(args.out) / receipt['master']['file']} "
              f"({receipt['master']['bytes']} bytes, sha256 {receipt['master']['sha256'][:12]}…)")
        print(f"citations: {receipt['citations']['count']} ({receipt['citations']['uncited']} uncited)")
        for beat in receipt["beats"]:
            tag = "SILENT" if beat.get("silent") else (f"over +{beat['overflow']}s" if beat.get("overflow", 0) > 0.5 else "ok")
            print(f"  {beat['role']:<20} start {beat['start']:>5.0f}s window {beat['window']:>5.1f}s "
                  f"narration {beat['narration']:>5.1f}s  {tag}")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_scaffold = sub.add_parser("scaffold-script", help="Write a script skeleton with one slot per beat")
    p_scaffold.add_argument("--plan", required=True)
    p_scaffold.add_argument("--out", required=True)
    p_scaffold.add_argument("--voice", default="voice.neutral.default")
    p_scaffold.add_argument("--emotion", default=None)
    p_scaffold.set_defaults(func=cmd_scaffold_script)

    p_check = sub.add_parser("check", help="Verify the script covers every beat")
    p_check.add_argument("--plan", required=True)
    p_check.add_argument("--script", required=True)
    p_check.add_argument("--json", action="store_true")
    p_check.set_defaults(func=cmd_check)

    p_build = sub.add_parser("build", help="Synthesize, render and mux a narrated master")
    p_build.add_argument("--plan", required=True)
    p_build.add_argument("--script", required=True)
    p_build.add_argument("--composition", required=True)
    p_build.add_argument("--out", required=True)
    p_build.add_argument("--title", required=True)
    p_build.add_argument("--citations", default=None)
    p_build.add_argument("--voice", default="voice.neutral.default")
    p_build.add_argument("--fps", type=int, default=30)
    p_build.add_argument("--width", type=int, default=1920)
    p_build.add_argument("--height", type=int, default=1080)
    p_build.add_argument("--audio-tools", default=None)
    p_build.add_argument("--allow-silent", action="store_true")
    p_build.add_argument("--reuse-picture", action="store_true",
                         help="Reuse an existing audited picture/silent.mp4 (rebuild only the audio and mux)")
    p_build.add_argument("--music", default=None, help="External music track to duck under the narration")
    p_build.add_argument("--no-music-bed", action="store_true",
                         help="Disable the procedural ambient bed (a bed is added by default)")
    p_build.add_argument("--music-gain-db", type=float, default=-14.0)
    p_build.add_argument("--duck-db", type=float, default=-7.0)
    p_build.add_argument("--json", action="store_true")
    p_build.set_defaults(func=cmd_build)

    args = parser.parse_args()
    try:
        return args.func(args)
    except AssembleError as error:
        print(f"error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
