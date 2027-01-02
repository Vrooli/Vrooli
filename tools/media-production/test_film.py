import hashlib
import json
import subprocess
import sys
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
FILM = HERE / "film.py"


def run(cmd, cwd=None, check=True):
    result = subprocess.run([str(part) for part in cmd], cwd=cwd or ROOT, capture_output=True, text=True)
    if check and result.returncode != 0:
        raise AssertionError(f"command failed: {cmd}\nstdout: {result.stdout}\nstderr: {result.stderr}")
    return result


def sha(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def make_media(tmp_path: Path) -> dict:
    picture = tmp_path / "silent.mp4"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "color=c=navy:s=160x96:r=24:d=1", "-pix_fmt", "yuv420p", picture])
    dia = tmp_path / "dialogue.wav"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1", "-ac", "2", "-c:a", "pcm_s24le", dia])
    fx = tmp_path / "fx.wav"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-t", "1", "-c:a", "pcm_s24le", fx])
    music = tmp_path / "music.wav"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=660:sample_rate=48000:duration=1", "-ac", "2", "-c:a", "pcm_s24le", music])
    short_music = tmp_path / "short_music.wav"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=660:sample_rate=48000:duration=0.4", "-ac", "2", "-c:a", "pcm_s24le", short_music])
    return {"picture": picture, "dia": dia, "fx": fx, "music": music, "short_music": short_music}


def init_film(tmp_path: Path, media: dict) -> Path:
    film_dir = tmp_path / "film"
    run([sys.executable, FILM, "init", film_dir, "--film-id", "test-film", "--title", "Test Film", "--fps", "24", "--width", "160", "--height", "96"])
    run([sys.executable, FILM, "attach-picture", film_dir, "--file", media["picture"]])
    return film_dir


def swap(film_dir: Path, *args) -> dict:
    result = run([sys.executable, FILM, *args])
    return json.loads(result.stdout)


def test_init_builds_data_driven_tree_and_rejects_illegal_id(tmp_path):
    film_dir = tmp_path / "film"
    result = run([sys.executable, FILM, "init", film_dir, "--film-id", "demo-film", "--title", "Demo"])
    assert result.returncode == 0
    for name in ["00_brief", "10_source", "20_audio", "30_text", "40_timeline", "50_picture", "60_deliver", "70_qc", "src", ".project"]:
        assert (film_dir / name).is_dir(), name
    manifest = json.loads((film_dir / "film.manifest.json").read_text())
    assert manifest["schema"] == "vrooli.media.film/v1"
    assert manifest["id"] == "demo-film"
    assert manifest["audio"]["sample_rate"] == 48000 and manifest["audio"]["bit_depth"] == 24
    naming = json.loads((film_dir / ".project/naming.json").read_text())
    assert naming["legal_charset_regex"] == "^[a-z0-9._-]+$"
    lint_config = json.loads((film_dir / ".project/lint.json").read_text())
    assert lint_config["rules_cli"].endswith("video-floors/bin/rules.mjs")
    assert "film" in lint_config["domains"]
    bad = run([sys.executable, FILM, "init", tmp_path / "bad", "--film-id", "Not Legal"], check=False)
    assert bad.returncode != 0
    assert "legal-charset" in bad.stderr


