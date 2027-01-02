#!/usr/bin/env python3
"""Deterministic HTML composition renderer.

A composition is a directory with `index.html` (plus local assets) that exposes
`window.__renderAt(seconds)` and synchronously reflects that time in the DOM.
The renderer drives Chrome over the DevTools protocol one frame at a time and
pipes JPEG frames to FFmpeg, so no CSS wall-clock transition or screen
recorder timing leaks into the film.

It outputs a silent picture master plus a receipt that pins the composition
bytes, Chrome identity, dimensions, frame count and output SHA-256. Audio is
owned by scene_audio.py / film.py, not this renderer.
"""
from __future__ import annotations

import argparse
import base64
import datetime as dt
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

try:
    import websocket  # type: ignore
except ImportError as error:  # pragma: no cover - environment guard
    websocket = None
    _websocket_import_error = error
else:
    _websocket_import_error = None

SCHEMA = "vrooli.media.html-film-receipt/v1"


class HtmlFilmError(Exception):
    pass


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def tree_hashes(root: Path) -> list[dict]:
    files = []
    for path in sorted(root.rglob("*")):
        if not path.is_file() or path.name.startswith("."):
            continue
        files.append({
            "path": path.relative_to(root).as_posix(),
            "size_bytes": path.stat().st_size,
            "sha256": sha256_file(path),
        })
    return files


def which_or_fail(name: str, explicit: str | None = None) -> str:
    found = explicit or shutil.which(name)
    if not found:
        raise HtmlFilmError(f"{name} not found; pass --{name} or install it on PATH")
    return str(Path(found).resolve())


def find_chrome(explicit: str | None = None) -> str:
    if explicit:
        return which_or_fail("chrome", explicit)
    candidates = [
        os.environ.get("HTML_FILM_CHROME"),
        shutil.which("google-chrome"),
        shutil.which("google-chrome-stable"),
        shutil.which("chromium"),
        shutil.which("chromium-browser"),
    ]
    for candidate in candidates:
        if candidate:
            return str(Path(candidate).resolve())
    raise HtmlFilmError("Chrome/Chromium not found; set HTML_FILM_CHROME or pass --chrome")


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


