import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "text_layers.py"


def run(cmd, check=True):
    result = subprocess.run([str(part) for part in cmd], cwd=ROOT, capture_output=True, text=True)
    if check and result.returncode != 0:
        raise AssertionError(f"command failed: {cmd}\nstdout: {result.stdout}\nstderr: {result.stderr}")
    return result


def write_fixture(tmp_path: Path) -> tuple[Path, Path]:
    captions = tmp_path / "captions.json"
    captions.write_text(json.dumps({"captions": [
        {"id": "c1", "text": "A clean caption.", "start": 0, "end": 1.2, "family": "fast-chunk-pop"},
        {"id": "c2", "text": "Second line.", "start": 1.2667, "end": 2.4667, "family": "broadcast-subtitle"},
        {"id": "c3", "text": "Third line.", "start": 2.5334, "end": 3.7334, "family": "fast-chunk-pop"},
    ]}))
    overlays = tmp_path / "overlays.json"
    overlays.write_text(json.dumps({"overlays": [
        {"id": "o1", "role": "lower-third", "text": "Presenter name", "start": 4, "end": 6},
    ]}))
    return captions, overlays


def test_compile_outputs_sidecars_layers_and_clean_lint(tmp_path):
    captions, overlays = write_fixture(tmp_path)
    out = tmp_path / "out"
    result = run([sys.executable, TOOL, "compile", "--captions", captions, "--overlays", overlays,
                  "--kit", "fast-social", "--profile", "shorts", "--duration", "45", "--out-dir", out, "--json"])
    summary = json.loads(result.stdout)
    assert summary["ok"] is True
    assert summary["kit"] == "fast-social"
    assert summary["captions"] == 3 and summary["overlays"] == 1
    files = {entry["path"]: entry for entry in summary["files"]}
    for name in ["captions.srt", "captions.vtt", "captions.ass", "overlays.ass", "layers.json"]:
        assert name in files
        assert (out / name).is_file()
        assert files[name]["sha256"]
    assert summary["floor_report"]["summary"]["fail"] == 0, result.stdout
    srt = (out / "captions.srt").read_text()
    assert "00:00:00,000 --> 00:00:01,200" in srt and "A clean caption." in srt
    vtt = (out / "captions.vtt").read_text()
    assert vtt.startswith("WEBVTT")
    ass = (out / "captions.ass").read_text()
    assert "PlayResX: 1080" in ass and "Dialogue:" in ass and "\\pos(" in ass
    layers = json.loads((out / "layers.json").read_text())
    assert layers["schema"] == "vrooli.video.text-layers/v1"
    text = layers["text"]
    assert text["kit"] == "fast-social" and text["profile"] == "shorts"
    assert [entry["id"] for entry in text["families"]] == ["broadcast-subtitle", "fast-chunk-pop"]
    # Every compiled layer sits inside the shorts safe rectangle (x 96..984, y 120..1620).
    for layer in text["layers"]:
        b = layer["bbox"]
        assert b["x"] >= 96 and b["y"] >= 120 and b["x"] + b["width"] <= 984 and b["y"] + b["height"] <= 1620, layer
    lint = run([sys.executable, TOOL, "lint", out / "layers.json", "--json"])
    assert json.loads(lint.stdout)["ok"] is True


def test_compile_rejects_unknown_kit_profile_and_role(tmp_path):
    captions, overlays = write_fixture(tmp_path)
    out = tmp_path / "out"
    for extra in [
        ["--kit", "does-not-exist"],
        ["--profile", "does-not-exist"],
    ]:
        bad = run([sys.executable, TOOL, "compile", "--captions", captions, "--out-dir", out, *extra], check=False)
        assert bad.returncode != 0
        assert "unknown" in bad.stderr.lower()
    bad_overlay = tmp_path / "bad-overlay.json"
    bad_overlay.write_text(json.dumps({"overlays": [{"id": "x", "role": "not-a-role", "text": "Hi", "start": 0, "end": 1}]}))
    bad = run([sys.executable, TOOL, "compile", "--captions", captions, "--overlays", bad_overlay, "--out-dir", out], check=False)
    assert bad.returncode != 0
    assert "unknown role" in bad.stderr


def test_lint_catches_planted_text_defects(tmp_path):
    captions, overlays = write_fixture(tmp_path)
    out = tmp_path / "out"
    run([sys.executable, TOOL, "compile", "--captions", captions, "--overlays", overlays,
         "--kit", "fast-social", "--profile", "shorts", "--duration", "45", "--out-dir", out])
    record = json.loads((out / "layers.json").read_text())
    text = record["text"]
    text["captions"][1]["text"] = "This caption is far too long and fast to read in under a second."
    text["captions"][1]["end"] = 2.0
    text["captions"][1]["lines"] = ["This caption is far too long and fast to read in under a second."]
    text["captions"].append({"id": "c4", "text": "Tiny", "start": 2.05, "end": 2.25, "family": "broadcast-subtitle", "family_class": "sentence"})
    text["layers"][0]["bbox"] = {"x": 900, "y": 150, "width": 400, "height": 100}
    text["layers"].append({"id": "cap-clash", "role": "caption", "start": 4, "end": 5, "bbox": {"x": 200, "y": 850, "width": 300, "height": 100}})
    text["layers"].append({"id": "lt-clash", "role": "lower-third", "start": 4, "end": 5, "bbox": {"x": 210, "y": 860, "width": 300, "height": 100}})
    text["animations"][0]["ease"] = "linear"
    text["contrast_samples"].append({"id": "low", "fg": "#777777", "bg": "#888888"})
    text["families"] = [{"id": "fast-chunk-pop", "class": "chunk"}]
    defective = tmp_path / "defective.json"
    defective.write_text(json.dumps(record))
    result = run([sys.executable, TOOL, "lint", defective, "--json"], check=False)
    assert result.returncode == 1
    report = json.loads(result.stdout)
    failed = {entry["rule_id"] for entry in report["floor_report"]["results"] if entry["verdict"] == "fail"}
    for rule_id in [
        "caption-line-limit", "caption-reading-speed", "caption-min-duration", "text-safe-zone",
        "overlay-caption-clash", "overlay-linear-ease", "text-contrast", "caption-family-variety",
    ]:
        assert rule_id in failed, f"{rule_id} not in {failed}"


def test_long_single_family_film_is_rejected_and_short_one_is_allowed(tmp_path):
    captions = tmp_path / "single.json"
    captions.write_text(json.dumps({"captions": [
        {"id": "c1", "text": "One caption.", "start": 0, "end": 1.25, "family": "fast-chunk-pop"},
    ]}))
    short_out = tmp_path / "short"
    short_run = run([sys.executable, TOOL, "compile", "--captions", captions, "--kit", "fast-social",
                     "--profile", "shorts", "--duration", "20", "--out-dir", short_out])
    assert short_run.returncode == 0
    long_out = tmp_path / "long"
    long_run = run([sys.executable, TOOL, "compile", "--captions", captions, "--kit", "fast-social",
                    "--profile", "shorts", "--duration", "45", "--out-dir", long_out], check=False)
    assert long_run.returncode == 1
