"""Exercise the built UI against invented, in-memory data. Requires Playwright and Chrome.

Run with python3 test/planet_scale.py from the scenario after building ui.
Every request is intercepted. No local service or real account is accessed.
"""

import os
import shutil
from pathlib import Path
from urllib.parse import parse_qs, urlparse

from playwright.sync_api import sync_playwright

DIST = Path(os.getenv("UI_DIST", Path(__file__).resolve().parents[1] / "ui" / "dist")).resolve()
SITE = "http://localhost:4173/"
ITEMS = [
    dict(id=str(i), type="login", name=f"Login {i}", tags=[], username="owner@example.test",
         who="every_agent" if i < 4 else "only_me")
    for i in range(1000)
]
POSITIONS = """() => Object.fromEntries(
    [...document.querySelectorAll('.sky-label[data-kind]')].map(
        e => [e.dataset.testid, [e.style.left, e.style.top]]))"""


def fixture(request, agents):
    url = urlparse(request.url)
    offset = (int(parse_qs(url.query).get("page", [1])[0]) - 1) * 100
    principals = [
        dict(id=a, principal_id=a, name=a, status="named", finished_jobs=3,
             inside_item_ids=["2"] if a == "Worker02" else [])
        for a in agents
    ]
    return {
        "status": dict(status="unlocked", passphrase_configured=True),
        "items": dict(items=ITEMS[offset:offset + 100], total=len(ITEMS)),
        "summary": dict(pending_asks=4, open_sessions=1),
        "authorization": dict(mode="strict"),
        "agents": dict(agents=principals),
        "access-requests": dict(requests=[
            dict(id=str(i), requested_by=f"Worker{i:02}", item_id=str(i), operation="use",
                 status="pending", request_digest=f"fixture-{i}", expires_at="2099-01-01T00:00:00Z")
            for i in range(4)
        ]),
        "grants": dict(grants=[
            dict(id=f"g-{i}", principal_type="agent", principal_id=a, status="active",
                 item_id=str(i), operations=["use"], expires_at="2099-01-01T00:00:00Z")
            for i, a in enumerate(agents)
        ]),
    }.get(url.path.split("/")[-1], {})


def journey(browser, label, width, height):
    errors = []
    agents = [f"Worker{i:02}" for i in range(40)]
    page = browser.new_page(viewport=dict(width=width, height=height), service_workers="block",
                            reduced_motion="reduce", has_touch=label == "phone")
    page.set_default_timeout(15000)

    def serve(route):
        if not route.request.url.startswith(SITE):
            return route.abort()
        path = urlparse(route.request.url).path
        if path.startswith("/api/"):
            return route.fulfill(json=fixture(route.request, agents))
        target = (DIST / path.lstrip("/")).resolve()
        if not target.is_relative_to(DIST):
            return route.abort()
        return route.fulfill(path=target if target.is_file() else DIST / "index.html")

    page.on("pageerror", lambda e: errors.append(str(e)))
    page.route("**/*", serve)
    page.goto(SITE)
    page.get_by_text("Only you · 1000", exact=True).wait_for()
    page.get_by_test_id("planet-crew-4").wait_for()
    page.wait_for_function('document.querySelector("canvas")?.width > 300')
    sky = page.evaluate(POSITIONS)
    assert len(sky) == len(set(map(str, sky.values()))) == 5, sky
    print(label, "1000 items, 40 agents, WebGL", sky)
    if folder := os.getenv("PLANET_SHOTS"):
        page.screenshot(path=Path(folder) / f"{label}-scale.png")

    agents.reverse()
    page.get_by_test_id("planet-crew-1").click()
    page.get_by_text("All crews", exact=True).wait_for()
    assert page.locator("article.agent-card").count() == 8
    page.get_by_role("button", name="Home", exact=True).click()
    page.get_by_text("Only you · 1000", exact=True).wait_for()
    page.get_by_test_id("planet-crew-4").wait_for()
    assert page.evaluate(POSITIONS) == sky
    print(label, "Crew contained 8 agents and positions stayed fixed after reversing the input")

    page.keyboard.press("/")
    page.keyboard.type("Login 999")
    page.keyboard.press("Enter")
    page.get_by_role("heading", name="Login 999").wait_for()
    page.get_by_role("button", name="Home", exact=True).click()
    page.wait_for_function('document.querySelector("canvas")?.width > 300')
    page.evaluate('document.querySelector("canvas").getContext("webgl2").getExtension("WEBGL_lose_context").loseContext()')
    page.get_by_test_id("plain-picture").wait_for()
    assert page.get_by_test_id("star-door").count() == 1000
    page.get_by_role("button", name="Open Login 999", exact=True).first.click()
    page.get_by_role("heading", name="Login 999").wait_for()
    assert not errors, errors
    print(label, "Find and WebGL context-loss fallback both opened #999 with no page errors")
    page.close()


if __name__ == "__main__":
    with sync_playwright() as playwright:
        chrome = playwright.chromium.launch(
            executable_path=shutil.which("google-chrome"), args=["--enable-unsafe-swiftshader"]
        )
        try:
            journey(chrome, "desktop", 1440, 960)
            journey(chrome, "phone", 390, 844)
        finally:
            chrome.close()