class ChromeSession:
    def __init__(self, chrome: str, width: int, height: int, headless: bool = True):
        if websocket is None:
            raise HtmlFilmError(f"python websocket-client is required: {_websocket_import_error}")
        self.chrome = chrome
        self.width = width
        self.height = height
        self.headless = headless
        self.port = free_port()
        self.user_data = tempfile.mkdtemp(prefix="html-film-chrome-")
        self.process = None
        self.ws = None
        self.next_id = 0

    def __enter__(self):
        args = [
            self.chrome,
            f"--remote-debugging-port={self.port}",
            "--remote-allow-origins=*",
            "--no-first-run",
            "--no-default-browser-check",
            "--disable-background-networking",
            "--disable-component-update",
            "--disable-sync",
            "--disable-extensions",
            "--disable-dev-shm-usage",
            "--hide-scrollbars",
            "--force-color-profile=srgb",
            "--allow-file-access-from-files",
            "--mute-audio",
            f"--window-size={self.width},{self.height}",
            f"--user-data-dir={self.user_data}",
            "about:blank",
        ]
        if self.headless:
            args.insert(1, "--headless=new")
        if os.geteuid() == 0:
            args.insert(1, "--no-sandbox")
        self.process = subprocess.Popen(args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        target = self._wait_for_target()
        self.ws = websocket.create_connection(target, timeout=60, suppress_origin=True)
        self.call("Emulation.setDeviceMetricsOverride", {
            "width": self.width, "height": self.height, "deviceScaleFactor": 1, "mobile": False,
        })
        self.call("Page.enable")
        self.call("Runtime.enable")
        return self

    def __exit__(self, *exc):
        if self.ws is not None:
            try:
                self.call("Browser.close")
            except Exception:
                pass
            try:
                self.ws.close()
            except Exception:
                pass
        if self.process is not None:
            try:
                self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.kill()
        shutil.rmtree(self.user_data, ignore_errors=True)

    def _wait_for_target(self):
        deadline = time.time() + 20
        while time.time() < deadline:
            try:
                completed = subprocess.run(
                    ["curl", "-sf", f"http://127.0.0.1:{self.port}/json/list"],
                    capture_output=True, text=True, timeout=2,
                )
                if completed.returncode == 0:
                    for target in json.loads(completed.stdout):
                        if target.get("type") == "page" and target.get("webSocketDebuggerUrl"):
                            return target["webSocketDebuggerUrl"]
            except Exception:
                pass
            if self.process is not None and self.process.poll() is not None:
                raise HtmlFilmError("Chrome exited before the DevTools endpoint was ready")
            time.sleep(0.1)
        raise HtmlFilmError("timed out waiting for Chrome DevTools endpoint")

    def call(self, method: str, params: dict | None = None):
        self.next_id += 1
        request_id = self.next_id
        self.ws.send(json.dumps({"id": request_id, "method": method, "params": params or {}}))
        while True:
            message = json.loads(self.ws.recv())
            if message.get("id") != request_id:
                continue
            if "error" in message:
                raise HtmlFilmError(f"{method}: {message['error'].get('message', message['error'])}")
            return message.get("result", {})

    def evaluate(self, expression: str, *, await_promise: bool = False):
        result = self.call("Runtime.evaluate", {
            "expression": expression,
            "returnByValue": True,
            "awaitPromise": await_promise,
        })
        if "exceptionDetails" in result:
            details = result["exceptionDetails"]
            text = details.get("text") or ""
            exception = details.get("exception", {}).get("description")
            raise HtmlFilmError(f"composition script error: {exception or text}")
        return result.get("result", {}).get("value")

    def navigate(self, url: str, settle: str = "window.__renderAt && document.readyState === 'complete'"):
        self.call("Page.navigate", {"url": url})
        deadline = time.time() + 30
        while time.time() < deadline:
            try:
                if self.evaluate(f"Boolean({settle})"):
                    return
            except HtmlFilmError:
                pass
            time.sleep(0.05)
        raise HtmlFilmError(f"composition did not become ready: expected {settle}")

    def screenshot(self, fmt: str = "jpeg", quality: int = 92) -> bytes:
        params = {"format": fmt, "fromSurface": True, "captureBeyondViewport": False}
        if fmt == "jpeg":
            params["quality"] = quality
        shot = self.call("Page.captureScreenshot", params)
        return base64.b64decode(shot["data"])


def render(
    composition: Path,
    out: Path,
    *,
    duration: float,
    fps: int = 30,
    width: int = 1920,
    height: int = 1080,
    seed: int = 0,
    chrome_bin: str | None = None,
    ffmpeg_bin: str | None = None,
    title: str | None = None,
    quality: int = 92,
    crf: int = 16,
    keep_frames: bool = False,
    storyboard_times: list[float] | None = None,
    encode: bool = True,
    audit: bool = False,
    audit_times: list[float] | None = None,
    min_text_px: float | None = None,
) -> dict:
    composition = Path(composition).resolve()
    out = Path(out).resolve()
    index = composition / "index.html"
    if not index.is_file():
        raise HtmlFilmError(f"{composition} must contain index.html")
    if duration <= 0:
        raise HtmlFilmError("duration must be positive")
    if fps <= 0:
        raise HtmlFilmError("fps must be positive")
    if out.exists() and any(out.iterdir()):
        raise HtmlFilmError(f"{out} is not empty; choose a new output directory")
    out.mkdir(parents=True, exist_ok=True)

    chrome = find_chrome(chrome_bin)
    ffmpeg = which_or_fail("ffmpeg", ffmpeg_bin)
    chrome_version = subprocess.run([chrome, "--version"], capture_output=True, text=True).stdout.strip()
    frame_count = max(1, round(duration * fps))
    started = utc_now()
    clock = time.monotonic()
    url = index.as_uri() + f"?fps={fps}&duration={duration}&width={width}&height={height}&seed={seed}"

    picture = out / "silent.mp4"
    frames_dir = out / "frames" if keep_frames else None
    shot_frames: dict[str, dict] = {}
    storyboard_targets = sorted({round(float(t) * fps) for t in (storyboard_times or [])})
    storyboard_dir = out / "storyboard"
    if storyboard_times:
        storyboard_dir.mkdir(parents=True, exist_ok=True)

    encode_cmd = [
        ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
        "-f", "image2pipe", "-vcodec", "mjpeg", "-framerate", str(fps), "-i", "-",
        "-an", "-c:v", "libx264", "-preset", "medium", "-crf", str(crf),
        "-pix_fmt", "yuv420p", "-r", str(fps), "-movflags", "+faststart",
    ]
    if title:
        encode_cmd += ["-metadata", f"title={title}"]
    encode_cmd.append(str(picture))

    audit_summary = None
    with ChromeSession(chrome, width, height) as chrome_session:
        chrome_session.navigate(url)
        chrome_session.evaluate(
            "(async () => { if (document.fonts && document.fonts.ready) await document.fonts.ready;"
            " const images = Array.from(document.images);"
            " await Promise.all(images.map(img => img.complete ? Promise.resolve() :"
            " new Promise(resolve => { img.addEventListener('load', resolve, {once:true});"
            " img.addEventListener('error', resolve, {once:true}); }))); return true; })()",
            await_promise=True,
        )
        if audit:
            times = audit_times or [round(duration * i / 9, 3) for i in range(10)]
            times = sorted({float(t) for t in times if 0 <= float(t) <= duration})
            minimum = min_text_px if min_text_px is not None else round(0.026 * min(width, height), 2)
            per_time, total = collect_audit_issues(chrome_session, times, minimum)
            report = {
                "schema": "vrooli.media.composition-audit/v1",
                "ok": len(total) == 0,
                "composition": str(composition),
                "width": width,
                "height": height,
                "duration_seconds": duration,
                "fps": fps,
                "sampled_times": times,
                "minimum_text_px": minimum,
                "issue_count": len(total),
                "issues": total,
                "per_time": per_time,
                "limits": "Audits rendered DOM text geometry at sampled times. It catches off-canvas text, clipped text, text overlap, tiny DOM text, known page-chrome patterns and text colliding with elements marked data-audit-collide; it does not judge taste or inspect elements that are not marked.",
            }
            (out / "audit.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
            if not report["ok"]:
                raise HtmlFilmError(
                    f"composition audit failed with {len(total)} issue(s); see {out / 'audit.json'}"
                )
            audit_summary = {
                "schema": report["schema"],
                "ok": True,
                "issue_count": 0,
                "sampled_times": times,
                "minimum_text_px": minimum,
                "report": "audit.json",
            }
        target_frames = set(storyboard_targets) if not encode else set()
        frame_iter = range(frame_count) if encode else sorted(target_frames)
        encoder = subprocess.Popen(encode_cmd, stdin=subprocess.PIPE, stderr=subprocess.PIPE) if encode else None
        try:
            for frame in frame_iter:
                seconds = frame / fps
                chrome_session.evaluate(
                    f"Promise.resolve(window.__renderAt({seconds!r})).then(() => true)",
                    await_promise=True,
                )
                image = chrome_session.screenshot("jpeg", quality)
                if encoder is not None:
                    if encoder.stdin is None:
                        raise HtmlFilmError("ffmpeg stdin closed")
                    encoder.stdin.write(image)
                if frames_dir is not None:
                    frames_dir.mkdir(parents=True, exist_ok=True)
                    (frames_dir / f"frame-{frame:05d}.jpg").write_bytes(image)
                if frame in storyboard_targets:
                    (storyboard_dir / f"t-{seconds:06.2f}.jpg").write_bytes(image)
                    shot_frames[f"{seconds:.2f}"] = {"frame": frame, "bytes": len(image)}
            if encoder is not None:
                encoder.stdin.close()
                stderr = encoder.stderr.read().decode("utf-8", "replace") if encoder.stderr else ""
                if encoder.wait() != 0:
                    raise HtmlFilmError(f"ffmpeg failed ({encoder.returncode}): {stderr.strip()[:800]}")
        except Exception:
            if encoder is not None:
                try:
                    encoder.kill()
                except Exception:
                    pass
            raise

    if encode:
        probe = subprocess.run(
            ["ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", str(picture)],
            capture_output=True, text=True, check=True,
        )
        media = json.loads(probe.stdout or "{}")
        output_record = {
            "path": picture.name,
            "size_bytes": picture.stat().st_size,
            "sha256": sha256_file(picture),
        }
    else:
        media = {}
        output_record = {"path": "", "size_bytes": 0, "sha256": ""}
    receipt = {
        "schema": SCHEMA,
        "title": title or composition.name,
        "tool": "tools/media-production/html_film.py",
        "started_at": started,
        "finished_at": utc_now(),
        "wall_seconds": round(time.monotonic() - clock, 3),
        "composition": str(composition),
        "composition_files": tree_hashes(composition),
        "duration_seconds": frame_count / fps,
        "fps": fps,
        "width": width,
        "height": height,
        "frame_count": frame_count,
        "seed": seed,
        "chrome": {"path": chrome, "version": chrome_version},
        "ffmpeg": ffmpeg,
        "output": output_record,
        "probe": {
            "duration": media.get("format", {}).get("duration"),
            "streams": [
                {key: stream.get(key) for key in ("codec_type", "codec_name", "width", "height", "r_frame_rate", "pix_fmt")}
                for stream in media.get("streams", [])
            ],
        },
        "storyboard": shot_frames,
        "note": "Silent picture master. Render receipts establish technical reproducibility, not aesthetic quality.",
    }
    if audit_summary is not None:
        receipt["audit"] = audit_summary
    (out / "receipt.json").write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    return receipt


AUDIT_JS = r"""
(() => {
  const W = window.innerWidth, H = window.innerHeight;
  const minPx = window.__auditMinTextPx || 0;
  const dead = (el) => {
    if (!el || el.nodeType !== 1) return true;
    const s = getComputedStyle(el);
    if (s.display === 'none' || s.visibility === 'hidden' || parseFloat(s.opacity || '1') < 0.02) return true;
    if (el.closest('[data-audit="ignore"]')) return true;
    return false;
  };
  const visible = (el) => {
    let node = el;
    while (node && node.nodeType === 1) {
      if (dead(node)) return false;
      const s = getComputedStyle(node);
      if (s.clipPath && s.clipPath !== 'none' && /inset\([^)]*100%/.test(s.clipPath)) return false;
      node = node.parentElement;
    }
    return true;
  };
  const describe = (el) => {
    if (!el) return '';
    let out = el.tagName.toLowerCase();
    if (el.id) out += '#' + el.id;
    if (el.classList && el.classList.length) out += '.' + Array.from(el.classList).slice(0, 2).join('.');
    return out;
  };
  const roundRect = (r) => ({x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height)});
  const nodes = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  let node;
  while ((node = walker.nextNode())) {
    const text = (node.textContent || '').replace(/\s+/g, ' ').trim();
    if (!text) continue;
    const el = node.parentElement;
    if (!el || ['SCRIPT', 'STYLE', 'NOSCRIPT'].includes(el.tagName)) continue;
    if (!visible(el)) continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    const rects = Array.from(range.getClientRects()).filter(r => r.width > 0 && r.height > 0);
    if (!rects.length) continue;
    const s = getComputedStyle(el);
    nodes.push({el, text, rects, fontSize: parseFloat(s.fontSize || '0'), color: s.color, tag: el.tagName});
  }
  const issues = [];
  for (const item of nodes) {
    const r = item.rects[0];
    if (r.left < -1 || r.top < -1 || r.right > W + 1 || r.bottom > H + 1) {
      issues.push({type: 'off_canvas', text: item.text.slice(0, 80), selector: describe(item.el), rect: roundRect(r)});
    }
    // Clipping by an overflow-hidden/auto box on the element or an ancestor.
    let anc = item.el;
    while (anc && anc !== document.body) {
      const as = getComputedStyle(anc);
      if (/(hidden|clip|auto|scroll)/.test(as.overflow + ' ' + as.overflowX + ' ' + as.overflowY)) {
        const ar = anc.getBoundingClientRect();
        for (const rr of item.rects) {
          if (rr.left < ar.left - 2 || rr.top < ar.top - 2 || rr.right > ar.right + 2 || rr.bottom > ar.bottom + 2) {
            issues.push({type: 'clipped_text', text: item.text.slice(0, 80), selector: describe(item.el), ancestor: describe(anc), rect: roundRect(rr), clip: roundRect(ar)});
            break;
          }
        }
      }
      anc = anc.parentElement;
    }
    if (minPx && item.fontSize < minPx - 0.01) {
      issues.push({type: 'tiny_text', text: item.text.slice(0, 80), selector: describe(item.el), fontSize: Math.round(item.fontSize * 10) / 10, minimum: Math.round(minPx * 10) / 10, rect: roundRect(r)});
    }
    // Page-chrome tell: stretched all-caps label in an outer band, or a scene-counter label.
    const s = getComputedStyle(item.el);
    const letter = parseFloat(s.letterSpacing || '0');
    const upper = item.text === item.text.toUpperCase() && /[A-Z]/.test(item.text);
    const outer = r.left < W * 0.12 || r.right > W * 0.88 || r.top < H * 0.10 || r.bottom > H * 0.90;
    if (item.fontSize < H * 0.04 && (upper && letter > item.fontSize * 0.06 || /^\s*(0?\d{1,2})\s*[\/·-]\s*\w+/.test(item.text)) && outer) {
      issues.push({type: 'page_chrome', text: item.text.slice(0, 80), selector: describe(item.el), rect: roundRect(r)});
    }
  }
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      const a = nodes[i], b = nodes[j];
      if (a.el === b.el && a.el.hasAttribute('data-audit-allow-overlap')) continue;
      for (const ra of a.rects) for (const rb of b.rects) {
        const ix = Math.min(ra.right, rb.right) - Math.max(ra.left, rb.left);
        const iy = Math.min(ra.bottom, rb.bottom) - Math.max(ra.top, rb.top);
        if (ix > 4 && iy > 4) {
          issues.push({type: 'text_overlap', a: a.text.slice(0, 50), b: b.text.slice(0, 50), selectorA: describe(a.el), selectorB: describe(b.el), overlap: {width: Math.round(ix), height: Math.round(iy)}});
        }
      }
    }
  }
  // Optional foreground-graphic collision check: mark icons/badges/decoration with
  // data-audit-collide to catch SVG/image elements overlapping rendered text.
  // Strikes and intentional overlays can opt out with data-audit-allow-overlap.
  const colliders = Array.from(document.querySelectorAll('[data-audit-collide]'));
  for (const col of colliders) {
    if (!visible(col) || col.hasAttribute('data-audit-allow-overlap')) continue;
    const cr = col.getBoundingClientRect();
    if (cr.width <= 1 || cr.height <= 1) continue;
    for (const item of nodes) {
      if (col === item.el || col.contains(item.el) || item.el.contains(col)) continue;
      for (const rr of item.rects) {
        const ix = Math.min(cr.right, rr.right) - Math.max(cr.left, rr.left);
        const iy = Math.min(cr.bottom, rr.bottom) - Math.max(cr.top, rr.top);
        if (ix > 4 && iy > 4) {
          issues.push({
            type: 'graphic_text_overlap',
            graphic: describe(col),
            text: item.text.slice(0, 80),
            selector: describe(item.el),
            overlap: {width: Math.round(ix), height: Math.round(iy)},
            rect: roundRect(cr),
          });
        }
      }
    }
  }
  // The `opacity` attribute is SVG-only: on an HTML element it has no effect, so an
  // author who drives text with setAttribute('opacity', ...) silently renders blank text.
  for (const el of document.querySelectorAll('[opacity]')) {
    if (el instanceof HTMLElement) {
      issues.push({
        type: 'opacity_attribute_on_html',
        selector: describe(el),
        text: (el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 60),
        note: 'opacity is a CSS property on HTML elements; the opacity attribute does nothing here. Use style.opacity.',
      });
    }
  }
  // Deduplicate repeated identical issues from wrapped inline nodes.
  const seen = new Set();
  return issues.filter(issue => {
    const key = JSON.stringify(issue);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
})()
"""


def collect_audit_issues(session: ChromeSession, times: list[float], minimum: float) -> tuple[list[dict], list[dict]]:
    per_time = []
    total = []
    seen_static = set()
    for t in times:
        session.evaluate(f"Promise.resolve(window.__renderAt({t!r})).then(() => true)", await_promise=True)
        session.evaluate(f"window.__auditMinTextPx = {minimum!r}; true")
        issues = session.evaluate(AUDIT_JS) or []
        # Structural (time-invariant) issues are reported once, not once per sample.
        keep = []
        for issue in issues:
            if issue.get("type") == "opacity_attribute_on_html":
                key = issue.get("selector")
                if key in seen_static:
                    continue
                seen_static.add(key)
            keep.append(issue)
        per_time.append({"time": t, "issues": keep})
        for issue in keep:
            total.append({"time": t, **issue})
    return per_time, total


def audit_composition(
    composition: Path,
    *,
    duration: float,
    fps: int = 30,
    width: int = 1920,
    height: int = 1080,
    times: list[float] | None = None,
    min_text_px: float | None = None,
    chrome_bin: str | None = None,
) -> dict:
    composition = Path(composition).resolve()
    index = composition / "index.html"
    if not index.is_file():
        raise HtmlFilmError(f"{composition} must contain index.html")
    if duration <= 0:
        raise HtmlFilmError("duration must be positive")
    if times is None:
        count = 10
        times = [round(duration * i / (count - 1), 3) for i in range(count)]
    times = sorted({float(t) for t in times if 0 <= float(t) <= duration})
    if not times:
        raise HtmlFilmError("no audit times fall inside the duration")
    minimum = min_text_px if min_text_px is not None else round(0.026 * min(width, height), 2)
    chrome = find_chrome(chrome_bin)
    url = index.as_uri() + f"?fps={fps}&duration={duration}&width={width}&height={height}&seed=0"
    with ChromeSession(chrome, width, height) as session:
        session.navigate(url)
        session.evaluate(
            "(async () => { if (document.fonts && document.fonts.ready) await document.fonts.ready;"
            " await Promise.all(Array.from(document.images).map(img => img.complete ? Promise.resolve() :"
            " new Promise(resolve => { img.addEventListener('load', resolve, {once:true});"
            " img.addEventListener('error', resolve, {once:true}); }))); return true; })()",
            await_promise=True,
        )
        per_time, total = collect_audit_issues(session, times, minimum)
    return {
        "schema": "vrooli.media.composition-audit/v1",
        "ok": len(total) == 0,
        "composition": str(composition),
        "width": width,
        "height": height,
        "duration_seconds": duration,
        "fps": fps,
        "sampled_times": times,
        "minimum_text_px": minimum,
        "issue_count": len(total),
        "issues": total,
        "per_time": per_time,
        "limits": "Audits rendered DOM text geometry at sampled times. It catches off-canvas text, clipped text, text overlap, tiny DOM text, known page-chrome patterns and text colliding with elements marked data-audit-collide; it does not judge taste or inspect elements that are not marked.",
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    for name, help_text in (("render", "Render an HTML composition to a silent MP4 master"),
                            ("storyboard", "Render sampled Storyboard frames without encoding video")):
        command = sub.add_parser(name, help=help_text)
        command.add_argument("composition")
        command.add_argument("--out", required=True)
        command.add_argument("--duration", type=float, required=True)
        command.add_argument("--fps", type=int, default=30)
        command.add_argument("--width", type=int, default=1920)
        command.add_argument("--height", type=int, default=1080)
        command.add_argument("--seed", type=int, default=0)
        command.add_argument("--title")
        command.add_argument("--chrome")
        command.add_argument("--ffmpeg")
        command.add_argument("--quality", type=int, default=92)
        command.add_argument("--crf", type=int, default=16)
        command.add_argument("--keep-frames", action="store_true")
        command.add_argument("--times", default="0,1,2,4,8,12,16,20,24,28",
                             help="Comma-separated storyboard times in seconds")
        command.add_argument("--audit", action="store_true",
                              help="For render: audit DOM text geometry at sampled times and fail before encoding on defects")
        command.add_argument("--audit-times", default="",
                             help="For render --audit: comma-separated sampled times; default 10 spread samples")
        command.add_argument("--min-text-px", type=float, default=None,
                             help="For render --audit: minimum DOM text pixels; default from frame size")
        command.add_argument("--json", action="store_true")
    audit_parser = sub.add_parser("audit", help="Audit rendered DOM text geometry for layout/chrome defects")
    audit_parser.add_argument("composition")
    audit_parser.add_argument("--duration", type=float, required=True)
    audit_parser.add_argument("--fps", type=int, default=30)
    audit_parser.add_argument("--width", type=int, default=1920)
    audit_parser.add_argument("--height", type=int, default=1080)
    audit_parser.add_argument("--times", default="", help="Comma-separated times; defaults to 10 spread samples")
    audit_parser.add_argument("--min-text-px", type=float, default=None)
    audit_parser.add_argument("--chrome")
    audit_parser.add_argument("--json", action="store_true")
    args = parser.parse_args()
    try:
        if args.cmd == "audit":
            times = [float(item) for item in args.times.split(",") if item.strip()] if args.times else None
            report = audit_composition(
                Path(args.composition), duration=args.duration, fps=args.fps,
                width=args.width, height=args.height, times=times,
                min_text_px=args.min_text_px, chrome_bin=args.chrome,
            )
            if args.json:
                print(json.dumps(report, indent=2))
            else:
                if report["ok"]:
                    print(f"PASS: {len(report['sampled_times'])} sampled times, 0 layout defects")
                else:
                    for issue in report["issues"]:
                        print(f"FAIL t={issue['time']:g} {issue['type']}: {issue}")
                print(f"Result: {'PASS' if report['ok'] else 'FAIL'}")
            return 0 if report["ok"] else 1
        times = None
        if args.cmd == "storyboard":
            times = [float(item) for item in args.times.split(",") if item.strip()]
            times = [t for t in times if 0 <= t < args.duration]
            if not times:
                raise HtmlFilmError("no storyboard times fall inside the duration")
        receipt = render(
            Path(args.composition), Path(args.out),
            duration=args.duration, fps=args.fps, width=args.width, height=args.height,
            seed=args.seed, chrome_bin=args.chrome, ffmpeg_bin=args.ffmpeg,
            title=args.title, quality=args.quality, crf=args.crf,
            keep_frames=args.keep_frames and args.cmd == "render",
            storyboard_times=times,
            encode=args.cmd == "render",
            audit=args.audit and args.cmd == "render",
            audit_times=[float(item) for item in args.audit_times.split(",") if item.strip()] if args.audit_times else None,
            min_text_px=args.min_text_px if args.cmd == "render" else None,
        )
    except HtmlFilmError as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1
    if args.json:
        print(json.dumps(receipt, indent=2))
    else:
        output = receipt["output"]
        print(f"Rendered {receipt['frame_count']} frames at {receipt['fps']} fps")
        print(f"Picture: {Path(args.out).resolve() / output['path']} ({output['size_bytes']} bytes)")
        print(f"SHA-256: {output['sha256']}")
        if receipt["storyboard"]:
            print(f"Storyboard: {Path(args.out).resolve() / 'storyboard'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
