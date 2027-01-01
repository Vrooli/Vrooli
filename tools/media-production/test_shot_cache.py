import shutil
from pathlib import Path

import pytest

import film
from shot_cache import Picture, Shot, render_picture

pytestmark = pytest.mark.skipif(not shutil.which("ffmpeg") or not shutil.which("ffprobe"), reason="needs FFmpeg")


def test_revise_one_shot_and_refuse_stale_or_damaged_cache(tmp_path):
    source = tmp_path / "color"
    source.write_text("green")
    renderer = tmp_path / "renderer"
    renderer.write_text("v1")
    calls = []
    dest = tmp_path / "film.mp4"
    cache = tmp_path / "cache"

    def paint(shot, frame):
        calls.append(frame)
        pixel = shot.settings["rgb"] if shot.settings else (
            [255, 0, 0] if source.read_text() == "red" else [0, 255, 0])
        return bytes(pixel) * 64 * 36

    def build(color, render=paint, seed=42):
        return render_picture(cache, dest, Picture(64, 36), [
            Shot("where", 8, {"palette": source}, {}),
            Shot("when", 17, {}, {"rgb": color}),
        ], render, renderer={"code": renderer}, environment={"seed": seed})

    first = build([0, 0, 255])
    assert calls == list(range(25))
    calls.clear()
    warm = build([0, 0, 255])
    assert not calls and first["sha256"] == warm["sha256"]
    second = build([255, 128, 0])
    assert calls == list(range(8, 25))
    a, b = first["shots"], second["shots"]
    assert a[0]["packet_sha256"] == b[0]["packet_sha256"]
    assert a[1]["packet_sha256"] != b[1]["packet_sha256"]
    calls.clear()
    source.write_text("red")
    third = build([255, 128, 0])
    assert calls == list(range(8))
    assert third["shots"][0]["packet_sha256"] != a[0]["packet_sha256"]

    calls.clear()
    (cache / (b[1]["key"] + ".mp4")).write_bytes(b"damaged")
    repair = build([255, 128, 0])
    assert calls == list(range(8, 25)) and repair["counts"]["rejected"] == 1
    assert repair["sha256"] == third["sha256"]
    renderer.write_text("v2")
    assert build([255, 128, 0])["encoded_frames"] == 25
    assert build([255, 128, 0], seed=77)["encoded_frames"] == 25

    # Mid-render mutation must never publish a mismatched recipe or replace a good master.
    saved = film.sha256(dest)
    existing = set(cache.iterdir())

    def race(shot, frame):
        source.write_text("green")
        return paint(shot, frame)

    with pytest.raises(film.FilmError, match="source changed"):
        build([50, 50, 50], render=race)
    assert film.sha256(dest) == saved
    assert set(cache.iterdir()) == existing


def test_failed_frame_is_never_admitted(tmp_path):
    output = tmp_path / "out.mp4"
    cache = tmp_path / "cache"
    with pytest.raises(ValueError, match="packed RGB"):
        render_picture(cache, output, Picture(64, 36), [Shot("bad", 4, {}, {})],
                       lambda shot, frame: b"", renderer={"code": Path(__file__)}, environment={"v": 1})
    assert not output.exists() and not list(cache.iterdir())

def test_capped_encoder_repeats_noisy_frames_exactly(tmp_path):
    # High-detail plates reach the bitrate cap, unlike the solid swatches above.
    import random
    rng = random.Random(36)
    noisy = [rng.randbytes(320 * 180 * 3) for _ in range(57)]
    hashes = []
    for attempt in ("first", "again"):
        report = render_picture(
            tmp_path / attempt, tmp_path / f"{attempt}.mp4", Picture(320, 180, max_kbps=550),
            [Shot("noise", len(noisy), {}, {})], lambda shot, i: noisy[i],
            renderer={"code": Path(__file__)}, environment={"seed": 36},
        )
        assert report["encoded_frames"] == len(noisy)
        hashes.append(report["sha256"])
    assert hashes[0] == hashes[1]
