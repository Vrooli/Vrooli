#!/usr/bin/env python3
"""Audit BottomNav stories and capture both treatments against an actual backdrop."""

import argparse
from itertools import product
import json
from pathlib import Path
from urllib.parse import urlencode

from playwright.sync_api import sync_playwright


SCENARIO = Path(__file__).resolve().parents[1]
LAYOUT = """nav => {
  const style = getComputedStyle(nav);
  const rect = nav.getBoundingClientRect();
  const links = [...nav.querySelectorAll('[data-rcl-bottom-nav-item]')];
  return {
    position: style.position,
    height: rect.height,
    countStatus: nav.dataset.rclBottomNavCountStatus,
    radius: parseFloat(style.borderBottomLeftRadius),
    bottomPadding: parseFloat(style.paddingBottom),
    background: style.backgroundColor,
    blur: style.backdropFilter,
    left: rect.left,
    right: rect.right,
    bottomGap: innerHeight - rect.bottom,
    viewport: innerWidth,
    documentFits: document.documentElement.scrollWidth <= innerWidth + 1,
    currentCount: links.filter(link => link.getAttribute('aria-current') === 'page').length,
    items: links.map(link => {
      const item = link.getBoundingClientRect();
      return {
        width: item.width,
        height: item.height,
        fits: item.left >= rect.left - 1 && item.right <= rect.right + 1,
        bottomGap: innerHeight - item.bottom,
      };
    }),
  };
}"""

BACKDROP = """theme => {
  const isDark = theme === 'dark';
  const surface = isDark ? '#131f31' : '#edf3fa';
  const card = isDark ? '#1b2a41' : '#fff';
  const ink = isDark ? '#eaf1fc' : '#17273f';
  const muted = isDark ? '#b0bed5' : '#4c617c';
  document.body.style.background = surface;
  const content = document.createElement('main');
  content.style.cssText = `position:fixed;inset:0;overflow:hidden;padding:24px 22px;color:${ink};background:${surface};font:15px system-ui`;
  content.innerHTML = `
    <h1 style="margin:0 0 4px;font-size:25px">Workspace</h1>
    <p style="margin:0 0 24px;color:${muted}">Review your projects and recent activity.</p>
    ${['Project activity','Review queue','Team updates','Recent files','Saved searches','Upcoming work'].map((title, index) =>
      `<section style="background:${card};padding:14px 16px;margin:0 0 8px;border-radius:12px;
        border-left:4px solid ${index % 2 ? '#44a08d' : '#6297d7'}">
         <strong>${title}</strong><div style="color:${muted};margin-top:4px">Open workspace details</div>
       </section>`).join('')}
  `;
  document.body.prepend(content);
  const home = document.createElement('span');
  home.style.cssText = `position:fixed;z-index:9999;bottom:7px;left:50%;transform:translateX(-50%);
    width:112px;height:4px;border-radius:4px;background:${ink};pointer-events:none`;
  document.body.append(home);
}"""


def review(page, api, version, story, theme, output):
    story_id = story["id"]
    query = urlencode(dict(version=version, story=story_id, theme=theme, sheet=1, motion="reduce"))
    page.goto(f"{api}/preview/react-component-library:BottomNav/harness.html?{query}")
    status = page.locator("#root[data-rcl-story-status]")
    status.wait_for(timeout=12000)
    assert status.get_attribute("data-rcl-story-status") == "passed", page.locator("#rcl-story-result").text_content()
    nav = page.locator("[data-rcl-bottom-nav]")
    result = nav.evaluate(LAYOUT)
    assert result["documentFits"] and result["currentCount"] <= 1, result
    assert all(item["fits"] and item["width"] >= 44 and item["height"] >= 44 for item in result["items"]), result
    assert result["countStatus"] == {"empty": "too-few", "too-many": "too-many"}.get(story_id, "valid"), result
    if story_id.startswith("icon-only-"):
        assert all(44 <= item["height"] <= 48 for item in result["items"]), result
        assert nav.locator("[data-rcl-bottom-nav-icon]").first.evaluate(
            "(icon) => icon.getBoundingClientRect().width === 24"
        ), result
    if story_id in ("badges", "icon-only-floating"):
        assert nav.locator("[data-rcl-notification-badge-indicator]").first.evaluate(
            """badge => {
                const bubble = badge.getBoundingClientRect();
                const icon = badge.parentElement.querySelector('[data-rcl-bottom-nav-icon]').getBoundingClientRect();
                const target = badge.closest('[data-rcl-bottom-nav-item]').getBoundingClientRect();
                return bubble.left >= icon.left + icon.width * .6 &&
                    bubble.bottom <= icon.top + icon.height * .6 &&
                    bubble.right <= target.right && bubble.top >= target.top - 1;
            }"""
        ), story_id
    if story_id == "floating-flow":
        assert result["position"] == "relative" and result["radius"] > 20, result
        assert abs((result["viewport"] - result["right"]) - result["left"]) <= 4, result
    if story_id in ("edge-to-edge-safe", "floating-safe"):
        assert result["position"] == "fixed" and result["blur"] == "none", result
        assert result["background"].startswith("rgb("), result
        assert all(item["bottomGap"] >= 34 for item in result["items"]), result
        if story_id == "edge-to-edge-safe":
            assert result["left"] == 0 and result["right"] == result["viewport"], result
            assert result["bottomGap"] == 0 and result["bottomPadding"] == 34, result
        else:
            assert result["left"] >= 16 and result["viewport"] - result["right"] >= 12, result
            assert result["bottomGap"] == 46 and result["bottomPadding"] < 10 and result["radius"] > 20, result
        if page.viewport_size["width"] == 390:
            page.evaluate(BACKDROP, theme)
            page.screenshot(path=output / f"{story_id}-{theme}.png", animations="disabled")