def test_picture_attach_swaps_lint_check_and_otio(tmp_path):
    media = make_media(tmp_path)
    film_dir = init_film(tmp_path, media)
    manifest = json.loads((film_dir / "film.manifest.json").read_text())
    assert manifest["timebase"]["duration_frames"] == 24
    assert manifest["picture"]["master"].startswith("50_picture/video/")
    picture_hash = manifest["picture"]["hash"]

    # Before stems exist, lint fails the required-stems rule.
    lint_before = run([sys.executable, FILM, "lint", film_dir, "--json"], check=False)
    assert lint_before.returncode == 1
    report_before = json.loads(lint_before.stdout)
    failed_before = [r["rule_id"] for r in report_before["floor_report"]["results"] if r["verdict"] == "fail"]
    assert "film-required-stems" in failed_before

    swap(film_dir, "swap-voice-line", film_dir, "--file", media["dia"])
    swap(film_dir, "swap-stem", film_dir, "--role", "fx", "--file", media["fx"])
    first_music = swap(film_dir, "swap-music", film_dir, "--cue", "intro", "--file", media["music"])
    assert first_music["record"]["version"] == "v004"

    manifest = json.loads((film_dir / "film.manifest.json").read_text())
    assert manifest["picture"]["hash"] == picture_hash
    dia_hash = sha(film_dir / next(s["file"] for s in manifest["stems"] if s["role"] == "dia"))
    fx_hash = sha(film_dir / next(s["file"] for s in manifest["stems"] if s["role"] == "fx"))
    mx_before = sha(film_dir / next(s["file"] for s in manifest["stems"] if s["role"] == "mx"))

    lint = run([sys.executable, FILM, "lint", film_dir, "--json"])
    lint_payload = json.loads(lint.stdout)
    assert lint_payload["ok"] is True
    assert lint_payload["checksums"]["issues"] == []

    check = run([sys.executable, FILM, "check", film_dir, "--domains", "film", "--json"])
    check_payload = json.loads(check.stdout)
    assert check_payload["ok"] is True
    assert check_payload["measurements"]["film"]["residual_dbfs"] <= -60
    assert check_payload["sync"]["picture_hash_matches_manifest"] is True
    assert all(delivery["video_matches_picture"] for delivery in check_payload["sync"]["deliveries"])

    # Swap music again: only mx/mix/delivery/manifest change; picture, dia, fx stay byte-identical.
    second_music = swap(film_dir, "swap-music", film_dir, "--cue", "intro-b", "--file", media["short_music"], "--loop")
    assert second_music["record"]["version"] == "v005"
    manifest2 = json.loads((film_dir / "film.manifest.json").read_text())
    assert manifest2["picture"]["hash"] == picture_hash
    assert sha(film_dir / next(s["file"] for s in manifest2["stems"] if s["role"] == "dia")) == dia_hash
    assert sha(film_dir / next(s["file"] for s in manifest2["stems"] if s["role"] == "fx")) == fx_hash
    mx_after = sha(film_dir / next(s["file"] for s in manifest2["stems"] if s["role"] == "mx"))
    assert mx_after != mx_before
    assert manifest2["stems"][1]["version"] == "v002"
    archive_files = list((film_dir / "60_deliver/_archive").rglob("*.mp4"))
    assert archive_files, "previous delivery should be archived"
    render_record = json.loads((film_dir / "70_qc/render-record-v005.json").read_text())
    assert render_record["sync_checks"]["delivery_video_matches_picture"] is True
    assert render_record["sync_checks"]["untouched_stems_unchanged"] is True

    # Short music fails without --loop.
    failed_short = run([sys.executable, FILM, "swap-music", film_dir, "--cue", "short", "--file", media["short_music"]], check=False)
    assert failed_short.returncode != 0
    assert "--loop" in failed_short.stderr
    looped = swap(film_dir, "swap-music", film_dir, "--cue", "short", "--file", media["short_music"], "--loop")
    assert looped["record"]["version"] == "v006"

    # OTIO handoff contains video and audio tracks.
    run([sys.executable, FILM, "otio", film_dir])
    otio = json.loads((film_dir / "40_timeline/cut.otio").read_text())
    assert otio["OTIO_SCHEMA"] == "Timeline.1"
    tracks = otio["tracks"]["children"]
    assert tracks[0]["kind"] == "Video" and tracks[0]["children"][0]["media_reference"]["target_url"] == manifest2["picture"]["master"]
    assert tracks[1]["kind"] == "Audio" and len(tracks[1]["children"]) >= 3

    # Tampering with a sealed source makes lint fail checksum verification.
    source = film_dir / "10_source/music/intro/music.wav"
    source.write_bytes(source.read_bytes() + b"tamper")
    tampered = run([sys.executable, FILM, "lint", film_dir, "--json"], check=False)
    assert tampered.returncode == 1
    assert any("hash mismatch" in issue for issue in json.loads(tampered.stdout)["checksums"]["issues"])


def test_attach_picture_rejects_audio_unless_stripped(tmp_path):
    media = make_media(tmp_path)
    with_audio = tmp_path / "picture_with_audio.mp4"
    run(["ffmpeg", "-nostdin", "-y", "-v", "error", "-i", media["picture"], "-i", media["dia"], "-c:v", "copy", "-c:a", "aac", "-shortest", with_audio])
    film_dir = tmp_path / "film"
    run([sys.executable, FILM, "init", film_dir, "--film-id", "strip-film", "--fps", "24", "--width", "160", "--height", "96"])
    rejected = run([sys.executable, FILM, "attach-picture", film_dir, "--file", with_audio], check=False)
    assert rejected.returncode != 0
    assert "silent" in rejected.stderr
    stripped = json.loads(run([sys.executable, FILM, "attach-picture", film_dir, "--file", with_audio, "--strip-audio"]).stdout)
    assert stripped["ok"] is True
    from_film = subprocess.run(["ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=index", "-of", "csv=p=0", str(film_dir / stripped["picture"])], capture_output=True, text=True)
    assert from_film.stdout.strip() == ""


@pytest.mark.parametrize("action", ["lint", "check"])
def test_plain_text_qc_reports_each_failure_and_exit_status(tmp_path, action):
    project = tmp_path / "empty"
    run([sys.executable, FILM, "init", project, "--film-id", "no-assets"])
    result = run([sys.executable, FILM, action, project], check=False)
    assert result.returncode == 1
    assert "FAIL film-required-stems" in result.stdout
    assert "Result: FAIL" in result.stdout
    assert not result.stderr
