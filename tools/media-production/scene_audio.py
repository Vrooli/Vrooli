#!/usr/bin/env python3
"""Render an editable scene audio package from aligned narration and separate tracks."""

import argparse
from datetime import datetime, timezone
import json
import math
from pathlib import Path
import subprocess
import tempfile
import time
import wave

from episode import file_hash

SCHEMA = "vrooli.media.scene-audio/v1"
ROOT = Path(__file__).resolve().parents[2]
CRAFT_AUDIO = ROOT / "templates" / "video" / "craft" / "audio"


def _craft_audio():
    try:
        mixes = json.loads((CRAFT_AUDIO / "mix.json").read_text())
        targets = json.loads((CRAFT_AUDIO / "targets.json").read_text())
        destination = targets.get("default", "short_form")
        target = targets["destinations"][destination]
        return mixes, target
    except Exception:
        return {}, {"integrated_lufs": -14, "true_peak_dbtp": -1.5, "tolerance_lu": 1}


CRAFT_MIX, CRAFT_TARGET = _craft_audio()
RATE = int((CRAFT_MIX.get("master") or {}).get("sample_rate") or 48000)
ROLES = {"game", "music", "effects", "ambience"}
AMBIENCE = {
    "wind": ("anoisesrc=color=brown:amplitude=.45", "highpass=f=55,lowpass=f=420", .28),
    "fan": ("anoisesrc=color=pink:amplitude=.30", "highpass=f=50,lowpass=f=850", .16),
}


def frames(seconds):
    if isinstance(seconds, bool) or not isinstance(seconds, (int, float)) or not math.isfinite(seconds) or seconds < 0:
        raise ValueError(f"Invalid time: {seconds!r}")
    return round(seconds * RATE)


def source_path(root, relative):
    path = Path(relative)
    if path.is_absolute():
        raise ValueError(f"Use a path relative to its recipe: {path}")
    return (root / path).resolve(strict=True)


def ffmpeg(args, output):
    subprocess.run([
        "ffmpeg", "-nostdin", "-v", "error", "-filter_threads", "1", "-filter_complex_threads", "1",
        *args, "-ar", str(RATE), "-ac", "2", "-c:a", "pcm_s24le",
        str(output),
    ], check=True, timeout=180)


def conform(samples):
    return f"apad=whole_len={samples},atrim=end_sample={samples}"


def delay(samples):
    return f"adelay={samples}S:all=1"


def validate_scene_wav(path, total, role):
    message = f"Scene audio {role} waveform must contain {total} stereo PCM frames at {RATE} Hz"
    try:
        with wave.open(str(path), "rb") as audio:
            if (audio.getnframes(), audio.getnchannels(), audio.getframerate()) != (total, 2, RATE):
                raise ValueError(message)
            audio.setpos(total - 1)
            # Header counts alone cannot tell whether the last frame exists
            # or the data chunk ends with a partial extra frame.
            if len(audio.readframes(2)) != 2 * audio.getsampwidth():
                raise ValueError(f"{message} with an intact frame boundary")
    except (EOFError, wave.Error) as error:
        raise ValueError(message) from error


def ambience_source(preset, seed, samples, width, movement):
    source, filters, frequency = AMBIENCE[preset]

    def noise(channel_seed):
        return f"{source}:seed={channel_seed}:sample_rate={RATE}:d={samples / RATE:.9f},{filters}"

    graph = noise(seed)
    if width:
        side = noise(seed ^ 0x9E3779B9)
        middle_gain = math.sqrt(.5)
        side_gain = middle_gain * width
        graph = (f"{graph}[middle];{side}[side];[middle][side]amerge=inputs=2,"
                 f"pan=stereo|c0={middle_gain}*c0+{side_gain}*c1|c1={middle_gain}*c0-{side_gain}*c1")
    if movement:
        graph += f",tremolo=f={frequency}:d={movement}"
    return graph


