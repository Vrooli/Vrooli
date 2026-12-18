#!/usr/bin/env python3
"""Turn downloaded media into something a model can read cheaply.

For every item in <dir>/vid/ (a video file and/or a yt-dlp .info.json, plus any .vtt/.srt captions):

  text/<id>.json   url, title, date, duration, views, description, transcript (from captions)
                   and, with --ocr, screen_text: on-screen text per kept frame (tesseract)
  sheets/<id>_N.jpg contact sheets: distinct frames (scene changes plus even samples,
                   near-duplicates dropped), tiled cols x rows in time order

Text is written even when there is no media file (a --skip-download listing), so items can be
triaged from captions before any video is fetched. Existing outputs are kept, so a re-run only
processes new items.

Usage: python3 -I media_digest.py <dir> [--width 540] [--max-frames 36] [--cols 3] [--rows 2]
                                         [--ocr] [--text-only]
Needs ffmpeg/ffprobe; opencv-python and numpy for de-duplication; tesseract for --ocr.
"""
import argparse
import glob
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

MEDIA_EXT = (".mp4", ".webm", ".mkv", ".mov", ".m4v")


def caption_text(path):
    lines = []
    for ln in open(path, encoding="utf-8", errors="replace"):
        ln = re.sub(r"<[^>]+>", "", ln).strip()
        if not ln or ln.startswith(("WEBVTT", "NOTE", "Kind:", "Language:")) or "-->" in ln or re.fullmatch(r"\d+", ln):
            continue
        if not lines or lines[-1] != ln:
            lines.append(ln)
    return " ".join(lines)


def pick_captions(paths):
    """Prefer English, then original-language, then anything."""
    def rank(p):
        name = os.path.basename(p).lower()
        return (0 if ".en" in name or ".eng" in name else 1, len(name))
    return sorted(paths, key=rank)[0] if paths else None


def probe_duration(media):
    r = subprocess.run(["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", media],
                       capture_output=True, text=True)
    try:
        return float(r.stdout.strip())
    except ValueError:
        return None


def scene_times(media):
    r = subprocess.run(["ffmpeg", "-hide_banner", "-i", media, "-vf", "select='gt(scene,0.18)',showinfo", "-an",
                        "-f", "null", "-"], capture_output=True, text=True)
    return [float(m) for m in re.findall(r"pts_time:([0-9.]+)", r.stderr)]


def frame_times(media, dur, max_frames):
    picked = []
    for t in sorted([0.4] + scene_times(media)):
        if not picked or t - picked[-1] >= 0.8:
            picked.append(t + 0.25)
    step = max(1.2, dur / max_frames)
    even = [0.4 + i * step for i in range(int(dur / step))]
    times = []
    for t in sorted(set(round(x, 1) for x in picked + even)):
        if t < dur - 0.1 and (not times or t - times[-1] >= 0.9):
            times.append(t)
    if len(times) > max_frames:
        k = len(times) / max_frames
        times = [times[int(i * k)] for i in range(max_frames)]
    return times


def distinct(frames):
    try:
        import cv2
        import numpy as np
    except ImportError:
        return frames
    kept, prev = [], None
    for f, t in frames:
        im = cv2.imread(f, cv2.IMREAD_GRAYSCALE)
        if im is None:
            continue
        small = cv2.resize(im, (64, 64)).astype(np.float32)
        if prev is None or float(np.mean(np.abs(small - prev))) > 7.0:
            kept.append((f, t))
            prev = small
    return kept


def ocr(path):
    r = subprocess.run(["tesseract", path, "-", "--psm", "11"], capture_output=True, text=True)
    words = [ln.strip() for ln in r.stdout.splitlines() if len(ln.strip()) >= 2]
    return " | ".join(words)


