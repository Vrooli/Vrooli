#!/usr/bin/env python3
"""Read-only browser acceptance for an installed Trace workspace with a project.

Use --axe with a local axe-core distribution for the WCAG scan. No live
requests are sent to a publisher, and browser drafts stay in a fresh context.
"""

import argparse
import json
from pathlib import Path
import subprocess

from playwright.sync_api import sync_playwright

ROUTES = ("Now", "Checks", "Run", "Strategy", "Methods", "Links", "AI answers",
          "Risks", "Planner", "Calendar", "Topics", "Editorial", "Settings", "Results", "Start")
SIZES = ((320, 640), (667, 320), (1280, 800))


def check_focus(page, label):
    page.locator("main").focus()
    seen = 0
    for _ in range(100):
        page.keyboard.press("Tab")
        page.evaluate("new Promise(resolve => requestAnimationFrame(() => resolve(true)))")
        result = page.evaluate("""() => {
          const el = document.activeElement;
          if (el === document.body) return 'done';
          const r = el.getBoundingClientRect();
          const top = document.elementFromPoint(r.x+r.width/2, r.y+r.height/2);
          return el.contains(top) ? '' : el.outerHTML.slice(0,100);
        }""")
        if result == "done":
            break
        assert not result, (label, "focused control is covered", result)
        seen += 1
    assert seen, label
    return seen


def accessibility(page, label):
    report = page.evaluate("""async () => {
      const result = await axe.run(document, {runOnly:{type:'tag',
        values:['wcag2a','wcag2aa','wcag21aa']}});
      return {passes:result.passes.length, manual:result.incomplete.length,
              violations:result.violations.map(v => [v.id,v.nodes.map(n => n.target)])}
    }""")
    assert report["passes"] and not report["violations"], (label, report)
    return report


def degraded(page, base):
    def unavailable(route):
        route.fulfill(status=503, json={"error": "Strategy temporarily unavailable"})

    pattern = "**/api/v1/projects/*/strategy"
    page.route(pattern, unavailable)
    page.goto(base + "/#Now")
    page.reload()
    page.locator(".traceRecovery").wait_for()
    assert page.locator(".dock9").count() == 0
    page.get_by_role("button", name="Page evidence", exact=True).click()
    assert page.title().startswith("Checks")
    page.get_by_role("button", name="Now", exact=True).click()
    page.unroute(pattern, unavailable)
    page.get_by_role("button", name="Try again", exact=True).click()
    page.locator(".dock9").wait_for()


def onboarding(page):
    page.get_by_role("button", name="Add a site or scenario").click()
    page.get_by_role("button", name="Plan without a website").click()
    page.fill("#name", "Winter walks")
    page.fill("#aim", "Find the trail")
    assert not page.locator("#checkSetup").is_visible()
    page.keyboard.press("Escape")
    page.get_by_role("button", name="Resume", exact=True).click()
    assert page.input_value("#aim") == "Find the trail"
    page.keyboard.press("Escape")
    page.get_by_role("button", name="Discard draft").click()
    assert not page.get_by_text("Continue setup", exact=True).count()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium")
    parser.add_argument("--axe", type=Path)
    args = parser.parse_args()
    port = int(subprocess.check_output(["vrooli", "scenario", "port", "seo-optimizer", "UI_PORT"]))
    base = f"http://127.0.0.1:{port}"
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=args.chromium)
        page = browser.new_page(reduced_motion="reduce")
        page.set_default_timeout(12000)
        errors = []
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.goto(base)
        page.locator(".dock9").wait_for()
        if args.axe:
            page.add_script_tag(path=args.axe.resolve())
        for width, height in SIZES:
            page.set_viewport_size({"width": width, "height": height})
            for name in ROUTES:
                page.evaluate("name => location.hash=name", name)
                page.wait_for_function("name => document.title.startsWith(name+' · ')", arg=name)
                page.evaluate("document.fonts.ready.then(() => true)")
                label = f"{width}x{height} {name}"
                assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), label
                assert not page.get_by_text("Couldn’t display", exact=False).count(), label
                report = accessibility(page, label) if args.axe else {}
                if name in ("Now", "Strategy", "Planner", "Start"):
                    report["keyboard"] = check_focus(page, label)
                print(json.dumps({"screen": label, **report}), flush=True)
        degraded(page, base)
        onboarding(page)
        assert not errors, errors
        print(json.dumps({"offlineRecovery": True, "draftRecovery": True}))
        browser.close()


if __name__ == "__main__":
    main()
