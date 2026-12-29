#!/usr/bin/env python3
"""Exercise the classic landing page through the isolated browser fixture."""
from pathlib import Path
import os
import subprocess
import tempfile
import time

from playwright.sync_api import sync_playwright


def check() -> None:
    root = Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory(prefix="prose-classic-") as temp:
        marker = Path(temp) / "url"
        subprocess.run(
            ["pnpm", "exec", "vite", "build", "--outDir", str(Path(temp) / "dist")],
            env={**os.environ, "VITE_PROSE_DESK": "off"}, cwd=root / "ui", check=True,
        )
        with subprocess.Popen(
            ["go", "test", "-count=1", "-timeout=3m", "-run", "^TestBrowserDesk$", "."],
            cwd=root / "api", env={**os.environ, "PROSE_BROWSER_TEST_DIR": temp},
        ) as server:
            try:
                while not marker.is_file():
                    if server.poll() is not None:
                        raise RuntimeError("Browser fixture failed to start")
                    time.sleep(0.1)
                base = marker.read_text()
                with sync_playwright() as playwright:
                    browser = playwright.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN"))
                    page = browser.new_page(locale="en-US")
                    requests = []
                    page.on("request", lambda request: requests.append(request.url))
                    text = "A classic story."
                    response = page.request.post(base + "/api/v1/studio/save", data={
                        "draft": text, "message": "Classic letter", "localOnly": True,
                    })
                    if not response.ok:
                        raise RuntimeError("Classic manual save failed")
                    page.goto(base, wait_until="networkidle")
                    page.reload(wait_until="networkidle")
                    page.get_by_role("button", name="Recent writing").click()
                    page.get_by_text("Classic letter", exact=True).click()
                    page.wait_for_function(
                        "text => Array.from(document.querySelectorAll('textarea')).some(e => e.value === text)",
                        arg=text,
                    )
                    if not any("/studio/runs" in r for r in requests) or any("/studio/projects" in r for r in requests):
                        raise RuntimeError("Expected classic history on the landing page")
                    browser.close()
            finally:
                marker.unlink(missing_ok=True)
            if server.wait():
                raise RuntimeError("Browser fixture failed")
        print("Classic landing page, manual save and reopen after reload passed.")


if __name__ == "__main__":
    check()