def tile(chunk, dest, cols):
    if len(chunk) == 1:
        shutil.copyfile(chunk[0], dest)
        return
    args = ["ffmpeg", "-hide_banner", "-loglevel", "error", "-y"]
    for f in chunk:
        args += ["-i", f]
    pos = []
    for i in range(len(chunk)):
        x = "+".join(["w0"] * (i % cols)) or "0"
        y = "+".join(["h0"] * (i // cols)) or "0"
        pos.append(f"{x}_{y}")
    args += ["-filter_complex", f"xstack=inputs={len(chunk)}:layout={'|'.join(pos)}:fill=white", "-q:v", "3", dest]
    subprocess.run(args, check=True)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("dir")
    ap.add_argument("--width", type=int, default=540, help="frame width on sheets (use 720+ for small on-screen values)")
    ap.add_argument("--max-frames", type=int, default=36)
    ap.add_argument("--cols", type=int, default=3)
    ap.add_argument("--rows", type=int, default=2)
    ap.add_argument("--ocr", action="store_true", help="add on-screen text per kept frame (full-resolution grab)")
    ap.add_argument("--text-only", action="store_true", help="write text/<id>.json only; no frames")
    a = ap.parse_args()

    vid, sheets, text = (os.path.join(a.dir, d) for d in ("vid", "sheets", "text"))
    os.makedirs(sheets, exist_ok=True)
    os.makedirs(text, exist_ok=True)
    ids = sorted({re.split(r"\.", os.path.basename(p))[0] for p in glob.glob(os.path.join(vid, "*"))
                  if p.endswith(MEDIA_EXT) or p.endswith(".info.json")})
    if not ids:
        sys.exit(f"no media or .info.json files in {vid}")
    per_sheet = a.cols * a.rows
    for item in ids:
        info_path = os.path.join(vid, item + ".info.json")
        info = json.load(open(info_path)) if os.path.exists(info_path) else {}
        media = next((p for p in (os.path.join(vid, item + e) for e in MEDIA_EXT) if os.path.exists(p)), None)
        caps = glob.glob(os.path.join(vid, item + "*.vtt")) + glob.glob(os.path.join(vid, item + "*.srt"))
        cap = pick_captions(caps)
        dur = float(info.get("duration") or 0) or (probe_duration(media) if media else None)
        out_json = os.path.join(text, item + ".json")
        rec = json.load(open(out_json)) if os.path.exists(out_json) else {}
        rec.update({
            "id": item, "url": info.get("webpage_url"), "title": info.get("title"),
            "uploader": info.get("uploader") or info.get("channel"), "date": info.get("upload_date"),
            "duration": dur, "views": info.get("view_count"), "likes": info.get("like_count"),
            "description": info.get("description"),
            "captions": os.path.basename(cap) if cap else None,
            "transcript": caption_text(cap) if cap else None,
        })
        done = glob.glob(os.path.join(sheets, item + "_*.jpg"))
        if a.text_only or not media or not dur or (done and (not a.ocr or "screen_text" in rec)):
            json.dump(rec, open(out_json, "w"), indent=1, ensure_ascii=False)
            print(item, "text", flush=True)
            continue
        with tempfile.TemporaryDirectory(prefix="digest_", dir=sheets) as tmp:
            frames = []
            for i, t in enumerate(frame_times(media, dur, a.max_frames)):
                f = os.path.join(tmp, f"f{i:03d}.jpg")
                subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-ss", f"{min(t, dur - 0.1):.2f}",
                                "-i", media, "-frames:v", "1", f], check=False)
                if os.path.exists(f):
                    frames.append((f, t))
            frames = distinct(frames)
            if a.ocr:
                rec["screen_text"] = [{"t": round(t, 1), "text": ocr(f)} for f, t in frames]
            small = []
            for f, t in frames:
                s = f[:-4] + "_s.jpg"
                subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-i", f, "-vf",
                                f"scale={a.width}:-2", s], check=True)
                small.append(s)
            if not done:
                for n, s in enumerate(range(0, len(small), per_sheet)):
                    tile(small[s:s + per_sheet], os.path.join(sheets, f"{item}_{n}.jpg"), a.cols)
            rec["frame_times"] = [round(t, 1) for _, t in frames]
        json.dump(rec, open(out_json, "w"), indent=1, ensure_ascii=False)
        print(item, len(frames), "frames", flush=True)


if __name__ == "__main__":
    main()
