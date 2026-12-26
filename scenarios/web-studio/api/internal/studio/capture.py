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
from collections import Counter
from pathlib import Path

PLACEHOLDER_RE = re.compile(
    r"(illustrative|lorem ipsum|placeholder|operator approval|sample only|sample session|design proposal v\d|v0\.0|checksum with release|signing disclosed|todo:|fixme)",
    re.I,
)
VIEWPORTS = [(1440, 960, "desktop"), (390, 844, "mobile"), (320, 700, "narrow")]


MAX_LINKED_PAGES = 12
RHYTHM_MIN_SECTIONS = 4
RHYTHM_MAX_SHARE = 0.6

# How each section opens: small line above the headline, two-tone headline, paragraph below, size and position.
RHYTHM_JS = """() => {
  const seen = [];
  for (const h of document.querySelectorAll('h2')) {
    const r = h.getBoundingClientRect(), cs = getComputedStyle(h);
    if (r.width <= 0 || r.height <= 0 || cs.visibility === 'hidden') continue;
    const size = parseFloat(cs.fontSize), before = h.previousElementSibling, after = h.nextElementSibling;
    const line = before && !/^H[1-6]$/.test(before.tagName) ? (before.innerText || '').trim() : '';
    const kicker = Boolean(line) && line.length <= 48 && parseFloat(getComputedStyle(before).fontSize) < size / 2;
    const twoTone = Array.from(h.querySelectorAll('*')).some(n => {
      if (!(n.innerText || '').trim()) return false;
      const c = getComputedStyle(n);
      return c.color !== cs.color || c.fontStyle !== cs.fontStyle || c.fontFamily !== cs.fontFamily;
    });
    const intro = Boolean(after) && (after.tagName === 'P' || (after.firstElementChild || {}).tagName === 'P');
    seen.push({ kicker, twoTone, intro, size: Math.round(size / 10), left: Math.round(r.left / 60) });
  }
  return seen;
}"""

# Paragraph words between each headline and the next. Lists, tables, controls and product interfaces are not counted.
READING_MAX_WORDS = 15
READING_JS = """() => {
  const shown = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const heads = Array.from(document.querySelectorAll('h1,h2')).filter(shown);
  const paragraphs = Array.from(document.querySelectorAll('p')).filter(shown);
  return heads.map((h, i) => {
    const next = heads[i + 1];
    const own = paragraphs.filter(p => (h.compareDocumentPosition(p) & 4) && (!next || (next.compareDocumentPosition(p) & 2)));
    return { heading: (h.getAttribute('aria-label') || h.innerText || '').trim().replace(/\\s+/g, ' ').slice(0, 40), words: own.reduce((n, p) => n + (p.innerText || '').split(/\\s+/).filter(Boolean).length, 0) };
  });
}"""

# The part of the page contract that a linked page can break on its own.
PAGE_JS = """() => {
  const shown = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const small = Array.from(document.querySelectorAll('a,button,input,select,textarea,[role=button]')).filter(el => {
    const r = el.getBoundingClientRect(); return shown(el) && (r.width < 44 || r.height < 44);
  }).length;
  return {
    overflow: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
    small,
    h1: document.querySelectorAll('h1').length,
    alt: Array.from(document.images).filter(i => !i.hasAttribute('alt')).length,
    broken: Array.from(document.images).filter(i => i.complete && i.naturalWidth === 0).length,
    cls: (window.__wsMetrics || {}).cls || 0,
    text: (document.body && document.body.innerText) || '',
  };
}"""


def rhythm_check(sections):
    """Report whether most sections open the same way. None when there are too few to judge."""
    if len(sections) < RHYTHM_MIN_SECTIONS:
        return None
    total = len(sections)
    shapes = Counter(tuple(s[k] for k in ("kicker", "twoTone", "intro", "size", "left")) for s in sections)
    shared = shapes.most_common(1)[0][1]
    kickers = sum(s["kicker"] for s in sections)
    tones = sum(s["twoTone"] for s in sections)
    # Good sites repeat one habit. Repeating both on most sections is the template look, so only that warns.
    found = []
    if shared / total > RHYTHM_MAX_SHARE:
        found.append(f"{shared} of {total} sections open the same way")
    many_kickers = kickers >= 3 and kickers / total >= 0.5
    many_tones = tones >= 3 and tones / total >= 0.5
    if many_kickers:
        found.append(f"{kickers} small lines above headlines")
    if many_tones:
        found.append(f"{tones} two-tone headlines")
    return {"label": "Section variety", "status": "warn" if many_kickers and many_tones else "info" if found else "pass", "note": " · ".join(found) or f"{len(shapes)} openings across {total} sections"}


