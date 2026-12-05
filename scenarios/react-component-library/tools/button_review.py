#!/usr/bin/env python3
"""Capture version-matched Button contexts and exercise the draft in Chromium."""

import argparse
import html
import json
from pathlib import Path
from urllib.parse import urlencode

from playwright.sync_api import sync_playwright


# Use the same story entry point and props for both versions.
BASE = dict(variant="primary", size="md", density="comfortable", shape="pill")
SAVE = dict(BASE, children="Save changes", pendingLabel="Saving changes…")
OVERRIDE = """({target, ready, props}) => target.postMessage({
  type: 'rcl-preview-props-override', componentId: ready.id,
  story: ready.story, version: ready.version, environment: {}, props
}, location.origin)"""
LISTEN = """window.addEventListener('message', event => {
  if (event.origin !== location.origin || event.data?.type !== 'preview-ready') return;
  const frame = [...document.querySelectorAll('iframe')].find(item => item.contentWindow === event.source);
  if (!frame) { window.buttonReady = event.data; return; }
  if (frame.dataset.applied) return;
  frame.dataset.applied = 'true';
  event.source.postMessage({
    type: 'rcl-preview-props-override', componentId: event.data.id,
    story: event.data.story, version: event.data.version, environment: {},
    props: JSON.parse(frame.dataset.props)
  }, location.origin);
});"""


def route(version, theme):
    query = urlencode(dict(version=version, story="primary", theme=theme, sheet=1, motion="reduce"))
    return f"/preview/react-component-library:Button/harness.html?{query}"


def specimen(version, theme, width, props, state=""):
    return (
        f'<iframe title="{html.escape(props.get("aria-label", props["children"]))}" '
        f'style="width:{width}px" src="{html.escape(route(version, theme))}" '
        f'data-state="{state}" data-props="{html.escape(json.dumps(props))}"></iframe>'
    )


def review_page(versions, theme):
    def panel(version):
        def button(width, state="", **props):
            return specimen(version, theme, width, BASE | props, state)

        cancel = button(108, variant="secondary", children="Cancel")
        save = button(200, **SAVE)
        footer_save = button(150, children="Save changes")
        pending = button(200, **(SAVE | {"pending": True}))
        focused = button(150, state="focus-visible", children="Save changes")
        pressed = button(150, state="active", children="Save changes")
        delete = button(160, variant="danger", children="Delete project")
        filter_button = button(90, variant="secondary", shape="square", size="sm", density="compact", children="Filter")
        options = button(52, variant="ghost", shape="square", size="icon", iconName="menu", children="", **{"aria-label": "More options"})
        long_label = button(196, children="Review and apply all workspace changes", iconName="arrowEnd", style={"inlineSize": "11rem"})
        return f"""
        <div>
          <section><h3>Save settings</h3><p>Apply the changes to this workspace.</p>
            <div class="actions">{cancel}{footer_save}</div></section>
          <section><h3>Delete project?</h3><p>This removes the project and its saved settings.</p>
            <div class="actions">{cancel}{delete}</div></section>
          <section><h3>Project toolbar</h3><div class="toolbar">
            <input aria-label="Search projects" placeholder="Search projects">{filter_button}{options}
          </div></section>
          <section><h3>Save in progress</h3><div class="states">
            <div><small>Ready</small>{save}</div><div><small>Pending</small>{pending}</div>
          </div></section>
          <section><h3>Keyboard focus and press</h3><div class="states">
            <div><small>Keyboard focus</small>{focused}</div><div><small>Pressed</small>{pressed}</div>
          </div></section>
          <section><h3>Constrained label</h3><div>{long_label}</div></section>
          <a href="/preview/react-component-library:Button/harness.html?version={html.escape(version)}&amp;stories=all">Full story matrix</a>
        </div>"""

    dark = theme == "dark"
    background, surface, text, muted, border = (
        ("#0b1220", "#111b2c", "#f1f5f9", "#aab8cd", "#324158") if dark
        else ("#edf1f7", "#fff", "#172236", "#516176", "#d5deeb")
    )
    return f"""<!doctype html><html lang="en"><meta charset="utf-8"><title>Button review</title>
    <script>{LISTEN}</script><style>
    :root {{color-scheme:{theme}}}
    * {{box-sizing:border-box}}
    body {{margin:0;background:{background};color:{text};font:15px system-ui}}
    main {{max-width:1120px;margin:auto;padding:30px}}
    h1 {{font-size:28px;margin:0 0 20px}}
    h2 {{font-size:16px;margin:0 0 12px}}
    h3 {{font-size:16px;margin:0}}
    p,small,a {{color:{muted}}}
    p {{margin:5px 0 8px}}
    .columns {{display:grid;grid-template-columns:1fr 1fr;gap:20px}}
    section {{background:{surface};border:1px solid {border};border-radius:12px;padding:14px 16px;margin-bottom:10px}}
    .actions,.toolbar,.states {{display:flex;align-items:center;gap:8px}}
    .actions {{justify-content:flex-end}}
    input {{min-width:0;flex:1;height:36px;border:1px solid {border};background:{surface};color:{text};border-radius:6px;padding:0 10px}}
    iframe {{display:block;border:0;height:52px;max-width:100%}}
    small {{display:block;margin:5px 0 0 6px}}
    </style><main><h1>Button in context · {theme.title()}</h1><div class="columns">
    <div><h2>Published · {html.escape(versions[0])}</h2>{panel(versions[0])}</div>
    <div><h2>Draft · {html.escape(versions[1])}</h2>{panel(versions[1])}</div>
    </div></main>"""


