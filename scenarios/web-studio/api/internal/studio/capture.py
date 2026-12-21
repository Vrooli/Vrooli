#!/usr/bin/env python3
"""Real capture adapter for one exact Web Studio version.

Uses headless Chromium via Playwright when available. Reports only measured
values; Lighthouse scores are omitted (and labelled unavailable) unless the
lighthouse CLI exists on the host.
"""
import argparse
import json
import os
import re
import shutil
import sys
import time
from pathlib import Path

PLACEHOLDER_RE = re.compile(
    r"(illustrative|lorem ipsum|placeholder|operator approval|sample only|sample session|design proposal v\d|v0\.0|checksum with release|signing disclosed|todo:|fixme)",
    re.I,
)
VIEWPORTS = [(1440, 960, "desktop"), (390, 844, "mobile"), (320, 700, "narrow")]


def find_chrome():
    for name in ("google-chrome", "google-chrome-stable", "chromium", "chromium-browser"):
        p = shutil.which(name)
        if p:
            return p
    for p in ("/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium"):
        if os.path.exists(p):
            return p
    return None


def image_capture(src, out):
    from PIL import Image
    im = Image.open(src)
    w, h = im.size
    out.mkdir(parents=True, exist_ok=True)
    rgb = im.convert("RGB")
    tw = min(640, w)
    th = max(1, round(h * tw / w))
    thumb = rgb.resize((tw, th), Image.LANCZOS)
    thumb.save(out / "thumb.webp", "WEBP", quality=84, method=6)
    return {"engine": "pillow", "image": {"width": w, "height": h}}