def reading_check(sections):
    """Warn when a page explains itself: a long opening, or half its headlines trailed by long copy."""
    if not sections:
        return None
    long = [s for s in sections if s["words"] > READING_MAX_WORDS]
    total = sum(s["words"] for s in sections)
    opening = sections[0]["words"] > READING_MAX_WORDS
    wordy = opening or (len(sections) >= RHYTHM_MIN_SECTIONS and len(long) / len(sections) >= 0.5)
    note = f"{total} paragraph words across {len(sections)} headlines"
    if long:
        worst = max(long, key=lambda s: s["words"])
        note += f" · {len(long)} over {READING_MAX_WORDS}, most under \"{worst['heading']}\" ({worst['words']})"
    return {"label": "Reading load", "status": "warn" if wordy else "info" if long else "pass", "note": note}


def linked_pages(page, url):
    """Pages of the same set that the entry page links to: same folder or below, one step away."""
    base = url.split("#")[0].split("?")[0].rsplit("/", 1)[0] + "/"
    hrefs = page.evaluate("Array.from(document.querySelectorAll('a[href]')).map(a => a.href)")
    entry = url.split("#")[0]
    pages = []
    for href in hrefs:
        clean = href.split("#")[0]
        if clean.startswith(base) and clean.split("?")[0].endswith(".html") and clean != entry and clean not in pages:
            pages.append(clean)
    return pages


def linked_page_issues(browser, url):
    """Check one linked page at every width and return the plain list of what is wrong."""
    issues, sections = [], []
    for width, height, key in VIEWPORTS:
        ctx = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=1)
        page = ctx.new_page()
        errors = []
        page.on("console", lambda m: errors.append(m.text[:200]) if m.type == "error" else None)
        page.on("pageerror", lambda e: errors.append(str(e)[:200]))
        page.add_init_script("""window.__wsMetrics = { cls: 0 };
          new PerformanceObserver(l => { for (const e of l.getEntries()) if (!e.hadRecentInput) window.__wsMetrics.cls += e.value; }).observe({type:'layout-shift', buffered:true});""")
        try:
            response = page.goto(url, wait_until="load", timeout=20000)
            if response is not None and response.status >= 400:
                return [f"does not open ({response.status})"], []
            page.wait_for_timeout(500)
            found = page.evaluate(PAGE_JS)
            if key == "desktop":
                sections = page.evaluate(RHYTHM_JS)
                load = reading_check(page.evaluate(READING_JS))
                if load and load["status"] == "warn":
                    issues.append("wordy: " + load["note"])
        except Exception as e:
            return [f"does not open ({str(e).splitlines()[0][:80]})"], []
        finally:
            ctx.close()
        if errors:
            issues.append(f"{len(errors)} console errors at {width}")
        if found["overflow"]:
            issues.append(f"overflows at {width}")
        if found["cls"] > 0.1:
            issues.append(f"layout shift {found['cls']:.2f} at {width}")
        if key == "mobile" and found["small"]:
            issues.append(f"{found['small']} small tap targets")
        if key == "desktop":
            if found["h1"] != 1:
                issues.append(f"{found['h1']} h1")
            if found["alt"]:
                issues.append(f"{found['alt']} images without alt")
            if found["broken"]:
                issues.append(f"{found['broken']} broken images")
            words = sorted({m.group(0).lower() for m in PLACEHOLDER_RE.finditer(found["text"])})
            if words:
                issues.append("placeholder copy: " + ", ".join(words[:3]))
    rhythm = rhythm_check(sections)
    if rhythm and rhythm["status"] == "warn":
        issues.append(rhythm["note"])
    return issues, sections


def linked_checks(pages, skipped):
    if not pages:
        return []
    bad = [p for p in pages if p["issues"]]
    note = f"{len(pages)} linked pages checked" + (f", {skipped} not checked" if skipped else "")
    if bad:
        note += " · " + " · ".join(f"{p['page']}: {', '.join(p['issues'][:3])}" for p in bad[:4])
    return [{"label": "Linked pages", "status": "warn" if bad or skipped else "pass", "note": note}]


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
    linked = []
    skipped = 0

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
                    sections = page.evaluate(RHYTHM_JS)
                    reading = page.evaluate(READING_JS)
                    targets = linked_pages(page, url)
                    html_extra = {
                        "sections": len(sections),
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
            skipped = max(0, len(targets) - MAX_LINKED_PAGES)
            for target in targets[:MAX_LINKED_PAGES]:
                issues, _ = linked_page_issues(browser, target)
                linked.append({"page": target.rsplit("/", 1)[-1], "issues": issues})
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
    rhythm = rhythm_check(sections)
    if rhythm:
        checks.append(rhythm)
    load = reading_check(reading)
    if load:
        checks.append(load)
    checks.extend(linked_checks(linked, skipped))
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
        "linkedPages": linked,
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