def validate_dialogue(beats, total):
    if not beats:
        raise ValueError("A scene needs at least one aligned line")
    layout = []
    identifiers = set()
    previous = 0
    for beat in beats:
        line = beat["id"]
        if not isinstance(line, str) or not line or line in identifiers:
            raise ValueError(f"Scene dialogue needs distinct line IDs: {line!r}")
        identifiers.add(line)
        offset, length = frames(beat["at"]), frames(beat["duration"])
        if not length or offset < previous or offset + length > total:
            raise ValueError(f"Aligned line overlaps or exceeds the scene at {line!r}")
        previous = offset + length
        if "until" in beat and not previous <= frames(beat["until"]) <= total:
            raise ValueError(f"Aligned line exceeds its picture window at {line!r}")
        layout.append((offset, length))

        cue_end = 0
        caption_words = []
        for cue in beat["cues"]:
            try:
                start, end = frames(cue["start"]), frames(cue["end"])
            except ValueError as error:
                raise ValueError(f"Caption timing is invalid at {line!r}") from error
            if not cue_end <= cue["start"] < cue["end"] <= beat["duration"] or start == end:
                raise ValueError(f"Caption timing overlaps or exceeds its spoken line at {line!r}")
            cue_end = cue["end"]
            words = cue["text"].split()
            if not words:
                raise ValueError(f"Caption text is empty at {line!r}")
            caption_words.extend(words)
        if not caption_words or caption_words != beat["text"].split():
            raise ValueError(f"Captions differ from the approved narration at {line!r}")
    return layout


def make_dialogue(beats_path, output, total):
    beats = json.loads(beats_path.read_text())
    layout = validate_dialogue(beats, total)
    inputs = []
    filters = []
    for index, (beat, (offset, length)) in enumerate(zip(beats, layout, strict=True)):
        path = source_path(beats_path.parent, beat["audio"])
        if "sha256" in beat and file_hash(path) != beat["sha256"]:
            raise ValueError(f"Aligned audio differs from its receipt at {beat['id']!r}")
        with wave.open(str(path), "rb") as audio:
            if frames(audio.getnframes() / audio.getframerate()) != length:
                raise ValueError(f"Aligned audio duration differs at {beat['id']!r}")
        inputs.extend(["-i", str(path)])
        filters.append(f"[{index}:a]aresample={RATE},aformat=channel_layouts=stereo,"
                       f"atrim=end_sample={length},{delay(offset)}[line{index}]")
    labels = "".join(f"[line{index}]" for index in range(len(beats)))
    filters.append(f"{labels}amix=inputs={len(beats)}:normalize=0,{conform(total)}[dry]")
    ffmpeg([*inputs, "-filter_complex", ";".join(filters), "-map", "[dry]"], output)
    return beats


def make_stem(role, track, root, total, output):
    gain = track.get("gain_db", 0)
    if isinstance(gain, bool) or not isinstance(gain, (int, float)) or not -80 <= gain <= 12:
        raise ValueError(f"Invalid gain for {role}")
    provenance = track["provenance"].strip()
    if not provenance:
        raise ValueError(f"Missing source or usage note for {role}")
    at = frames(track.get("at", 0))
    length = frames(track["duration"]) if "duration" in track else total - at
    if not 0 < length <= total - at:
        raise ValueError(f"Track exceeds the scene at {role}")
    fade_in, fade_out = (frames(track.get(key, 0)) for key in ("fade_in", "fade_out"))
    if fade_in + fade_out > length:
        raise ValueError(f"Fades overlap at {role}")

    identity = {}
    if "procedural" in track:
        preset = track["procedural"]
        seed = track["seed"]
        if role != "ambience" or "file" in track or "in" in track or preset not in AMBIENCE:
            raise ValueError("Procedural fan and wind are available as ambience")
        if type(seed) is not int or not 0 <= seed < 2**32:
            raise ValueError("Procedural ambience requires an unsigned 32-bit seed")
        controls = {}
        for name in ("stereo_width", "movement"):
            if name in track:
                value = track[name]
                if isinstance(value, bool) or not isinstance(value, (float, int)) or not 0 <= value <= 1:
                    raise ValueError(f"{name} must be between zero and one for procedural ambience")
                controls[name] = value
        graph = ambience_source(preset, seed, length, controls.get("stereo_width", 0), controls.get("movement", 0))
        inputs = ["-f", "lavfi", "-i", graph]
        identity.update(procedural=preset, seed=seed)
        identity.update(controls)
    else:
        if "stereo_width" in track or "movement" in track:
            raise ValueError("Stereo width and movement require procedural ambience")
        source = source_path(root, track["file"])
        inputs = ["-i", str(source)]
        identity.update(file=track["file"], sha256=file_hash(source))
    start = frames(track.get("in", 0))
    filters = [f"aresample={RATE}", "aformat=channel_layouts=stereo",
               f"atrim=start_sample={start}:end_sample={start + length}", "asetpts=PTS-STARTPTS",
               conform(length), f"volume={gain}dB"]
    if fade_in:
        filters.append(f"afade=t=in:ss=0:ns={fade_in}")
    if fade_out:
        filters.append(f"afade=t=out:ss={length-fade_out}:ns={fade_out}")
    filters.extend([delay(at), conform(total)])
    ffmpeg([*inputs, "-map", "0:a:0", "-af", ",".join(filters)], output)
    return dict(file=output.name, sha256=file_hash(output), source=identity, provenance=provenance)


