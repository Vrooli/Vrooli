#!/usr/bin/env python3
"""Audit every Tabs specimen at native scale and capture readable review sheets."""

import argparse
from base64 import b64encode
from html import escape
from itertools import product
import json
from pathlib import Path
from urllib.parse import urlencode

from playwright.sync_api import sync_playwright


SCENARIO = Path(__file__).resolve().parents[1]
TAB_LAYOUT = """() => {
  const scroller = document.querySelector('[data-rcl-tab-scroller]');
  const tabs = [...document.querySelectorAll('[role=tab]')];
  const selected = tabs.filter(tab => tab.getAttribute('aria-selected') === 'true');
  const rect = (el) => el?.getBoundingClientRect();
  const strip = rect(scroller);
  const active = rect(selected[0]);
  const indicator = rect(document.querySelector('[data-rcl-tab-indicator]'));
  const edges = scroller?.parentElement.dataset;
  const rtl = scroller && getComputedStyle(scroller).direction === 'rtl';
  const fade = scroller ? parseFloat(getComputedStyle(scroller).scrollPaddingLeft) || 0 : 0;
  const leftFade = edges?.[rtl ? 'overflowEnd' : 'overflowStart'] === 'true';
  const rightFade = edges?.[rtl ? 'overflowStart' : 'overflowEnd'] === 'true';
  return {
    count: tabs.length,
    selected: selected.length,
    tabStops: tabs.filter(tab => tab.tabIndex === 0).length,
    documentFits: document.documentElement.scrollWidth <= innerWidth + 1,
    selectedFits: !!active && !!strip && active.left >= strip.left - 1 && active.right <= strip.right + 1,
    selectedClearsFades: active && strip && (active.width + 2 * fade > strip.width ||
      ((!leftFade || active.left >= strip.left + fade - 1) &&
       (!rightFade || active.right <= strip.right - fade + 1))),
    singleRow: tabs.every(tab => Math.abs(rect(tab).top - rect(tabs[0]).top) <= 1),
    targets: tabs.every(tab => rect(tab).width >= 44 && rect(tab).height >= 44),
    indicatorAligned: !indicator?.width || (active &&
      Math.abs(indicator.left - active.left) <= 1 && Math.abs(indicator.width - active.width) <= 1),
    panelTargets: tabs.every(tab => {
      const control = tab.getAttribute('aria-controls');
      return !control || document.getElementById(control)?.getAttribute('aria-labelledby') === tab.id;
    }),
  };
}"""


def route(api, version, story, theme):
    query = urlencode(dict(version=version, story=story, theme=theme, sheet=1, motion="reduce"))
    return f"{api}/preview/react-component-library:Tabs/harness.html?{query}"


def review_story(page, api, version, story, theme, touch):
    name = story["id"]
    page.goto(route(api, version, name, theme))
    status = page.locator("#root[data-rcl-story-status]")
    status.wait_for(timeout=12000)
    assert status.get_attribute("data-rcl-story-status") == "passed", page.locator("#rcl-story-result").text_content()
    layout = page.evaluate(TAB_LAYOUT)
    assert layout["documentFits"], layout
    if story.get("rendersNothing"):
        assert not layout["count"] and not page.get_by_role("tablist").count(), layout
        return None

    assert layout["count"] > 0 and layout["selected"] == 1 and layout["tabStops"] == 1, layout
    assert all(layout[key] for key in ("selectedFits", "selectedClearsFades", "singleRow", "indicatorAligned", "panelTargets")), layout
    if touch:
        assert layout["targets"], layout

    if name == "one":
        assert layout["count"] == 1, layout
    if name == "with-icons-and-badges":
        assert page.locator("[data-rcl-tab-icon] svg path").count() == 2
        check_icon_colors(page)
    if name == "notification-count":
        assert page.get_by_role("tab", name="Inbox (3 unread)").is_visible()
        assert page.locator("[data-rcl-notification-badge-indicator]").evaluate("""el => {
          const badge = el.getBoundingClientRect();
          const tab = el.closest('[role=tab]').getBoundingClientRect();
          const label = el.parentElement.querySelector('[data-rcl-notification-badge-anchor]').getBoundingClientRect();
          return badge.left >= label.right && badge.right <= tab.right && badge.bottom <= tab.bottom;
        }""")
    subject = page.locator("[data-rcl-tabs]")
    area = subject.bounding_box()
    assert area and area["width"] > 0 and area["height"] > 0, layout
    page.mouse.move(page.viewport_size["width"] - 1, page.viewport_size["height"] - 1)
    return subject.screenshot(animations="disabled")


