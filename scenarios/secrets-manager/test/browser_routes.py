"""Replay registered observer assertions against served assets with isolated API fixtures."""
import json
import shutil
import subprocess
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[1]
SELECTORS = json.loads((ROOT / "ui/src/consts/selectors.manifest.json").read_text())["selectors"]
REGISTRY = json.loads((ROOT / "bas/registry.json").read_text())["playbooks"]


def check(browser, base, case, locked):
    public = {
        "/shared/items": {"items": []},
        "/vaults/personal/status": {"status": "locked" if locked else "unlocked", "passphrase_configured": True},
        "/settings/authorization": {"mode": "strict"},
        "/enrollment/status": {"enrolled": True},
        "/access/summary": {"pending_asks": 0, "open_sessions": 0, "active_grants": 0},
    }
    private = {
        "/vaults/personal/items": {"items": []},
        "/audit": {"events": [], "integrity": "verified"},
        "/grants": {"grants": []},
        "/access-requests": {"requests": []},
        "/agents": {"agents": []},
        "/agent-rules": {"rules": []},
        "/vaults/personal/checkup": {"scanned": 0, "reused_passwords": [], "old_passwords": []},
        "/sources": {"sources": []},
        "/recovery/status": {"supported": True},
    }
    replies = public if locked else {**public, **private}
    unexpected = []
    settings = case["settings"]
    context = browser.new_context(
        viewport={"width": settings["viewport_width"], "height": settings["viewport_height"]},
        service_workers="block", reduced_motion="reduce",
    )

    def intercept(route):
        request = route.request
        path = urlsplit(request.url).path
        if request.method == "GET" and path.startswith("/api/v1/") and path[7:] in replies:
            return route.fulfill(json=replies[path[7:]])
        if (request.method == "GET" and request.url.startswith(base + "/")
                and not path.startswith("/api/") and request.resource_type in
                {"document", "script", "stylesheet", "font", "image", "other", "manifest"}):
            return route.continue_()
        unexpected.append((request.method, path))
        route.abort()

    try:
        context.route("**/*", intercept)
        # These route assertions exercise a returning visitor after onboarding.
        context.add_init_script("localStorage.setItem('pher-walkthrough-v1', 'done')")
        page = context.new_page()
        page.on("pageerror", lambda exc: unexpected.append(str(exc)))
        page.set_default_timeout(8000)
        for node in case["nodes"]:
            action = node["action"]
            if action["type"] == "ACTION_TYPE_NAVIGATE":
                nav = action["navigate"]
                assert nav["scenario"] == "@scenario/self"
                page.goto(base + nav["scenario_path"], wait_until="domcontentloaded")
            elif action["type"] == "ACTION_TYPE_ASSERT":
                spec = action["assert"]
                assert spec["mode"] == "ASSERTION_MODE_VISIBLE"
                key = spec["selector"].removeprefix("@selector/")
                page.locator(SELECTORS[key]["selector"]).wait_for(state="visible")
            else:
                raise ValueError("Only direct navigation and visibility assertions are supported")
        if locked:
            page.get_by_role("searchbox", name="Search shared items").wait_for(state="visible")
            assert page.locator("input[type=password]").count() == 0
            page.get_by_test_id("nav-find").wait_for(state="visible")
        else:
            page.get_by_test_id("nav-find").wait_for(state="visible")
            page.keyboard.press("/")
            page.locator(SELECTORS["find.input"]["selector"]).wait_for(state="visible")
            page.keyboard.press("Escape")
            page.locator(SELECTORS["find.input"]["selector"]).wait_for(state="hidden")
        assert not unexpected, unexpected
    finally:
        context.close()


if __name__ == "__main__":
    port = subprocess.check_output(["vrooli", "scenario", "port", "secrets-manager", "UI_PORT"], text=True)
    with sync_playwright() as runner:
        browser = runner.chromium.launch(executable_path=shutil.which("google-chrome") or shutil.which("chromium"))
        try:
            assert REGISTRY
            for entry in REGISTRY:
                case = json.loads((ROOT / entry["file"]).read_text())
                assert case["metadata"]["execution_mode"] == "observer"
                for locked in [True, False]:
                    check(browser, f"http://127.0.0.1:{int(port)}", case, locked)
                    print("pass", entry["file"], "locked" if locked else "unlocked", flush=True)
        finally:
            browser.close()
