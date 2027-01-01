"""Run the same action against two inert, network-isolated navigation snapshots."""
import json
from pathlib import Path
import sys
from urllib.parse import urldefrag, unquote
from playwright.sync_api import sync_playwright, Error

job = json.load(sys.stdin)
page_url = urldefrag(job["url"]).url
checks = []


def inspect(browser, change, width, version):
    mobile = width == 390
    context = browser.new_context(
        viewport={"width": width, "height": 850}, has_touch=mobile,
        service_workers="block", accept_downloads=False, java_script_enabled=False,
    )
    try:
        page = context.new_page()
        page.set_default_timeout(5000)
        def respond(route):
            if route.request.is_navigation_request():
                route.fulfill(body=job[version] if route.request.url == page_url else "<main>Different page</main>", content_type="text/html; charset=utf-8",
                              headers={"Content-Security-Policy": "default-src 'none'; form-action 'none'"})
            else:
                route.abort()
        context.route("**/*", respond)
        page.goto(page_url)
        href = change["from" if version == "before" else "to"]
        locator = page.locator("a[href]").all()
        link, = [a for a in locator if a.get_attribute("href") == href]
        if mobile:
            link.tap()
        else:
            link.focus()
            link.press("Enter")
        # Navigation can commit after the input event returns. Wait for the
        # new address before inspecting the target or a replacement document.
        page.wait_for_url(lambda url: url != page_url, wait_until="domcontentloaded")
        target = unquote(urldefrag(change["to"]).fragment)
        visible = page.evaluate("""id => {
          const el = document.getElementById(id);
          if (!el || el.closest('[hidden],[inert]')) return false;
          const r = el.getBoundingClientRect();
          return el === document.activeElement ||
            (r.width > 0 && r.height > 0 && r.top < innerHeight && r.bottom > 0);
        }""", target)
        return page.url == change["to"] and visible
    except (Error, ValueError):
        return None
    finally:
        context.close()


with sync_playwright() as pw:
    options = {}
    if not Path(pw.chromium.executable_path).exists():
        cached = sorted(Path.home().glob(".cache/ms-playwright/chromium-*/chrome-linux/chrome"))
        if cached:
            options["executable_path"] = str(cached[-1])
    browser = pw.chromium.launch(**options)
    try:
        for change in job["changes"]:
            for width, action in [(390, "touch"), (1440, "keyboard")]:
                before = inspect(browser, change, width, "before")
                after = inspect(browser, change, width, "after")
                result = "Passed" if before is False and after is True else "Unresolved"
                def describe(reached):
                    if reached is None:
                        return "could not verify"
                    return "reached the section" if reached else "missed the section"
                checks.append(f"{result} · {action} at {width}px · {change['from']}\n"
                              f"Original page {describe(before)}. Private copy {describe(after)}.")
    finally:
        browser.close()
print(json.dumps(checks))
