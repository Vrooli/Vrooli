import json
import shutil
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "html_film.py"


def chrome_available() -> bool:
    return any(shutil.which(name) for name in ("google-chrome", "google-chrome-stable", "chromium", "chromium-browser"))


def write_fixture(directory: Path) -> Path:
    directory.mkdir(parents=True, exist_ok=True)
    (directory / "index.html").write_text(
        """<!doctype html><html><head><style>
        html,body{margin:0;width:100%;height:100%;overflow:hidden;background:#f5f1e8;}
        #box{position:absolute;left:20px;top:30px;width:60px;height:60px;background:#e4572e;}
        </style></head><body><div id="box"></div>
        <script>
          window.__renderAt = (t) => {
            const box = document.getElementById('box');
            const p = Math.max(0, Math.min(1, t / 0.5));
            box.style.transform = `translateX(${Math.round(p * 80)}px)`;
            box.dataset.t = String(t);
          };
        </script></body></html>""",
        encoding="utf-8",
    )
    return directory


def test_html_film_renders_frames_and_receipt(tmp_path):
    if not chrome_available():
        return
    composition = write_fixture(tmp_path / "composition")
    out = tmp_path / "out"
    result = subprocess.run(
        [sys.executable, str(TOOL), "render", str(composition), "--out", str(out),
         "--duration", "0.4", "--fps", "5", "--width", "160", "--height", "90",
         "--title", "Tiny fixture", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert result.returncode == 0, result.stderr
    receipt = json.loads(result.stdout)
    assert receipt["schema"] == "vrooli.media.html-film-receipt/v1"
    assert receipt["frame_count"] == 2
    assert receipt["duration_seconds"] == 0.4
    assert receipt["width"] == 160 and receipt["height"] == 90
    assert receipt["chrome"]["version"]
    assert receipt["composition_files"]
    picture = out / "silent.mp4"
    assert picture.is_file() and receipt["output"]["sha256"]
    probe = subprocess.run(
        ["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
         "stream=width,height,r_frame_rate", "-of", "json", str(picture)],
        capture_output=True, text=True, check=True,
    )
    stream = json.loads(probe.stdout)["streams"][0]
    assert (stream["width"], stream["height"]) == (160, 90)
    assert stream["r_frame_rate"] == "5/1"


def test_html_film_refuses_non_empty_output_and_missing_hook(tmp_path):
    composition = write_fixture(tmp_path / "composition")
    out = tmp_path / "occupied"
    out.mkdir()
    (out / "existing.txt").write_text("keep")
    result = subprocess.run(
        [sys.executable, str(TOOL), "render", str(composition), "--out", str(out),
         "--duration", "0.2", "--fps", "2", "--width", "160", "--height", "90"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert result.returncode == 1
    assert "not empty" in result.stderr
    assert (out / "existing.txt").read_text() == "keep"

    broken = tmp_path / "broken"
    broken.mkdir()
    (broken / "index.html").write_text("<!doctype html><html><body>no hook</body></html>")
    result = subprocess.run(
        [sys.executable, str(TOOL), "render", str(broken), "--out", str(tmp_path / "broken-out"),
         "--duration", "0.2", "--fps", "2", "--width", "160", "--height", "90"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert result.returncode == 1
    assert "did not become ready" in result.stderr


def test_composition_audit_passes_clean_and_catches_layout_defects(tmp_path):
    if not chrome_available():
        return
    clean = tmp_path / "clean"
    clean.mkdir()
    (clean / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#0b1a2e;color:#edf3fd">
        <div id="title" style="position:absolute;left:200px;top:300px;font:600 120px Arial;width:900px">One clear claim</div>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    ok = subprocess.run(
        [sys.executable, str(TOOL), "audit", str(clean), "--duration", "1", "--width", "1920", "--height", "1080", "--times", "0", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert ok.returncode == 0, ok.stdout + ok.stderr
    report = json.loads(ok.stdout)
    assert report["ok"] is True and report["issue_count"] == 0

    broken = tmp_path / "broken"
    broken.mkdir()
    (broken / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#0b1a2e;color:#edf3fd;overflow:hidden">
        <div style="position:absolute;left:100px;top:100px;font:600 120px Arial;width:700px">Overlapping headline</div>
        <div style="position:absolute;left:140px;top:150px;font:600 120px Arial;width:700px">Second headline</div>
        <div style="position:absolute;left:1900px;top:500px;font:600 80px Arial">Off canvas</div>
        <div style="position:absolute;left:100px;top:800px;font:600 10px Arial">Tiny label</div>
        <div style="position:absolute;left:100px;top:1000px;width:400px;height:60px;overflow:hidden;font:600 120px Arial">Clipped text here</div>
        <span style="position:absolute;left:20px;top:20px;font:700 20px Arial;letter-spacing:.2em">AQUILA / 01</span>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    bad = subprocess.run(
        [sys.executable, str(TOOL), "audit", str(broken), "--duration", "1", "--width", "1920", "--height", "1080", "--times", "0", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert bad.returncode == 1, bad.stdout + bad.stderr
    report = json.loads(bad.stdout)
    types = {issue["type"] for issue in report["issues"]}
    assert {"text_overlap", "off_canvas", "clipped_text", "tiny_text", "page_chrome"} <= types


def test_composition_audit_catches_marked_graphic_colliding_with_text(tmp_path):
    if not chrome_available():
        return
    clean = tmp_path / "graphic-clean"
    clean.mkdir()
    (clean / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#f5f1e8;color:#161616">
        <div style="position:absolute;left:200px;top:300px;font:600 120px Arial;width:820px">Wordmark clear of icon</div>
        <svg data-audit-collide viewBox="0 0 100 100" width="100" height="100" style="position:absolute;left:1260px;top:320px"><circle cx="50" cy="50" r="44" fill="#de3f22"/></svg>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    ok = subprocess.run(
        [sys.executable, str(TOOL), "audit", str(clean), "--duration", "1", "--width", "1920", "--height", "1080", "--times", "0", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert ok.returncode == 0, ok.stdout + ok.stderr

    broken = tmp_path / "graphic-broken"
    broken.mkdir()
    (broken / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#f5f1e8;color:#161616">
        <div style="position:absolute;left:200px;top:300px;font:600 120px Arial;width:820px">Wordmark under icon</div>
        <svg data-audit-collide viewBox="0 0 100 100" width="160" height="160" style="position:absolute;left:520px;top:320px"><circle cx="50" cy="50" r="44" fill="#de3f22"/></svg>
        <svg data-audit-collide data-audit-allow-overlap viewBox="0 0 100 100" width="160" height="160" style="position:absolute;left:200px;top:320px"><rect width="100" height="100" fill="none" stroke="#161616"/></svg>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    bad = subprocess.run(
        [sys.executable, str(TOOL), "audit", str(broken), "--duration", "1", "--width", "1920", "--height", "1080", "--times", "0", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert bad.returncode == 1
    report = json.loads(bad.stdout)
    issues = [i for i in report["issues"] if i["type"] == "graphic_text_overlap"]
    assert issues and issues[0]["text"].startswith("Wordmark under icon")
    assert all(i["graphic"] != "svg#none" for i in issues)


def test_render_audit_fails_before_encoding_and_records_clean_report(tmp_path):
    if not chrome_available():
        return
    clean = tmp_path / "clean-audit"
    clean.mkdir()
    (clean / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#0b1a2e;color:#edf3fd">
        <div style="position:absolute;left:20px;top:30px;font:600 28px Arial">Clean claim</div>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    out = tmp_path / "clean-out"
    ok = subprocess.run(
        [sys.executable, str(TOOL), "render", str(clean), "--out", str(out),
         "--duration", "0.3", "--fps", "2", "--width", "480", "--height", "270",
         "--audit", "--audit-times", "0,0.15", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert ok.returncode == 0, ok.stdout + ok.stderr
    receipt = json.loads(ok.stdout)
    assert receipt["audit"]["ok"] is True and receipt["audit"]["issue_count"] == 0
    assert (out / "audit.json").is_file()

    broken = tmp_path / "broken-audit"
    broken.mkdir()
    (broken / "index.html").write_text(
        """<!doctype html><html><body style="margin:0;background:#0b1a2e;color:#edf3fd">
        <div style="position:absolute;left:5px;top:5px;font:600 26px Arial">Overlapping one</div>
        <div style="position:absolute;left:10px;top:12px;font:600 26px Arial">Overlapping two</div>
        <script>window.__renderAt = (t) => true;</script></body></html>""",
        encoding="utf-8",
    )
    out2 = tmp_path / "broken-out"
    bad = subprocess.run(
        [sys.executable, str(TOOL), "render", str(broken), "--out", str(out2),
         "--duration", "0.3", "--fps", "2", "--width", "480", "--height", "270",
         "--audit", "--audit-times", "0", "--json"],
        cwd=ROOT, capture_output=True, text=True,
    )
    assert bad.returncode == 1
    assert "audit failed" in bad.stderr
    assert (out2 / "audit.json").is_file()
    assert not (out2 / "silent.mp4").exists()


def test_html_film_tool_is_documented_in_adapter_catalog():
    adapters = json.loads(
        (ROOT / "templates" / "video" / "adapters" / "html-film.json").read_text(encoding="utf-8")
    )
    assert adapters["id"] == "html-film"
    assert adapters["kind"] == "compositor"
    assert adapters["deterministic_seed"] is True
    assert adapters["render_receipts"] is True
    assert adapters["source_project_export"] is True
    assert adapters["status"] == "available"


def test_audit_flags_opacity_attribute_on_html(tmp_path):
    """A no-op opacity attribute on an HTML element renders blank text; the audit must catch it."""
    if not chrome_available():
        return
    sys.path.insert(0, str(HERE))
    import html_film
    comp = tmp_path / "bad"
    comp.mkdir(parents=True)
    (comp / "index.html").write_text(
        """<!doctype html><html><head><meta charset=utf-8><style>
        html,body{margin:0;width:1920px;height:1080px;background:#111;}
        h1{position:absolute;top:400px;left:0;width:1920px;text-align:center;color:#fff;
           font:700 80px sans-serif;opacity:0;}
        </style></head><body><h1 id="t">Hidden by a no-op attribute</h1>
        <script>
          window.__renderAt = (t) => { document.getElementById('t').setAttribute('opacity', '1'); };
          window.__renderAt(0);
        </script></body></html>""",
        encoding="utf-8",
    )
    report = html_film.audit_composition(comp, duration=10, times=[1.0, 5.0])
    types = {issue["type"] for issue in report["issues"]}
    assert "opacity_attribute_on_html" in types
    assert not report["ok"]