def override(page, props, name):
    page.evaluate(
        f"(props) => {{ const send = {OVERRIDE}; send({{target: window, ready: window.buttonReady, props}}); }}",
        props,
    )
    button = page.get_by_role("button", name=name, exact=True)
    button.wait_for()
    return button


def check_draft(browser, base, version, theme):
    page = browser.new_page(viewport={"width": 390, "height": 720}, has_touch=True, is_mobile=True, color_scheme=theme, reduced_motion="reduce")
    page.add_init_script(LISTEN)
    page.goto(base + route(version, theme))
    page.wait_for_function("window.buttonReady")
    button = override(page, SAVE, SAVE["children"])
    page.locator("[data-rcl-button-pending-label]").wait_for()
    assert button.evaluate("""el => {
      const s = getComputedStyle(el);
      return s.borderTopStyle === 'solid' && s.borderBottomStyle === 'solid'
        && s.borderTopWidth === '1px' && s.borderBottomWidth === '1px'
        && s.borderTopColor === s.borderBottomColor;
    }""")
    box = button.bounding_box()
    assert min(box["width"], box["height"]) >= 44, box
    page.evaluate("""window.activations = 0;
      document.addEventListener('click', event => {
        if (event.target.closest('[data-rcl-button]')) window.activations++;
      });""")
    page.keyboard.press("Tab")
    assert button.evaluate("(el) => el.matches(':focus-visible') && getComputedStyle(el).outlineStyle === 'solid'")
    page.keyboard.press("Enter")
    page.wait_for_function("window.activations === 1")

    pending = override(page, SAVE | {"pending": True}, SAVE["pendingLabel"])
    pending_box = pending.bounding_box()
    assert all(abs(pending_box[key] - box[key]) <= 1 for key in ("width", "height")), (box, pending_box)
    assert pending.is_disabled() and pending.get_attribute("aria-busy") == "true"
    assert pending.locator("[data-rcl-pressable-spinner]").is_visible()
    assert pending.locator("[data-rcl-pressable-pending] > span:last-child").evaluate(
        "(el) => el.clientWidth > 1 && el.scrollWidth <= el.clientWidth + 1"
    )
    disabled = override(page, SAVE | {"disabled": True}, SAVE["children"])
    page.locator("[data-rcl-button]:disabled").wait_for()
    assert disabled.is_disabled()
    disabled.evaluate("(el) => el.click()")
    assert page.evaluate("window.activations") == 1

    icon = override(page, BASE | {
        "aria-label": "More options", "children": "", "size": "icon", "iconName": "menu",
    }, "More options")
    icon_box = icon.bounding_box()
    assert min(icon_box["width"], icon_box["height"]) >= 44, icon_box
    page.close()


def capture(browser, base, versions, theme, output):
    page = browser.new_page(viewport={"width": 1120, "height": 1100}, color_scheme=theme, device_scale_factor=1.5)
    url = base + "/button-review"
    page.route(url, lambda route: route.fulfill(content_type="text/html; charset=utf-8", body=review_page(versions, theme)))
    page.goto(url)
    session = page.context.new_cdp_session(page)
    session.send("DOM.enable")
    session.send("CSS.enable")
    for index, frame in enumerate(page.locator("iframe").all()):
        button = frame.content_frame.locator("[data-rcl-button]").first
        button.wait_for()
        props = json.loads(frame.get_attribute("data-props"))
        label = props["pendingLabel"] if props.get("pending") else props["children"]
        expected = props.get("aria-label", label)
        frame.content_frame.get_by_role("button", name=expected, exact=True).wait_for()
        button.evaluate("""el => {
          for (const node of [document.documentElement, document.body, document.querySelector('#root')]) {
            node.style.setProperty('background', 'transparent', 'important');
          }
          document.body.style.padding = '6px';
        }""")
        state = frame.get_attribute("data-state")
        if state:
            root = session.send("DOM.getDocument", {"depth": -1})["root"]["nodeId"]
            frame.evaluate("(el, index) => { el.id = 'specimen-' + index; }", index)
            iframe = session.send("DOM.querySelector", {"nodeId": root, "selector": f"#specimen-{index}"})["nodeId"]
            document = session.send("DOM.describeNode", {"nodeId": iframe})["node"]["contentDocument"]["nodeId"]
            subject = session.send("DOM.querySelector", {"nodeId": document, "selector": "[data-rcl-button]"})["nodeId"]
            session.send("CSS.forcePseudoState", {"nodeId": subject, "forcedPseudoClasses": [state]})
            if f"version={versions[1]}&" in frame.get_attribute("src"):
                if state == "focus-visible":
                    assert button.evaluate("(el) => parseFloat(getComputedStyle(el).outlineWidth) >= 2")
                else:
                    button.evaluate("(el) => Promise.all(el.getAnimations().map(animation => animation.finished))")
                    assert button.evaluate("(el) => getComputedStyle(el).transform !== 'none'")
    page.locator("main").screenshot(path=output / f"button-context-{theme}.png", animations="disabled")
    page.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", required=True)
    parser.add_argument("--published", required=True)
    parser.add_argument("--draft", required=True)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--chromium", help="Optional Chromium executable")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        for theme in ("light", "dark"):
            check_draft(browser, args.api.rstrip("/"), args.draft, theme)
            capture(browser, args.api.rstrip("/"), (args.published, args.draft), theme, args.output)
            print(f"{theme}: interaction checks passed and comparison captured", flush=True)


if __name__ == "__main__":
    main()