def _loudnorm_target():
    voice = CRAFT_MIX.get("voice") or {}
    normalization = CRAFT_MIX.get("normalization") or {}
    target_lufs = float(CRAFT_TARGET.get("integrated_lufs", -14))
    true_peak = float(voice.get("limiter_ceiling_dbtp", normalization.get("limiter_ceiling_dbtp", -1.5)))
    return target_lufs, true_peak, 7.0


def _measure_loudnorm(path, target_lufs, true_peak, lra):
    completed = subprocess.run([
        "ffmpeg", "-nostats", "-hide_banner", "-i", str(path),
        "-af", f"loudnorm=I={target_lufs}:TP={true_peak}:LRA={lra}:print_format=json",
        "-f", "null", "-",
    ], capture_output=True, text=True, timeout=180)
    if completed.returncode:
        raise ValueError(completed.stderr.strip()[-500:] or "loudness analysis failed")
    start = completed.stderr.rfind("{")
    end = completed.stderr.rfind("}")
    if start < 0 or end < start:
        raise ValueError("loudness analysis produced no JSON report")
    return json.loads(completed.stderr[start:end + 1])


def mix(stems, output, total):
    inputs = [item for path in stems for item in ("-i", str(path))]
    high_pass = int((CRAFT_MIX.get("voice") or {}).get("high_pass_hz", 100))
    tracks = [f"[0:a]highpass=f={high_pass}[dialogue]"]
    label = "[dialogue]"
    if len(stems) > 1:
        bed = "".join(f"[{index}:a]" for index in range(1, len(stems)))
        tracks.extend([
            f"{bed}amix=inputs={len(stems)-1}:normalize=0[bed]",
            "[dialogue]asplit[voice][detector]",
            "[bed][detector]sidechaincompress=threshold=.045:ratio=4:attack=18:release=240[ducked]",
            "[voice][ducked]amix=inputs=2:normalize=0[blend]",
        ])
        label = "[blend]"
    tracks.append(f"{label}aresample={RATE},{conform(total)}[mix]")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".scene-mix-", dir=output.parent) as scratch:
        raw = Path(scratch) / "blend.wav"
        ffmpeg([*inputs, "-filter_complex", ";".join(tracks), "-map", "[mix]"], raw)
        target_lufs, true_peak, lra = _loudnorm_target()
        measured = _measure_loudnorm(raw, target_lufs, true_peak, lra)
        # Two-pass loudness normalisation with linear=true: measure the whole
        # file, then apply one static correction and a true-peak limit.
        second = (
            f"loudnorm=I={target_lufs}:TP={true_peak}:LRA={lra}"
            f":measured_I={measured.get('input_i', target_lufs)}"
            f":measured_LRA={measured.get('input_lra', lra)}"
            f":measured_TP={measured.get('input_tp', true_peak)}"
            f":measured_thresh={measured.get('input_thresh', target_lufs)}"
            f":offset={measured.get('target_offset', 0)}:linear=true,"
            f"aresample={RATE},{conform(total)}"
        )
        subprocess.run([
            "ffmpeg", "-nostdin", "-v", "error", "-i", str(raw),
            "-af", second, "-ar", str(RATE), "-ac", "2", "-c:a", "pcm_s24le", str(output),
        ], check=True, timeout=180)


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def render(recipe, output):
    started_at, clock = utc_now(), time.monotonic()
    spec = json.loads(recipe.read_text())
    if spec["schema"] != SCHEMA:
        raise ValueError("Unsupported scene audio recipe")
    total = frames(spec["duration"])
    if not total:
        raise ValueError("A scene duration must be positive")
    tracks = spec.get("tracks", {})
    if tracks.keys() - ROLES:
        raise ValueError(f"Unknown scene track: {sorted(tracks.keys() - ROLES)}")
    beats_path = source_path(recipe.parent, spec["beats"])
    if output.exists():
        raise FileExistsError(f"Scene output already exists: {output}")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".scene-audio-", dir=output.parent) as scratch:
        stage = Path(scratch) / "scene"
        stage.mkdir()
        dialogue = stage / "dialogue.wav"
        beats = make_dialogue(beats_path, dialogue, total)
        stems = {"dialogue": dict(file=dialogue.name, sha256=file_hash(dialogue))}
        for role, track in tracks.items():
            stems[role] = make_stem(role, track, recipe.parent, total, stage / f"{role}.wav")
        for role, stem in stems.items():
            validate_scene_wav(stage / stem["file"], total, role)
        master = stage / "mix.wav"
        mix([stage / item["file"] for item in stems.values()], master, total)
        validate_scene_wav(master, total, "master")
        receipt = dict(schema=SCHEMA, sample_rate=RATE, frames=total, recipe_sha256=file_hash(recipe),
                       alignment_sha256=file_hash(beats_path), dialogue=beats, stems=stems,
                       master=dict(file=master.name, sha256=file_hash(master)),
                       render=dict(tool="media-production/scene_audio.py", started_at=started_at,
                                   finished_at=utc_now(), wall_s=round(time.monotonic() - clock, 3),
                                   output_seconds=total / RATE, outputs=[master.name]))
        (stage / "mix.json").write_text(json.dumps(receipt, indent=2) + "\n")
        stage.rename(output)
    return receipt