def html_capture(url, out):
    from playwright.sync_api import sync_playwright
    out.mkdir(parents=True, exist_ok=True)
    chrome = find_chrome()
    args = ["--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage"]
    if chrome:
        args.append("--ignore-certificate-errors")
    console_errors = []
    page_errors = []
    failed_requests = []
    results = {}
    screenshots = {}
    html_extra = {}

    with sync_playwright() as p:
        launch_kwargs = {"headless": True, "args": args}
        if chrome:
            launch_kwargs["executable_path"] = chrome
        browser = p.chromium.launch(**launch_kwargs)
        try:
            for width, height, key in VIEWPORTS:
                ctx = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=1)
                page = ctx.new_page()
                page.on("console", lambda m: console_errors.append(m.text[:300]) if m.type == "error" else None)
                page.on("pageerror", lambda e: page_errors.append(str(e)[:300]))
                page.on("requestfailed", lambda r: failed_requests.append(r.url[:200]))
                page.add_init_script("""
                  window.__wsMetrics = { lcp: 0, cls: 0, tbt: 0, longtasks: 0 };
                  try {
                    new PerformanceObserver((list) => {
                      for (const e of list.getEntries()) { window.__wsMetrics.lcp = Math.max(window.__wsMetrics.lcp, e.startTime || 0); }
                    }).observe({type:'largest-contentful-paint', buffered:true});
                  } catch (_) {}
                  try {
                    new PerformanceObserver((list) => {
                      for (const e of list.getEntries()) { if (!e.hadRecentInput) window.__wsMetrics.cls += e.value || 0; }
                    }).observe({type:'layout-shift', buffered:true});
                  } catch (_) {}
                  try {
                    new PerformanceObserver((list) => {
                      for (const e of list.getEntries()) { const d = (e.duration || 0); if (d > 50) { window.__wsMetrics.tbt += (d - 50); window.__wsMetrics.longtasks += 1; } }
                    }).observe({type:'longtask', buffered:true});
                  } catch (_) {}
                """)
                page.goto(url, wait_until="load", timeout=60000)
                # Match the detail frame. The author shell owns stage reflow.
                page.evaluate("""() => {
                  if (document.querySelector('[data-ws-region="topbar" i], [data-ws-region="sidebar" i]')) {
                    document.documentElement.setAttribute('data-ws-docked', '');
                  }
                }""")
                try:
                    page.wait_for_load_state("networkidle", timeout=8000)
                except Exception:
                    pass
                time.sleep(1.2)
                metrics = page.evaluate("""
                  () => {
                    const nav = performance.getEntriesByType('navigation')[0] || {};
                    const paint = performance.getEntriesByType('paint') || [];
                    const fcp = (paint.find(p => p.name === 'first-contentful-paint') || {}).startTime || 0;
                    const res = performance.getEntriesByType('resource') || [];
                    const sums = { js: 0, css: 0, font: 0, image: 0, other: 0 };
                    let requests = 0;
                    for (const r of res) {
                      requests += 1;
                      const size = (r.decodedBodySize || r.transferSize || 0) / 1024;
                      const url = (r.name || '').split('?')[0].toLowerCase();
                      const t = r.initiatorType || '';
                      if (t === 'script' || url.endsWith('.js') || url.endsWith('.mjs')) sums.js += size;
                      else if (t === 'css' || t === 'link' || url.endsWith('.css')) sums.css += size;
                      else if (t === 'img' || t === 'image' || /\\.(png|jpe?g|webp|gif|svg|avif)$/.test(url)) sums.image += size;
                      else if (/\\.(woff2?|ttf|otf)$/.test(url)) sums.font += size;
                      else sums.other += size;
                    }
                    const htmlBytes = (document.documentElement.outerHTML || '').length / 1024;
                    const wm = window.__wsMetrics || {};
                    return {
                      fcp: fcp / 1000,
                      lcp: (wm.lcp || 0) / 1000,
                      cls: wm.cls || 0,
                      tbt: wm.tbt || 0,
                      loadMs: nav.loadEventEnd || nav.duration || 0,
                      jsKb: Math.round(sums.js + sums.other * 0),
                      cssKb: Math.round(sums.css),
                      fontKb: Math.round(sums.font),
                      imageKb: Math.round(sums.image),
                      weightKb: Math.round(sums.js + sums.css + sums.font + sums.image + sums.other + htmlBytes),
                      requests: requests,
                      text: (document.body && document.body.innerText) ? document.body.innerText : ''
                    };
                  }
                """)
                overflow = page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth + 1")
                overflow_px = page.evaluate("Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth)")
                broken_images = page.evaluate("""() => Array.from(document.images).filter(i => i.complete && i.naturalWidth === 0).map(i => i.getAttribute('src') || '').slice(0, 5)""")
                tap_small = 0
                if key == "mobile":
                    tap_small = page.evaluate("""() => {
                      let small = 0;
                      for (const el of document.querySelectorAll('a,button,input,select,textarea,[role=button]')) {
                        const r = el.getBoundingClientRect();
                        const cs = getComputedStyle(el);
                        if (r.width <= 0 || r.height <= 0 || cs.visibility === 'hidden' || cs.display === 'none') continue;
                        if (r.width < 44 || r.height < 44) small += 1;
                      }
                      return small;
                    }""")
                if key == "desktop":
                    text = metrics.pop("text", "")
                    matches = sorted(set(m.group(0).lower() for m in PLACEHOLDER_RE.finditer(text)))
                    words = len([w for w in text.split() if w.strip()])
                    canvases = page.evaluate("document.querySelectorAll('canvas').length")
                    videos = page.evaluate("document.querySelectorAll('video').length")
                    animated = page.evaluate("document.getAnimations ? document.getAnimations().length : 0")
                    reduced = page.evaluate("""() => {
                      try {
                        const check = (rules) => {
                          for (const rule of rules) {
                            if (rule.conditionText && rule.conditionText.includes('prefers-reduced-motion')) return true;
                            if (rule.cssRules && check(rule.cssRules)) return true;
                          }
                          return false;
                        };
                        for (const s of document.styleSheets) {
                          try { if (s.cssRules && check(s.cssRules)) return true; } catch (_) {}
                        }
                      } catch (_) {}
                      return (document.documentElement.innerHTML || '').includes('prefers-reduced-motion');
                    }""")
                    structure = page.evaluate("""() => {
                      const images = Array.from(document.images || []);
                      const controls = Array.from(document.querySelectorAll('a,button,[role=button],input,select,textarea'));
                      const unnamed = controls.filter(el => {
                        const r = el.getBoundingClientRect();
                        if (r.width <= 0 || r.height <= 0) return false;
                        const name = (el.getAttribute('aria-label') || el.getAttribute('title') || el.innerText || '').trim();
                        return !name && !el.querySelector('img[alt],svg title');
                      }).length;
                      return {
                        title: (document.title || '').trim(),
                        lang: (document.documentElement.getAttribute('lang') || '').trim(),
                        viewport: Boolean(document.querySelector('meta[name=viewport]')),
                        images: images.length,
                        imagesMissingAlt: images.filter(img => !img.hasAttribute('alt')).length,
                        controls: controls.length,
                        controlsUnnamed: unnamed,
                        h1: document.querySelectorAll('h1').length,
                        headings: document.querySelectorAll('h1,h2,h3,h4,h5,h6').length,
                      };
                    }""")
                    html_extra = {
                        "words": words,
                        "placeholderHits": matches,
                        "canvases": canvases,
                        "videos": videos,
                        "animatedElements": animated,
                        "reducedMotion": bool(reduced),
                        "structure": structure,
                    }
                results[key] = {**metrics, "overflow": bool(overflow), "overflowPx": overflow_px, "brokenImages": broken_images, "tapTargetsSmall": tap_small, "width": width, "height": height}
                if key in ("desktop", "mobile"):
                    png_path = out / f"{key}.png"
                    page.screenshot(path=str(png_path), full_page=False)
                    screenshots[key] = png_path.name
                ctx.close()
        finally:
            browser.close()

    # Convert screenshots to webp + thumb
    from PIL import Image
    for key in ("desktop", "mobile"):
        png = out / f"{key}.png"
        if png.exists():
            im = Image.open(png).convert("RGB")
            im.save(out / f"{key}.webp", "WEBP", quality=86, method=6)
            if key == "desktop":
                tw, th = 640, 400
                src_ratio = im.width / im.height
                target_ratio = tw / th
                if src_ratio > target_ratio:
                    nw = int(im.height * target_ratio)
                    im2 = im.crop(((im.width - nw) // 2, 0, (im.width - nw) // 2 + nw, im.height))
                else:
                    im2 = im
                im2.resize((tw, th), Image.LANCZOS).save(out / "thumb.webp", "WEBP", quality=84, method=6)
            png.unlink(missing_ok=True)

    def device(key):
        d = results[key]
        return {
            "lcp": round(d["lcp"], 2),
            "fcp": round(d["fcp"], 2),
            "cls": round(d["cls"], 3),
            "tbt": round(d["tbt"], 1),
            "loadMs": round(d["loadMs"], 1),
            "jsKb": d["jsKb"],
            "cssKb": d["cssKb"],
            "fontKb": d["fontKb"],
            "imageKb": d["imageKb"],
            "requests": d["requests"],
            "consoleErrors": len(console_errors) + len(page_errors),
        }

    desktop = device("desktop")
    mobile = device("mobile")
    overflows = [f"{results[k]['width']}" for k in ("desktop", "mobile", "narrow") if results[k]["overflow"]]
    broken = sorted(set(sum((results[k]["brokenImages"] for k in results), [])))
    placeholders = html_extra.get("placeholderHits", [])
    structure = html_extra.get("structure") or {}
    meta_missing = [k for k in ("title", "lang", "viewport") if not structure.get(k)]
    missing_alt = int(structure.get("imagesMissingAlt") or 0)
    unnamed = int(structure.get("controlsUnnamed") or 0)
    heading_count = int(structure.get("headings") or 0)
    h1_count = int(structure.get("h1") or 0)
    checks = [
        {"label": "Console errors", "status": "pass" if not console_errors and not page_errors else "bad", "note": str(len(console_errors) + len(page_errors))},
        {"label": "Horizontal overflow", "status": "pass" if not overflows else "warn", "note": "1440 / 390 / 320" if not overflows else "overflows at " + ", ".join(overflows) + "px"},
        {"label": "Tap targets under 44px", "status": "pass" if results["mobile"]["tapTargetsSmall"] == 0 else ("warn" if results["mobile"]["tapTargetsSmall"] < 8 else "bad"), "note": str(results["mobile"]["tapTargetsSmall"])},
        {"label": "Placeholder / dev copy", "status": "pass" if not placeholders else "warn", "note": "0" if not placeholders else f"{len(placeholders)} hits: " + ", ".join(placeholders[:3])},
        {"label": "Reduced-motion branch", "status": "pass" if html_extra.get("reducedMotion") else "warn", "note": "present" if html_extra.get("reducedMotion") else "not detected"},
        {"label": "Asset paths resolve", "status": "pass" if not broken and not failed_requests else "warn", "note": "all local" if not broken and not failed_requests else f"{len(broken) + len(failed_requests)} failed"},
        {"label": "Document metadata", "status": "pass" if not meta_missing else "warn", "note": "title · lang · viewport" if not meta_missing else "missing " + ", ".join(meta_missing)},
        {"label": "Image alt text", "status": "pass" if missing_alt == 0 else "warn", "note": "all images labeled" if missing_alt == 0 else f"{missing_alt} missing"},
        {"label": "Control names", "status": "pass" if unnamed == 0 else "warn", "note": "all visible controls named" if unnamed == 0 else f"{unnamed} unnamed"},
        {"label": "Heading structure", "status": "pass" if h1_count == 1 and heading_count > 1 else "info", "note": f"{h1_count} h1 · {heading_count} headings"},
    ]
    lh = shutil.which("lighthouse")
    lighthouse = {"available": bool(lh), "reason": "" if lh else "Lighthouse CLI is not installed on this host; measured Web Vitals are recorded instead."}
    payload = {
        "engine": "playwright-chromium",
        "capturedAt": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "viewports": [{"width": w, "height": h, "label": k} for w, h, k in VIEWPORTS],
        "metrics": {
            "desktop": desktop,
            "mobile": mobile,
            "jsKb": desktop["jsKb"],
            "weightKb": results["desktop"]["weightKb"],
            "lighthouse": lighthouse,
            "measuredBy": "playwright-chromium",
        },
        "checks": checks,
        "content": html_extra,
        "motion": {
            "canvases": html_extra.get("canvases", 0),
            "videos": html_extra.get("videos", 0),
            "animatedElements": html_extra.get("animatedElements", 0),
            "reducedMotion": html_extra.get("reducedMotion", False),
        },
        "screenshots": screenshots,
        "console": {"errors": console_errors[:10], "pageErrors": page_errors[:10], "failedRequests": failed_requests[:10]},
    }
    return payload


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--url")
    ap.add_argument("--image")
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    out = Path(args.out)
    try:
        if args.image:
            data = image_capture(args.image, out)
        elif args.url:
            data = html_capture(args.url, out)
        else:
            raise SystemExit("--url or --image required")
        print(json.dumps(data))
    except Exception as e:
        print(json.dumps({"error": str(e)}))
        sys.exit(1)


if __name__ == "__main__":
    main()
