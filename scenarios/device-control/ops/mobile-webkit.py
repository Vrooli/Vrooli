"""Exercise a local scenario's text control with Playwright mobile WebKit."""
import argparse
import json
import os
import subprocess

from playwright.sync_api import expect, sync_playwright


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("scenario", nargs="?", default="portal")
    parser.add_argument("--selector", default="textarea:visible")
    parser.add_argument("--profile", default="iPhone 13")
    parser.add_argument("--webkit", default=os.getenv("WEBKIT_EXECUTABLE"))
    args = parser.parse_args()
    port = int(subprocess.check_output(
        ["vrooli", "scenario", "port", args.scenario, "UI_PORT"], text=True
    ).strip())
    origin = f"http://localhost:{port}"
    with sync_playwright() as playwright:
        profile = playwright.devices[args.profile]
        if profile["default_browser_type"] != "webkit" or not profile["is_mobile"]:
            parser.error("Choose a mobile WebKit device profile")
        browser = playwright.webkit.launch(executable_path=args.webkit)
        try:
            page = browser.new_page(**profile)
            page.set_default_timeout(15000)
            response = page.goto(origin, wait_until="domcontentloaded")
            if not response.ok or page.evaluate("location.origin") != origin:
                raise RuntimeError("Expected a successful local scenario page")
            field = page.locator(args.selector).first
            field.tap()
            expect(field).to_be_focused()
            expect(field).to_have_value("")
            sample = "Open Web Console"
            page.keyboard.insert_text(sample)
            expect(field).to_have_value(sample)
            expect(field).to_be_focused()
            field.fill("")
            expect(field).to_have_value("")
            print(json.dumps(dict(engine="mobile-webkit", native_ios=False,
                                  profile=args.profile, scenario=args.scenario,
                                  viewport=page.viewport_size, focus_and_text=True)))
        finally:
            browser.close()


if __name__ == "__main__":
    main()
