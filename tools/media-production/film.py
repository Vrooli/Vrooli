#!/usr/bin/env python3
"""The film-folder contract: manifest, lint, stems, swappable audio and re-render.

A film is a folder with immutable source, derived audio, sidecar text, a silent
picture master, a manifest and deliveries. Swapping music or a voice stem
re-renders the mix and re-muxes with `-c:v copy`, so the picture is never
re-encoded and every untouched stem keeps its hash.

Folder layout, naming patterns, stem roles and write rules live in
`templates/video/craft/film/{folder,stems}.json`; checks live in
`packages/video-floors`.
"""
from __future__ import annotations

import argparse
import array
import datetime as dt
import hashlib
import json
import math
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CRAFT_DIR = ROOT / "templates" / "video" / "craft"
FLOORS_CLI = ROOT / "packages" / "video-floors" / "bin" / "rules.mjs"
PICTURE_KINDS = {"clean", "textless", "captioned"}


class FilmError(Exception):
    pass


def load_json(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def write_json(path: Path, value) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    tmp.replace(path)


def craft(rel: str):
    return load_json(CRAFT_DIR / rel)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def run(cmd: list[str], *, capture=False, check=True):
    completed = subprocess.run([str(part) for part in cmd], capture_output=capture, text=True)
    if check and completed.returncode:
        detail = (completed.stderr or completed.stdout or "").strip()
        raise FilmError(f"{Path(str(cmd[0])).name} failed ({completed.returncode}): {detail[:800]}")
    return completed


def probe(path: Path) -> dict:
    completed = run(
        ["ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", str(path)],
        capture=True,
    )
    return json.loads(completed.stdout or "{}")


def video_stream(meta: dict) -> dict:
    return next((s for s in meta.get("streams", []) if s.get("codec_type") == "video" and not s.get("disposition", {}).get("attached_pic")), {})


def audio_streams(meta: dict) -> list[dict]:
    return [s for s in meta.get("streams", []) if s.get("codec_type") == "audio"]


def media_duration(path: Path) -> float:
    meta = probe(path)
    fmt = meta.get("format", {})
    try:
        return float(fmt.get("duration"))
    except (TypeError, ValueError):
        streams = meta.get("streams", [])
        return max((float(s.get("duration") or 0) for s in streams), default=0.0)


def frame_rate(value: str | None) -> float:
    if not value:
        return 0.0
    if "/" in str(value):
        a, b = str(value).split("/", 1)
        try:
            return float(a) / float(b) if float(b) else 0.0
        except ValueError:
            return 0.0
    try:
        return float(value)
    except ValueError:
        return 0.0


def video_stream_hash(path: Path) -> str:
    """Hash the encoded video stream without depending on the audio container."""
    try:
        completed = run(
            ["ffmpeg", "-v", "error", "-i", str(path), "-map", "0:v:0", "-c", "copy", "-f", "streamhash", "-hash", "sha256", "-"],
            capture=True,
        )
        return (completed.stdout or "").strip()
    except FilmError:
        completed = run(
            ["ffmpeg", "-v", "error", "-i", str(path), "-map", "0:v:0", "-f", "md5", "-"],
            capture=True,
        )
        return (completed.stdout or "").strip()


def validate_manifest(manifest: dict) -> list[str]:
    issues = []
    if manifest.get("schema") != "vrooli.media.film/v1":
        issues.append("manifest.schema must be vrooli.media.film/v1")
    if not re.fullmatch(r"[a-z0-9][a-z0-9._-]*", str(manifest.get("id", ""))):
        issues.append("manifest.id must be a lowercase legal-charset slug")
    if not re.fullmatch(r"v[0-9]{3}", str(manifest.get("version", ""))):
        issues.append("manifest.version must match v###")
    tb = manifest.get("timebase") or {}
    for key in ("fps", "width", "height", "duration_frames"):
        if key not in tb:
            issues.append(f"manifest.timebase.{key} is required")
    if tb.get("width") and tb["width"] % 4:
        issues.append("manifest.timebase.width must be divisible by 4")
    if tb.get("height") and tb["height"] % 4:
        issues.append("manifest.timebase.height must be divisible by 4")
    audio = manifest.get("audio") or {}
    if audio.get("sample_rate") != 48000:
        issues.append("manifest.audio.sample_rate must be 48000")
    if audio.get("bit_depth") != 24:
        issues.append("manifest.audio.bit_depth must be 24")
    picture = manifest.get("picture") or {}
    if not isinstance(picture.get("master"), str):
        issues.append("manifest.picture.master must be a string")
    if not isinstance(manifest.get("stems"), list):
        issues.append("manifest.stems must be a list")
    if not isinstance(manifest.get("cues"), list):
        issues.append("manifest.cues must be a list")
    delivery = manifest.get("delivery") or {}
    for key in ("destination", "language"):
        if not delivery.get(key):
            issues.append(f"manifest.delivery.{key} is required")
    if not isinstance(manifest.get("outputs"), list):
        issues.append("manifest.outputs must be a list")
    return issues


def manifest_path(film_dir: Path) -> Path:
    return film_dir / "film.manifest.json"


def read_manifest(film_dir: Path) -> dict:
    path = manifest_path(film_dir)
    if not path.is_file():
        raise FilmError(f"missing {path}; run `film.py init` first")
    return load_json(path)


def seal(film_dir: Path, manifest: dict | None = None) -> dict:
    manifest = manifest or read_manifest(film_dir)
    roots = ["10_source", "20_audio", "30_text", "40_timeline", "50_picture"]
    files = []
    for root in roots:
        base = film_dir / root
        if not base.is_dir():
            continue
        files.extend(p for p in base.rglob("*") if p.is_file())
    files.sort()
    lines = [f"{sha256(path)}  {path.relative_to(film_dir).as_posix()}" for path in files]
    (film_dir / "checksums.sha256").write_text("\n".join(lines) + ("\n" if lines else ""), encoding="utf-8")
    manifest["sealed_at"] = utc_now()
    manifest["sealed_files"] = len(lines)
    write_json(manifest_path(film_dir), manifest)
    return {"sealed_files": len(lines), "checksums": "checksums.sha256"}


def verify_checksums(film_dir: Path) -> dict:
    checksum_file = film_dir / "checksums.sha256"
    issues = []
    entries = {}
    if not checksum_file.is_file():
        return {"entries": 0, "issues": ["checksums.sha256 is missing"]}
    for number, line in enumerate(checksum_file.read_text(encoding="utf-8").splitlines(), 1):
        line = line.strip()
        if not line:
            continue
        parts = line.split(None, 1)
        if len(parts) != 2:
            issues.append(f"checksums.sha256:{number}: malformed line")
            continue
        digest, relative = parts[0], parts[1].strip()
        entries[relative] = digest
        path = film_dir / relative
        if not path.is_file():
            issues.append(f"sealed file missing: {relative}")
        elif sha256(path) != digest:
            issues.append(f"hash mismatch: {relative}")
    sealed_dirs = {"10_source", "20_audio", "30_text", "40_timeline", "50_picture"}
    current = set()
    for root in sealed_dirs:
        base = film_dir / root
        if base.is_dir():
            current.update(path.relative_to(film_dir).as_posix() for path in base.rglob("*") if path.is_file())
    for extra in sorted(current - set(entries)):
        issues.append(f"unsealed file: {extra}")
    return {"entries": len(entries), "files": len(current), "issues": issues}


def evaluate_video_floors(payload: dict, domains: list[str] | None = None, rules: list[str] | None = None) -> dict:
    with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as temp:
        json.dump(payload, temp)
        temp_path = Path(temp.name)
    try:
        cmd = ["node", str(FLOORS_CLI), "evaluate", "--input", str(temp_path), "--json", "--no-fail"]
        if rules:
            cmd += ["--rules", ",".join(rules)]
        elif domains:
            cmd += ["--domain", ",".join(domains)]
        completed = run(cmd, capture=True)
        return json.loads(completed.stdout)
    finally:
        temp_path.unlink(missing_ok=True)


def conform_audio(source: Path, target: Path, duration: float, loop: bool) -> dict:
    if not source.is_file():
        raise FilmError(f"audio source not found: {source}")
    source_duration = media_duration(source)
    if not loop and source_duration + 0.03 < duration:
        raise FilmError(
            f"source {source.name} is {source_duration:.3f}s, shorter than picture {duration:.3f}s; pass --loop to loop it"
        )
    target.parent.mkdir(parents=True, exist_ok=True)
    cmd = ["ffmpeg", "-nostdin", "-y", "-v", "error"]
    if loop:
        cmd += ["-stream_loop", "-1"]
    cmd += ["-i", str(source), "-t", f"{duration:.6f}", "-ar", "48000", "-ac", "2", "-c:a", "pcm_s24le", str(target)]
    run(cmd)
    return {"file": target.name, "duration": duration, "source_duration": source_duration}


def decode_f32(path: Path):
    completed = subprocess.run(
        ["ffmpeg", "-v", "error", "-i", str(path), "-f", "f32le", "-ac", "2", "-ar", "48000", "-"],
        capture_output=True,
    )
    if completed.returncode:
        raise FilmError(f"decode audio failed for {path}: {completed.stderr.decode(errors='replace')[:400]}")
    raw = completed.stdout
    try:
        import numpy as np  # type: ignore
        return np.frombuffer(raw, dtype="<f4")
    except Exception:
        values = array.array("f")
        values.frombytes(raw)
        if sys.byteorder != "little":
            values.byteswap()
        return values


def compute_residual(film_dir: Path, manifest: dict) -> float | None:
    stems = manifest.get("stems") or []
    mix_rel = (manifest.get("audio") or {}).get("mix")
    if not stems or not mix_rel or not (film_dir / mix_rel).is_file():
        return None
    mix = decode_f32(film_dir / mix_rel)
    length = min(len(mix), *(len(decode_f32(film_dir / stem["file"])) for stem in stems))
    total = None
    for stem in stems:
        values = decode_f32(film_dir / stem["file"])[:length]
        gain = 10 ** (float(stem.get("gain_db", 0.0)) / 20.0)
        if total is None:
            try:
                total = values * gain
            except TypeError:
                total = array.array("f", (v * gain for v in values))
        else:
            try:
                total = total + values * gain
            except TypeError:
                total = array.array("f", (a + b * gain for a, b in zip(total, values)))
    if total is None:
        return None
    try:
        residual = total - mix[:length]
        peak = float(abs(residual).max()) if len(residual) else 0.0
    except Exception:
        peak = max((abs(a - b) for a, b in zip(total, mix[:length])), default=0.0)
    if peak <= 1e-12:
        return -200.0
    return round(20 * math.log10(peak), 2)


def build_film_payload(film_dir: Path, manifest: dict, probe_picture: bool = True) -> dict:
    paths = sorted(path.relative_to(film_dir).as_posix() for path in film_dir.rglob("*") if path.is_file())
    top_level = sorted(path.name for path in film_dir.iterdir() if path.is_dir())
    film = {
        "paths": paths,
        "top_level": top_level,
        "stems": [{"role": stem["role"], "file": stem["file"]} for stem in manifest.get("stems", [])],
    }
    residual = compute_residual(film_dir, manifest)
    if residual is not None:
        film["residual_dbfs"] = residual
    tb = manifest.get("timebase") or {}
    fps = float(tb.get("fps") or 24)
    picture_rel = (manifest.get("picture") or {}).get("master") or ""
    picture_path = film_dir / picture_rel if picture_rel else None
    if picture_path and picture_path.is_file():
        film["picture_duration_seconds"] = float(tb.get("duration_frames") or 0) / fps
        if probe_picture:
            meta = probe(picture_path)
            stream = video_stream(meta)
            film["probe"] = {
                "r_frame_rate": stream.get("r_frame_rate"),
                "avg_frame_rate": stream.get("avg_frame_rate"),
                "width": stream.get("width"),
                "height": stream.get("height"),
                "field_order": stream.get("field_order", "progressive"),
            }
    mix_rel = (manifest.get("audio") or {}).get("mix") or ""
    if mix_rel and (film_dir / mix_rel).is_file():
        film["audio_duration_seconds"] = media_duration(film_dir / mix_rel)
    payload = {"film": film}
    for candidate in ("30_text/layers.json", "30_text/overlays/layers.json"):
        text_path = film_dir / candidate
        if text_path.is_file():
            try:
                record = load_json(text_path)
            except Exception:
                break
            if isinstance(record, dict) and isinstance(record.get("text"), dict):
                payload["text"] = record["text"]
                break
    return payload


def measure_loudness(path: Path) -> dict:
    completed = subprocess.run(
        ["ffmpeg", "-nostats", "-hide_banner", "-i", str(path), "-map", "0:a:0", "-af", "ebur128=peak=true", "-f", "null", "-"],
        capture_output=True, text=True,
    )
    if completed.returncode:
        raise FilmError(f"loudness measurement failed: {completed.stderr.strip()[:400]}")
    stderr = completed.stderr
    summary = stderr[stderr.rfind("Summary:"):]
    integrated = re.search(r"I:\s*(-?[\d.]+)\s+LUFS", summary)
    peak = re.search(r"Peak:\s*(-?[\d.]+)\s+dBFS", summary[summary.find("True peak"):])
    if not integrated or not peak:
        raise FilmError("could not parse ebur128 summary")
    return {"integrated_lufs": float(integrated.group(1)), "true_peak_dbtp": float(peak.group(1))}


def next_version(version: str) -> str:
    match = re.fullmatch(r"v(\d{3})", version or "")
    if not match:
        return "v001"
    return f"v{int(match.group(1)) + 1:03d}"


def next_stem_version(manifest: dict, role: str) -> str:
    versions = [int(stem["version"][1:]) for stem in manifest.get("stems", []) if stem.get("role") == role and re.fullmatch(r"v\d{3}", stem.get("version", ""))]
    return f"v{(max(versions) + 1 if versions else 1):03d}"


def mix_stems(film_dir: Path, manifest: dict, output: Path) -> str:
    stems = manifest.get("stems") or []
    if not stems:
        raise FilmError("no stems in manifest; attach dialogue/music/effects stems first")
    duration = float((manifest.get("timebase") or {}).get("duration_frames") or 0) / float((manifest.get("timebase") or {}).get("fps") or 24)
    if duration <= 0:
        raise FilmError("manifest.timebase.duration_frames must be positive; attach the silent picture master first")
    inputs = []
    filters = []
    labels = []
    for index, stem in enumerate(stems):
        path = film_dir / stem["file"]
        if not path.is_file():
            raise FilmError(f"stem file missing: {stem['file']}")
        inputs += ["-i", str(path)]
        gain = float(stem.get("gain_db", 0.0))
        filters.append(f"[{index}:a]volume={gain}dB[a{index}]")
        labels.append(f"[a{index}]")
    if len(stems) == 1:
        filter_complex = f"[0:a]volume={float(stems[0].get('gain_db', 0.0))}dB[mix]"
    else:
        filter_complex = ";".join(filters) + ";" + "".join(labels) + f"amix=inputs={len(stems)}:normalize=0:duration=longest[mix]"
    output.parent.mkdir(parents=True, exist_ok=True)
    run(
        ["ffmpeg", "-nostdin", "-y", "-v", "error", *inputs, "-filter_complex", filter_complex,
         "-map", "[mix]", "-t", f"{duration:.6f}", "-ar", "48000", "-ac", "2", "-c:a", "pcm_s24le", str(output)]
    )
    return sha256(output)


def mux_delivery(film_dir: Path, manifest: dict, destination: str, mix_path: Path, version: str) -> dict:
    picture = film_dir / manifest["picture"]["master"]
    if not picture.is_file():
        raise FilmError(f"silent picture master missing: {manifest['picture']['master']}")
    duration = float(manifest["timebase"]["duration_frames"]) / float(manifest["timebase"]["fps"])
    lang = (manifest.get("delivery") or {}).get("language", "en")
    deliver_dir = film_dir / "60_deliver" / destination
    deliver_dir.mkdir(parents=True, exist_ok=True)
    archive = film_dir / "60_deliver" / "_archive" / version
    existing = [path for path in deliver_dir.iterdir() if path.is_file()] if deliver_dir.is_dir() else []
    for path in existing:
        archive.mkdir(parents=True, exist_ok=True)
        moved = archive / path.name
        old_rel = path.relative_to(film_dir).as_posix()
        shutil.move(str(path), moved)
        for output in manifest.get("outputs", []):
            if output.get("file") == old_rel:
                output["file"] = moved.relative_to(film_dir).as_posix()
                output["archived"] = True
    target = deliver_dir / f"{manifest['id']}_{destination}_{lang}_{version}.mp4"
    run(
        ["ffmpeg", "-nostdin", "-y", "-v", "error", "-i", str(picture), "-i", str(mix_path),
         "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "320k",
         "-t", f"{duration:.6f}", "-movflags", "+faststart", str(target)]
    )
    return {"file": target.relative_to(film_dir).as_posix(), "hash": sha256(target), "video_stream_hash": video_stream_hash(target), "archived": len(existing)}


def remix_and_deliver(film_dir: Path, manifest: dict, destination: str | None = None, *, baseline_stems: dict | None = None, reason: str = "") -> dict:
    destination = destination or (manifest.get("delivery") or {}).get("destination") or "short_form"
    manifest.setdefault("delivery", {})["destination"] = destination
    fps = float(manifest["timebase"]["fps"])
    duration = float(manifest["timebase"]["duration_frames"]) / fps
    version = next_version(manifest["version"])
    mix_rel = f"20_audio/mix/{manifest['id']}_{destination}_mix_{version}.wav"
    mix_hash = mix_stems(film_dir, manifest, film_dir / mix_rel)
    picture_hash_before = sha256(film_dir / manifest["picture"]["master"])
    delivery = mux_delivery(film_dir, manifest, destination, film_dir / mix_rel, version)
    picture_hash_after = sha256(film_dir / manifest["picture"]["master"])
    if picture_hash_before != picture_hash_after:
        raise FilmError("silent picture master hash changed during audio swap")
    if manifest["picture"].get("hash") and picture_hash_before != manifest["picture"]["hash"]:
        raise FilmError("silent picture master does not match manifest.picture.hash")
    picture_stream = video_stream_hash(film_dir / manifest["picture"]["master"])
    if delivery["video_stream_hash"] != picture_stream:
        raise FilmError("delivery video stream hash differs from silent picture master; picture was not stream-copied")
    if baseline_stems:
        for role, digest in baseline_stems.items():
            stems = [stem for stem in manifest["stems"] if stem["role"] == role]
            if not stems:
                continue
            current = sha256(film_dir / stems[0]["file"])
            if current != digest:
                raise FilmError(f"untouched stem {role} changed bytes during swap")
    manifest["version"] = version
    manifest["audio"].update({
        "mix": mix_rel,
        "mix_version": version,
        "mix_hash": mix_hash,
        "duration_seconds": duration,
    })
    manifest["delivery"]["current"] = delivery["file"]
    output = {
        "version": version,
        "destination": destination,
        "file": delivery["file"],
        "hash": delivery["hash"],
        "video_stream_hash": delivery["video_stream_hash"],
        "mix": mix_rel,
        "mix_hash": mix_hash,
        "picture_hash": picture_hash_after,
        "reason": reason,
        "created_at": utc_now(),
    }
    manifest.setdefault("outputs", []).append(output)
    record = {
        "schema": "vrooli.video.render-record/v1",
        "film_id": manifest["id"],
        "version": version,
        "reason": reason,
        "timebase": manifest["timebase"],
        "picture": {"file": manifest["picture"]["master"], "hash": picture_hash_after, "stream_hash": picture_stream},
        "stems": [{**
            stem, "hash": sha256(film_dir / stem["file"])
        } for stem in manifest["stems"]],
        "mix": {"file": mix_rel, "hash": mix_hash, "duration_seconds": duration},
        "delivery": output,
        "baseline_stems": baseline_stems or {},
        "sync_checks": {
            "picture_master_unchanged": picture_hash_before == picture_hash_after,
            "delivery_video_matches_picture": delivery["video_stream_hash"] == picture_stream,
            "untouched_stems_unchanged": True,
        },
        "created_at": utc_now(),
    }
    write_json(film_dir / "70_qc" / f"render-record-{version}.json", record)
    write_json(manifest_path(film_dir), manifest)
    seal(film_dir, manifest)
    return record


def cmd_init(args) -> int:
    folder_config = craft("film/folder.json")
    naming = folder_config["naming"]
    film_dir = Path(args.dir).resolve()
    film_id = args.film_id.strip()
    if not re.fullmatch(r"[a-z0-9][a-z0-9._-]*", film_id):
        raise FilmError("--film-id must be lowercase legal-charset (a-z0-9._-)")
    if film_dir.exists() and any(film_dir.iterdir()) and not args.force:
        raise FilmError(f"{film_dir} is not empty; pass --force to initialize it anyway")
    film_dir.mkdir(parents=True, exist_ok=True)
    for relative in [*folder_config["top_level"], *folder_config["subdirs"]]:
        (film_dir / relative).mkdir(parents=True, exist_ok=True)
    write_json(film_dir / ".project" / "naming.json", naming)
    write_json(film_dir / ".project" / "lint.json", {
        "schema": "vrooli.video.film-lint/v1",
        "domains": ["film", "text", "audio"],
        "rules_cli": "packages/video-floors/bin/rules.mjs",
    })
    manifest = {
        "schema": "vrooli.media.film/v1",
        "id": film_id,
        "title": args.title or film_id,
        "version": "v001",
        "timebase": {"fps": args.fps, "width": args.width, "height": args.height, "duration_frames": 0},
        "audio": {"sample_rate": 48000, "bit_depth": 24, "channels": 2, "mix": "", "mix_version": "", "mix_hash": ""},
        "picture": {"master": "", "hash": "", "kind": "clean"},
        "stems": [],
        "cues": [],
        "markers": [],
        "text": {"captions": [], "overlays": [], "fonts": []},
        "delivery": {"destination": args.destination, "language": args.language, "current": ""},
        "outputs": [],
        "parent": None,
        "baseline": None,
        "created_at": utc_now(),
    }
    write_json(manifest_path(film_dir), manifest)
    (film_dir / "checksums.sha256").write_text("", encoding="utf-8")
    (film_dir / "00_brief" / "README.md").write_text(f"# {manifest['title']}\n\nBrief, script, storyboard and shot list live here.\n", encoding="utf-8")
    print(json.dumps({"ok": True, "film_dir": str(film_dir), "id": film_id, "manifest": str(manifest_path(film_dir))}, indent=2))
    return 0


def cmd_attach_picture(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    source = Path(args.file).resolve()
    if not source.is_file():
        raise FilmError(f"picture file not found: {source}")
    meta = probe(source)
    audio = audio_streams(meta)
    if audio and not args.strip_audio:
        raise FilmError("picture master must be silent; pass --strip-audio to copy the video stream without audio")
    tmp_source = source
    if audio and args.strip_audio:
        temp_dir = Path(tempfile.mkdtemp(prefix="film-silent-"))
        tmp_source = temp_dir / (source.stem + source.suffix)
        run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-i", str(source), "-map", "0:v:0", "-c:v", "copy", "-an", str(tmp_source)])
        meta = probe(tmp_source)
    stream = video_stream(meta)
    if not stream:
        raise FilmError("no video stream in picture file")
    fps = frame_rate(stream.get("r_frame_rate"))
    if abs(frame_rate(stream.get("avg_frame_rate")) - fps) > 0.01:
        raise FilmError("picture master has variable frame rate; render constant frame rate first")
    width = int(stream["width"])
    height = int(stream["height"])
    duration = media_duration(tmp_source)
    frames = int(round(duration * fps))
    version = "v001"
    fps_label = f"{fps:g}"
    filename = f"{manifest['id']}_{fps_label}_{width}x{height}_clean_{version}{source.suffix.lower()}"
    target_rel = f"50_picture/video/{filename}"
    target = film_dir / target_rel
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(tmp_source, target)
    if tmp_source != source:
        shutil.rmtree(tmp_source.parent, ignore_errors=True)
    manifest["timebase"] = {"fps": round(fps, 3), "width": width, "height": height, "duration_frames": frames}
    manifest["picture"] = {"master": target_rel, "hash": sha256(target), "kind": "clean"}
    write_json(manifest_path(film_dir), manifest)
    sealed = seal(film_dir, manifest)
    print(json.dumps({"ok": True, "picture": target_rel, "timebase": manifest["timebase"], "sealed": sealed}, indent=2))
    return 0


def ingest_cue_source(film_dir: Path, cue_id: str, source: Path) -> dict:
    if not re.fullmatch(r"[a-z0-9][a-z0-9._-]*", cue_id):
        raise FilmError("--cue must be lowercase legal-charset (a-z0-9._-)")
    target_dir = film_dir / "10_source" / "music" / cue_id
    target_dir.mkdir(parents=True, exist_ok=True)
    target = target_dir / source.name
    digest = sha256(source)
    if target.exists():
        if sha256(target) != digest:
            raise FilmError(f"source cue {target.relative_to(film_dir)} exists with different bytes; original names are immutable")
    else:
        shutil.copy2(source, target)
    meta = probe(target)
    audio = audio_streams(meta)
    return {
        "id": cue_id,
        "source": target.relative_to(film_dir).as_posix(),
        "hash": digest,
        "duration_seconds": round(media_duration(target), 3),
        "sample_rate": int(audio[0].get("sample_rate", 0)) if audio else 0,
        "channels": int(audio[0].get("channels", 0)) if audio else 0,
    }


def conform_source_for_stem(film_dir: Path, manifest: dict, role: str, source: Path, loop: bool, gain_db: float) -> dict:
    duration = float(manifest["timebase"]["duration_frames"]) / float(manifest["timebase"]["fps"])
    stem_version = next_stem_version(manifest, role)
    naming = craft("film/folder.json")["naming"]
    lang = (manifest.get("delivery") or {}).get("language", "en")
    fps_label = f"{float(manifest['timebase']['fps']):g}"
    filename = naming["audio_file_pattern"].format(
        film_id=manifest["id"], lang=lang, fps=fps_label, stem=role, ch="2ch", rate="48k", depth="24b", version=stem_version
    )
    target_rel = f"20_audio/stems/{filename}"
    target = film_dir / target_rel
    conform_audio(source, target, duration, loop)
    digest = sha256(target)
    stems = [stem for stem in manifest.get("stems", []) if stem.get("role") != role]
    stems.append({
        "role": role,
        "file": target_rel,
        "version": stem_version,
        "hash": digest,
        "gain_db": gain_db,
    })
    order = {token: index for index, token in enumerate(["dia", "mx", "fx", "bg", "narr", "me", "pm"])}
    stems.sort(key=lambda stem: order.get(stem["role"], 99))
    manifest["stems"] = stems
    return {"role": role, "file": target_rel, "version": stem_version, "hash": digest, "gain_db": gain_db, "loop": loop}


def perform_stem_swap(args, role: str, source: Path, cue: dict | None = None, reason: str = "") -> dict:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    if not manifest.get("picture", {}).get("master"):
        raise FilmError("attach a silent picture master first (film.py attach-picture)")
    baseline = {
        stem["role"]: sha256(film_dir / stem["file"])
        for stem in manifest.get("stems", [])
        if stem.get("role") != role and (film_dir / stem["file"]).is_file()
    }
    stem = conform_source_for_stem(film_dir, manifest, role, source, args.loop, args.gain_db)
    if cue:
        manifest.setdefault("cues", [])
        manifest["cues"] = [entry for entry in manifest["cues"] if entry.get("id") != cue["id"]]
        manifest["cues"].append({**cue, "conformed_stem": stem["file"], "stem_version": stem["version"], "loop": args.loop})
        manifest["text"].setdefault("music", {})["active_cue"] = cue["id"]
    record = remix_and_deliver(film_dir, manifest, destination=getattr(args, "destination", None), baseline_stems=baseline, reason=reason or f"swap-{role}")
    return {"stem": stem, "record": record}


def cmd_ingest_music(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    source = Path(args.file).resolve()
    cue = ingest_cue_source(film_dir, args.cue, source)
    duration = float(manifest["timebase"]["duration_frames"]) / float(manifest["timebase"]["fps"]) if manifest["timebase"].get("duration_frames") else media_duration(source)
    conformed_rel = f"20_audio/music/{manifest['id']}_{args.cue}_48k24b_v001.wav"
    conform_audio(source, film_dir / conformed_rel, duration if args.trim_to_picture else media_duration(source), args.loop)
    cue["conformed"] = conformed_rel
    cue["conformed_hash"] = sha256(film_dir / conformed_rel)
    manifest.setdefault("cues", [])
    manifest["cues"] = [entry for entry in manifest["cues"] if entry.get("id") != args.cue]
    manifest["cues"].append(cue)
    write_json(manifest_path(film_dir), manifest)
    seal(film_dir, manifest)
    print(json.dumps({"ok": True, "cue": cue}, indent=2))
    return 0


def cmd_swap_music(args) -> int:
    film_dir = Path(args.dir).resolve()
    source = Path(args.file).resolve()
    if not source.is_file():
        raise FilmError(f"music file not found: {source}")
    # validate cue source copy before mutating stems
    read_manifest(film_dir)
    cue = ingest_cue_source(film_dir, args.cue, source)
    result = perform_stem_swap(args, "mx", film_dir / cue["source"], cue=cue, reason=f"swap-music:{args.cue}")
    print(json.dumps({"ok": True, "cue": cue["id"], **result}, indent=2))
    return 0


def cmd_swap_stem(args) -> int:
    source = Path(args.file).resolve()
    if args.role not in craft("film/stems.json")["roles"]:
        raise FilmError(f"unknown stem role: {args.role}")
    result = perform_stem_swap(args, args.role, source, reason=f"swap-stem:{args.role}")
    print(json.dumps({"ok": True, **result}, indent=2))
    return 0


def cmd_swap_voice_line(args) -> int:
    source = Path(args.file).resolve()
    result = perform_stem_swap(args, "dia", source, reason="swap-voice-line")
    print(json.dumps({"ok": True, **result}, indent=2))
    return 0


def cmd_seal(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    issues = validate_manifest(manifest)
    if issues:
        raise FilmError("manifest invalid: " + "; ".join(issues))
    result = seal(film_dir, manifest)
    print(json.dumps({"ok": True, **result}, indent=2))
    return 0


def cmd_lint(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    manifest_issues = validate_manifest(manifest)
    checksums = verify_checksums(film_dir)
    payload = build_film_payload(film_dir, manifest)
    domains = ["film", *(["text"] if "text" in payload else [])]
    report = evaluate_video_floors(payload, domains=domains)
    failures = [r for r in report["results"] if r["verdict"] == "fail"]
    errors = list(manifest_issues) + list(checksums["issues"])
    ok = not errors and not failures
    output = {
        "ok": ok,
        "film_id": manifest.get("id"),
        "manifest_issues": manifest_issues,
        "checksums": checksums,
        "floor_report": report,
    }
    if args.json:
        print(json.dumps(output, indent=2))
    else:
        if manifest_issues:
            print("Manifest:")
            for issue in manifest_issues:
                print(f"  FAIL {issue}")
        if checksums["issues"]:
            print("Checksums:")
            for issue in checksums["issues"]:
                print(f"  FAIL {issue}")
        else:
            print(f"Checksums: ok ({checksums['entries']} sealed file(s))")
        print("Film floors:")
        for result in report["results"]:
            print(f"  {result['verdict'].upper().padEnd(4)} {result['rule_id']} — {result['message']}")
        print(f"Result: {'PASS' if ok else 'FAIL'}")
    return 0 if ok else 1


def cmd_check(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    payload = build_film_payload(film_dir, manifest)
    domains = [entry.strip() for entry in args.domains.split(",") if entry.strip()]
    if "text" in payload and "text" not in domains:
        domains.append("text")
    mix_rel = (manifest.get("audio") or {}).get("mix") or ""
    audio_measurement = None
    if mix_rel and (film_dir / mix_rel).is_file() and "audio" in domains:
        measured = measure_loudness(film_dir / mix_rel)
        payload["audio"] = {
            "destination": (manifest.get("delivery") or {}).get("destination", "short_form"),
            **measured,
        }
        audio_measurement = payload["audio"]
    checksums = verify_checksums(film_dir)
    report = evaluate_video_floors(payload, domains=domains)
    # Validate every delivery still carries the same encoded video stream as the picture master.
    picture_rel = (manifest.get("picture") or {}).get("master") or ""
    sync = {"deliveries": []}
    if picture_rel and (film_dir / picture_rel).is_file():
        picture_stream = video_stream_hash(film_dir / picture_rel)
        for output in manifest.get("outputs", []):
            path = film_dir / output["file"]
            ok_file = path.is_file()
            stream_matches = ok_file and video_stream_hash(path) == picture_stream
            sync["deliveries"].append({"file": output["file"], "exists": ok_file, "video_matches_picture": stream_matches})
    sync["picture_hash_matches_manifest"] = bool(
        picture_rel and (film_dir / picture_rel).is_file()
        and manifest["picture"].get("hash") == sha256(film_dir / picture_rel)
    )
    failures = [r for r in report["results"] if r["verdict"] == "fail"]
    sync_ok = sync["picture_hash_matches_manifest"] and all(
        entry["exists"] and entry["video_matches_picture"] for entry in sync["deliveries"]
    )
    ok = not failures and not checksums["issues"] and sync_ok
    output = {
        "ok": ok,
        "film_id": manifest.get("id"),
        "measurements": {
            "film": payload["film"],
            "audio": audio_measurement,
        },
        "sync": sync,
        "checksums": checksums,
        "floor_report": report,
    }
    if args.json:
        print(json.dumps(output, indent=2))
    else:
        print(f"Film {manifest['id']} {manifest['version']}")
        print(f"Picture/audio durations: {payload['film'].get('picture_duration_seconds')} / {payload['film'].get('audio_duration_seconds')} s")
        if "residual_dbfs" in payload["film"]:
            print(f"Stem null-sum residual: {payload['film']['residual_dbfs']} dBFS")
        if audio_measurement:
            print(f"Mix loudness: {audio_measurement['integrated_lufs']} LUFS, true peak {audio_measurement['true_peak_dbtp']} dBTP")
        print(f"Sync: {'ok' if sync_ok else 'FAIL'}")
        for result in report["results"]:
            print(f"  {result['verdict'].upper().padEnd(4)} {result['rule_id']} — {result['message']}")
        print(f"Result: {'PASS' if ok else 'FAIL'}")
    return 0 if ok else 1


def cmd_otio(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    tb = manifest["timebase"]
    fps = float(tb["fps"])
    frames = int(tb["duration_frames"])
    time = {"OTIO_SCHEMA": "RationalTime.1", "rate": fps, "value": frames}
    def clip(name, rel, kind):
        return {
            "OTIO_SCHEMA": "Clip.1",
            "name": name,
            "source_range": {"OTIO_SCHEMA": "TimeRange.1", "start_time": {"OTIO_SCHEMA": "RationalTime.1", "rate": fps, "value": 0}, "duration": time},
            "media_reference": {"OTIO_SCHEMA": "ExternalReference.1", "target_url": rel, "available_range": {"OTIO_SCHEMA": "TimeRange.1", "start_time": {"OTIO_SCHEMA": "RationalTime.1", "rate": fps, "value": 0}, "duration": time}},
            "metadata": {"vrooli": {"kind": kind, "file": rel}},
        }
    video_children = []
    if manifest["picture"].get("master"):
        video_children.append(clip("picture", manifest["picture"]["master"], "picture"))
    audio_children = [clip(stem["role"], stem["file"], "stem") for stem in manifest.get("stems", [])]
    timeline = {
        "OTIO_SCHEMA": "Timeline.1",
        "name": manifest["title"],
        "global_start_time": {"OTIO_SCHEMA": "RationalTime.1", "rate": fps, "value": 0},
        "metadata": {"vrooli": {"film_id": manifest["id"], "version": manifest["version"], "manifest": "film.manifest.json"}},
        "tracks": {
            "OTIO_SCHEMA": "Stack.1",
            "name": "tracks",
            "children": [
                {"OTIO_SCHEMA": "Track.1", "name": "V1", "kind": "Video", "children": video_children},
                {"OTIO_SCHEMA": "Track.1", "name": "A1", "kind": "Audio", "children": audio_children},
            ],
        },
    }
    target = film_dir / (args.output or "40_timeline/cut.otio")
    write_json(target, timeline)
    seal(film_dir, manifest)
    print(json.dumps({"ok": True, "otio": target.relative_to(film_dir).as_posix()}, indent=2))
    return 0


def cmd_show(args) -> int:
    film_dir = Path(args.dir).resolve()
    manifest = read_manifest(film_dir)
    print(json.dumps(manifest, indent=2))
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("init", help="Create a film folder from the data-driven template")
    p.add_argument("dir")
    p.add_argument("--film-id", required=True)
    p.add_argument("--title")
    p.add_argument("--fps", type=float, default=24)
    p.add_argument("--width", type=int, default=1920)
    p.add_argument("--height", type=int, default=1080)
    p.add_argument("--destination", default="short_form")
    p.add_argument("--language", default="en")
    p.add_argument("--force", action="store_true")
    p.set_defaults(func=cmd_init)

    p = sub.add_parser("attach-picture", help="Attach a silent picture master and set the timebase")
    p.add_argument("dir")
    p.add_argument("--file", required=True)
    p.add_argument("--strip-audio", action="store_true")
    p.set_defaults(func=cmd_attach_picture)

    p = sub.add_parser("ingest-music", help="Copy a music cue untouched and conform a 48k24b copy")
    p.add_argument("dir")
    p.add_argument("--cue", required=True)
    p.add_argument("--file", required=True)
    p.add_argument("--loop", action="store_true")
    p.add_argument("--trim-to-picture", action="store_true")
    p.set_defaults(func=cmd_ingest_music)

    for name, func, help_text in [
        ("swap-music", cmd_swap_music, "Ingest a cue as the mx stem, remix and re-mux with picture stream copy"),
        ("swap-stem", cmd_swap_stem, "Replace a stem role, remix and re-mux with picture stream copy"),
        ("swap-voice-line", cmd_swap_voice_line, "Replace the dialogue stem, remix and re-mux with picture stream copy"),
    ]:
        p = sub.add_parser(name, help=help_text)
        p.add_argument("dir")
        p.add_argument("--file", required=True)
        p.add_argument("--loop", action="store_true")
        p.add_argument("--gain-db", type=float, default=0.0)
        p.add_argument("--destination")
        if name == "swap-music":
            p.add_argument("--cue", required=True)
        if name == "swap-stem":
            p.add_argument("--role", required=True)
        p.set_defaults(func=func)

    p = sub.add_parser("seal", help="Write checksums.sha256 for sealed input trees")
    p.add_argument("dir")
    p.set_defaults(func=cmd_seal)

    p = sub.add_parser("lint", help="Validate manifest, checksums and film-floor rules")
    p.add_argument("dir")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_lint)

    p = sub.add_parser("check", help="Measure picture/audio sync, stems and loudness; evaluate floors")
    p.add_argument("dir")
    p.add_argument("--domains", default="film,audio")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_check)

    p = sub.add_parser("otio", help="Write a structure-only cut.otio timeline")
    p.add_argument("dir")
    p.add_argument("--output")
    p.set_defaults(func=cmd_otio)

    p = sub.add_parser("show", help="Print the film manifest")
    p.add_argument("dir")
    p.set_defaults(func=cmd_show)
    return parser


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    try:
        return args.func(args)
    except FilmError as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