def load_master(receipt_path, duration):
    receipt = json.loads(receipt_path.read_text())
    total = frames(duration)
    if (receipt["schema"] != SCHEMA or receipt["sample_rate"] != RATE
            or receipt["frames"] != total or not total):
        raise ValueError("Scene audio receipt does not match the picture duration")
    validate_dialogue(receipt["dialogue"], total)
    master = source_path(receipt_path.parent, receipt["master"]["file"])
    if file_hash(master) != receipt["master"]["sha256"]:
        raise ValueError("Scene audio master differs from its receipt")
    validate_scene_wav(master, total, "master")
    return master, receipt["dialogue"]


def rebuild_master(receipt_path, output):
    receipt = json.loads(receipt_path.read_text())
    total = receipt["frames"]
    if (receipt["schema"] != SCHEMA or receipt["sample_rate"] != RATE
            or type(total) is not int or total <= 0):
        raise ValueError("Invalid scene audio receipt")
    stems = receipt["stems"]
    if "dialogue" not in stems or stems.keys() - ROLES - {"dialogue"}:
        raise ValueError("Invalid scene audio stems")
    paths = []
    for role in ["dialogue", *(role for role in stems if role != "dialogue")]:
        entry = stems[role]
        path = source_path(receipt_path.parent, entry["file"])
        if file_hash(path) != entry["sha256"]:
            raise ValueError(f"Scene audio stem differs from its receipt: {role}")
        validate_scene_wav(path, total, role)
        paths.append(path)
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".scene-rebuild-", dir=output.parent) as scratch:
        rebuilt = Path(scratch) / "mix.wav"
        mix(paths, rebuilt, total)
        validate_scene_wav(rebuilt, total, "master")
        if file_hash(rebuilt) != receipt["master"]["sha256"]:
            raise ValueError("Reconstructed master differs from its receipt")
        output.hardlink_to(rebuilt)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("recipe", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--rebuild-master", action="store_true", help="Reconstruct one WAV from the stems named in a mix receipt")
    args = parser.parse_args()
    if args.rebuild_master:
        rebuild_master(args.recipe, args.output)
    else:
        render(args.recipe, args.output)