def check_icon_colors(page):
    def colors():
        return page.get_by_role("tab").evaluate_all("""tabs => tabs.map(tab => ({
          label: getComputedStyle(tab).color,
          icon: getComputedStyle(tab.querySelector('[data-rcl-tab-icon] svg path')).stroke,
        }))""")

    before = colors()
    assert all(entry["label"] == entry["icon"] for entry in before), before
    workspace = page.get_by_role("tab", name="Workspace")
    workspace.click()
    page.mouse.move(page.viewport_size["width"] - 1, page.viewport_size["height"] - 1)
    page.wait_for_function("""() => document.querySelector('[role=tab][aria-selected=true]')?.textContent === 'Workspace'""")
    after = colors()
    assert all(entry["label"] == entry["icon"] for entry in after), after
    assert [entry["icon"] for entry in after] == [entry["icon"] for entry in reversed(before)], (before, after)
    page.get_by_role("tab", name="Sessions").click()


def check_resize(page, api, version, theme):
    page.goto(route(api, version, "responsive-navigation", theme))
    page.locator("#root[data-rcl-story-status=passed]").wait_for()
    page.locator("[data-rcl-tabs]").evaluate("el => el.parentElement.style.inlineSize = '180px'")
    page.wait_for_function(f"() => ({TAB_LAYOUT})().selectedFits", timeout=3000)


def write_sheet(browser, directory, theme, width, captures):
    dark = theme == "dark"
    background, surface, text, border = (
        ("#0b1220", "#111c2e", "#edf4fd", "#35465e") if dark
        else ("#eef3f9", "#fff", "#172338", "#d5deeb")
    )
    cards = []
    for story, pixels in captures:
        name = escape(story["name"])
        specimen = (
            f'<img alt="{name}" src="data:image/png;base64,{b64encode(pixels).decode()}">'
            if pixels is not None else "<p>No navigation rendered.</p>"
        )
        cards.append(f"<article><h2>{name}</h2>{specimen}</article>")
    columns = 2 if width == 320 else 1
    page = browser.new_page(viewport={"width": max(width + 96, 760), "height": 950}, device_scale_factor=1.5)
    page.set_content(f"""<!doctype html><meta charset="utf-8"><style>
    * {{box-sizing:border-box}}
    body {{margin:0;background:{background};color:{text};font:15px system-ui}}
    main {{padding:24px}}
    h1 {{font-size:24px;margin:0 0 16px}}
    section {{display:grid;grid-template-columns:repeat({columns},minmax(0,1fr));gap:12px}}
    article {{padding:12px;border:1px solid {border};border-radius:10px;background:{surface};min-width:0}}
    h2 {{font-size:14px;margin:0 0 8px}}
    img {{display:block;max-width:100%;height:auto}}
    </style><main><h1>Tabs · {theme.title()} · {width}px</h1><section>{''.join(cards)}</section></main>""")
    page.evaluate("Promise.all([...document.images].map(image => image.decode()))")
    page.locator("main").screenshot(path=directory / f"tabs-{theme}-{width}.png")
    page.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--chromium")
    args = parser.parse_args()
    api = args.api.rstrip("/")
    story_path = SCENARIO / "library" / "components" / "Tabs" / "versions" / args.version / "story.json"
    stories = json.loads(story_path.read_text())["stories"]
    args.output.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        for theme, width in product(("light", "dark"), (320, 800)):
            touch = width == 320
            page = browser.new_page(
                viewport={"width": width, "height": 740},
                color_scheme=theme, has_touch=touch, is_mobile=touch, reduced_motion="reduce",
            )
            captures = []
            for story in stories:
                try:
                    captures.append((story, review_story(page, api, args.version, story, theme, touch)))
                except Exception as error:
                    raise RuntimeError(f"{theme} {width}px, {story['id']}: {error}") from error
            check_resize(page, api, args.version, theme)
            page.close()
            write_sheet(browser, args.output, theme, width, captures)
            print(f"{theme} {width}px: {len(stories)} stories and resize passed", flush=True)


if __name__ == "__main__":
    main()
