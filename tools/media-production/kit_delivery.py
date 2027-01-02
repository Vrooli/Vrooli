"""Check a kit film and attach exact-cut sidecars to its private Video Studio showcase."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import runpy
import shlex
import subprocess

check = runpy.run_path(str(Path(__file__).with_name("release-check.py")))


def studio(*args):
    return json.loads(subprocess.check_output(["video-studio", *args, "--json"]))


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def compare_screening(master, screening):
    """Catch accidental edits under captions, including swapping two equal-length variants."""
    def sound(path):
        return check["run_tool"]("ffmpeg", "-v", "error", "-i", str(path), "-map", "0:a:0",
                                 "-f", "hash", "-")
    def frames(path):
        return subprocess.check_output([
            "ffmpeg", "-v", "error", "-i", str(path), "-an", "-vf", "fps=2,scale=16:16",
            "-pix_fmt", "gray", "-f", "rawvideo", "-"])
    if sound(master) != sound(screening):
        raise ValueError("Screening soundtrack differs. Copy the clean master stream with -c:a copy.")
    left, right = frames(master), frames(screening)
    if len(left) != len(right) or not left:
        raise ValueError("Screening sample count differs from master")
    for offset in range(0, len(left), 256):
        differences = sorted(abs(a-b) for a, b in zip(left[offset:offset+256], right[offset:offset+256]))
        # Ignore the quarter of the frame most changed by captions.
        if sum(differences[:192]) / 192 > 6:
            raise ValueError(f"Check picture alignment at {offset/512:.1f}s")


def inspect(video, cover, captions, screening=None):
    picture = next(s for s in check["probe"](video)["streams"] if s["codec_type"] == "video")
    w, h = picture["width"], picture["height"]
    aspect = Fraction(w, h)
    duration = check["video_duration"](video, aspect)
    if min(w, h) < 720:
        raise ValueError("Use at least 720 pixels on the short side")
    audio = check["check_audio"](video, -24, -0.5)
    check["check_picture_motion"](video, 4)
    check["decode"](cover, "0:v:0")
    art = check["probe"](cover)["streams"][0]
    if art["codec_name"] not in ("png", "mjpeg", "webp") or art["width"] * 9 != art["height"] * 16:
        raise ValueError("Supply a standalone 16:9 JPEG, PNG or WebP for the library")
    if check["caption_end"](captions) > duration:
        raise ValueError("Caption extends beyond picture")
    if screening:
        length = check["video_duration"](screening, aspect)
        if abs(length - duration) > check["seconds"]("0.05"):
            raise ValueError("Captioned screening and clean master differ in duration")
        compare_screening(video, screening)
    return dict(sha256=digest(video), duration=float(duration), size=[w, h], audio=audio,
                fps=float(Fraction(picture["avg_frame_rate"])))


def registration(args, stamp):
    """Give an agent a ready-to-inspect command. The CLI upserts, so never auto-execute it."""
    if not args.manifest or not args.manifest.is_file():
        raise ValueError("Supply --manifest with the saved production receipt")
    models = json.loads(args.models)
    if not isinstance(models, dict) or not all(isinstance(v, str) for v in models.values()):
        raise ValueError("Expected --models as an object of strings")
    if not args.owner:
        raise ValueError("Supply --owner with the producing agent or team")
    return shlex.join(["video-studio", "create-version", args.work, "--id", args.version,
                       "--label", args.label or args.version, "--role", "master", "--status", "draft",
                       "--duration", str(stamp["duration"]), "--width", str(stamp["size"][0]),
                       "--height", str(stamp["size"][1]), "--fps", str(stamp["fps"]),
                       "--audio-codec", "aac", "--video-codec", "h264", "--owner", args.owner,
                       "--manifest", str(args.manifest.resolve()), "--models", json.dumps(models),
                       "--rights", "local-research-only", "--uri", args.video.resolve().as_uri()])


def validate(work, version_id, stamp, files):
    if work["purpose"] != "showcase" or not any(tag.startswith("library:kit:") for tag in work.get("tags") or []):
        raise ValueError("Expected a showcase with a library:kit:<slug> tag")
    cut = next((v for v in work["versions"] if v["id"] == version_id), None)
    if not cut or cut["sha256"] != stamp["sha256"]:
        raise ValueError("Register the exact master under this work before attaching files")
    if [cut["width"], cut["height"]] != stamp["size"] or abs(cut["duration_seconds"] - stamp["duration"]) > .05:
        raise ValueError("Registered dimensions or duration disagree with the master")
    for media in cut["media"]:
        role = media["role"]
        if role in files and any(loc.get("verified_checksum") != digest(files[role]) for loc in media["locations"]):
            raise ValueError(f"{role} differs from the registered file. Use a new version.")
    return cut


def attach(cut, files):
    for role, path in files.items():
        checksum = digest(path)
        locations = next((m["locations"] for m in cut["media"] if m["role"] == role), [])
        if any(l["managed"] and l["available"] and l["verified_checksum"] == checksum for l in locations):
            continue
        source = studio("register-location", cut["id"], "--media-role", role, "--uri", path.resolve().as_uri(),
                        "--rights", "local-research-only")
        if not source["available"] or source["verified_checksum"] != checksum:
            raise ValueError(f"Could not verify {role}")
        managed = studio("promote", source["id"])["location"]
        if managed["verified_checksum"] != checksum:
            raise ValueError(f"Copy mismatch for {role}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("work")
    parser.add_argument("version")
    for name in ("video", "cover", "captions"):
        parser.add_argument(name, type=Path)
    parser.add_argument("--screening", type=Path, help="Optional captioned MP4 for library playback")
    parser.add_argument("--manifest", type=Path)
    parser.add_argument("--models", default="{}")
    parser.add_argument("--label")
    parser.add_argument("--owner")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--plan", action="store_true", help="Print a registration command from measured media")
    mode.add_argument("--attach", action="store_true", help="Save verified files to managed private storage")
    args = parser.parse_args()
    stamp = inspect(args.video, args.cover, args.captions, args.screening)
    if args.plan:
        print(registration(args, stamp))
        return
    files = {"picture": args.video, "editable-srt": args.captions}
    if args.screening:
        files["screening"] = args.screening
    files["kit-cover"] = args.cover
    if args.attach:
        receipt = args.video.with_suffix(".delivery.json")
        body = json.dumps(stamp, sort_keys=True, allow_nan=False)
        if receipt.exists() and receipt.read_text() != body:
            raise ValueError(f"Measurements differ from {receipt}. Check the master and version.")
        receipt.write_text(body)
        files = {"delivery-checks": receipt, **files}
    cut = validate(studio("show", args.work), args.version, stamp, files)
    if args.attach:
        attach(cut, files)
    print(json.dumps(dict(version=args.version, attached=args.attach, **stamp), indent=2))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        raise SystemExit(f"kit delivery: {error}") from error