def review_workbench(browser, ui, version, output):
    expected = {
        "edge-to-edge-safe": 0,
        "many": 0,
        "badges": 0,
        "icon-only-bar": 0,
        "floating-safe": 34,
        "icon-only-floating": 34,
        "floating-flow": 34,
    }
    for story, gap in expected.items():
        page = browser.new_page(viewport={"width": 1920, "height": 1120}, device_scale_factor=1.5)
        query = urlencode(dict(mode="context", device="phone", story=story, tab="versions"))
        page.goto(f"{ui}/assets/react-component-library%3ABottomNav?{query}")
        page.get_by_role("button", name=version, exact=False).first.click(timeout=15000)
        dock = page.get_by_test_id("in-context-device-dock")
        dock.locator('[data-fixture-status="ready"]').wait_for(timeout=15000)
        iframe = dock.locator("iframe").first
        assert f"story={story}" in iframe.get_attribute("src")
        nav = iframe.content_frame.locator("[data-rcl-bottom-nav]")
        layout = nav.evaluate(LAYOUT)
        assert abs(layout["bottomGap"] - gap) <= 1, layout
        assert all(item["bottomGap"] >= 22 for item in layout["items"]), layout
        if gap == 0:
            assert layout["left"] == 0 and layout["right"] == layout["viewport"], layout
            assert layout["bottomPadding"] == 22, layout
        else:
            assert layout["left"] >= 12 and layout["viewport"] - layout["right"] >= 12, layout
        assert iframe.content_frame.locator("body").evaluate(
            "(el) => getComputedStyle(el).backgroundColor === 'rgba(0, 0, 0, 0)'"
        )
        assert dock.evaluate("(el) => parseFloat(getComputedStyle(el).clipPath.slice(6)) < el.clientHeight - 20")
        page.get_by_role("button", name="Asset data", exact=True).click()
        device = page.get_by_test_id("device-frame").first
        page.wait_for_function("document.querySelector('.df-content')?.style.transform === 'scale(1)'")
        device.screenshot(path=output / f"workbench-guides-{story}.png", animations="disabled")
        page.get_by_role("button", name="Guides", exact=True).click()
        device.screenshot(path=output / f"workbench-{story}.png", animations="disabled")
        page.close()
        print(f"Workbench {story}: phone inset and viewport placement passed", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--chromium")
    parser.add_argument("--workbench", help="Also verify device placement at this Workbench UI URL")
    args = parser.parse_args()
    story_path = SCENARIO / "library" / "components" / "BottomNav" / "versions" / args.version / "story.json"
    stories = json.loads(story_path.read_text())["stories"]
    args.output.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        for theme, width in product(("light", "dark"), (320, 390)):
            page = browser.new_page(
                viewport={"width": width, "height": 580}, color_scheme=theme,
                is_mobile=True, has_touch=True, reduced_motion="reduce", device_scale_factor=1.5,
            )
            for story in stories:
                try:
                    review(page, args.api.rstrip("/"), args.version, story, theme, args.output)
                except Exception as error:
                    raise RuntimeError(f"{theme} {width}px, {story['id']}: {error}") from error
            page.close()
            print(f"{theme} {width}px: {len(stories)} stories passed", flush=True)
        if args.workbench:
            review_workbench(browser, args.workbench.rstrip("/"), args.version, args.output)


if __name__ == "__main__":
    main()
