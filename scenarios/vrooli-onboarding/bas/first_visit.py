"""Run from TestBrowserFirstVisit. Both HTTP listeners are private to the test."""
import os
import subprocess
import sys
import time
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


PROXY = """
import {createScenarioServer} from "@vrooli/api-base/server";
const app = createScenarioServer({
  uiPort: 3000,
  apiPort: Number(process.argv[1]),
  distDir: process.argv[2],
  serviceName: "vrooli-onboarding",
});
const listener = app.listen(0, "127.0.0.1", () => {
  console.log("LISTEN " + listener.address().port);
});
process.stdin.resume().on("end", () => process.exit());
"""


def save(page, name):
    if output := os.getenv("ONBOARDING_BROWSER_EVIDENCE"):
        page.evaluate("document.fonts.ready")
        # Give the optional renderer its first paint before taking evidence.
        page.evaluate("new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true))))")
        page.screenshot(path=Path(output) / f"first-{name}.png", animations="disabled")


def visit(url):
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path="/usr/bin/google-chrome",
                                       args=["--use-angle=gl-egl", "--ignore-gpu-blocklist"])
        page = browser.new_page(viewport={"width": 1440, "height": 900})
        errors = []
        methods = set()
        page.add_init_script("""
            window.firstTitles = [];
            new MutationObserver(() => {
              const title = document.querySelector("h1")?.textContent;
              if (title && !window.firstTitles.includes(title)) window.firstTitles.push(title);
            }).observe(document, {childList: true, subtree: true});
        """)
        page.on("pageerror", lambda error: errors.append(str(error)))
        start = time.monotonic()

        def observe(response):
            if response.request.method != "POST":
                return
            method = urlsplit(response.url).path.rsplit("/", 1)[-1]
            methods.add(method)
            print(f"{time.monotonic() - start:.2f}s {method} {response.status}", flush=True)
            if response.status >= 400:
                errors.append(f"{method} {response.status}")

        page.on("response", observe)
        try:
            page.goto(url, wait_until="domcontentloaded")
            expect(page.locator("h1")).to_contain_text("Put this computer to work", timeout=30000)
            titles = page.evaluate("window.firstTitles")
            assert titles == ["Put this computer to work."], titles
            expect(page.get_by_role("navigation")).to_have_count(0)
            save(page, "welcome")
            page.get_by_role("link", name="Look around").click()
            page.get_by_role("link", name="Choose what moves in").click(timeout=30000)
            tile = page.locator("button.tile[aria-pressed]").first
            expect(tile).to_be_visible(timeout=20000)
            save(page, "wants")
            tile.click()
            expect(tile).to_have_attribute("aria-pressed", "true")
            save(page, "selected")
            with page.expect_response(lambda r: r.url.endswith("/PlanSetup"), timeout=30000) as plan:
                page.get_by_role("button", name="Next", exact=True).click()
            assert plan.value.ok, plan.value.status
            expect(page.locator("h1")).to_contain_text("move", timeout=15000)
            assert {"GetSetup", "GetOverview", "ListWants", "ListComputers", "PlanSetup"} <= methods, methods
            assert "ListNearby" not in methods, "automatic discovery polled without a bridge"
            assert not errors, errors
            save(page, "plan")
        finally:
            print(page.url)
            browser.close()


if __name__ == "__main__":
    with subprocess.Popen(
        ["node", "--input-type=module", "-e", PROXY, *sys.argv[1:]],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env={**os.environ, "NODE_ENV": "test"},
    ) as proxy:
        for line in proxy.stdout:
            if line.startswith("LISTEN "):
                visit("http://127.0.0.1:" + line.split()[1])
                break
            print(line.rstrip())
        else:
            raise RuntimeError("UI proxy did not start")
