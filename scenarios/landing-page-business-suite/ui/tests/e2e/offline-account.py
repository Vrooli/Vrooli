#!/usr/bin/env python3
"""Exercise the shipped worker with an isolated origin and disposable browser."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import os
import shutil
from threading import Event, Thread

from playwright.sync_api import sync_playwright


class Origin(BaseHTTPRequestHandler):
    offline = Event()

    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.offline.is_set():
            self.close_connection = True
            return
        mime = "text/html"
        if self.path == "/sw.js":
            mime = "application/javascript"
            data = (Path(__file__).resolve().parents[2] / "public/sw.js").read_bytes()
        elif self.path == "/api/v1/auth/me":
            mime = "application/json"
            data = b'{"private":"synthetic-balance"}'
        elif self.path == "/account":
            data = b"synthetic-account"
        else:
            data = b"public-shell"
        self.send_response(401 if self.path == "/restricted" else 200)
        self.send_header("Content-Type", mime)
        self.send_header("Cache-Control", "private, no-store")
        self.end_headers()
        self.wfile.write(data)


with ThreadingHTTPServer(("127.0.0.1", 0), Origin) as server, sync_playwright() as driver:
    Thread(target=server.serve_forever, daemon=True).start()
    origin = f"http://127.0.0.1:{server.server_port}"
    browser = driver.chromium.launch(executable_path=os.getenv("CHROME_BIN") or shutil.which("google-chrome"))
    context = browser.new_context(viewport={"width": 320, "height": 568})
    page = context.new_page()
    page.set_default_timeout(6000)
    page.goto(origin)
    await_control = """async () => {
      const legacy = await caches.open('silent-founder-os-shell-v1');
      await legacy.put('/', new Response('synthetic-prior-owner'));
      await caches.open('other-application');
      await navigator.serviceWorker.register('/sw.js');
      await navigator.serviceWorker.ready;
      if (!navigator.serviceWorker.controller) await new Promise(resolve =>
        navigator.serviceWorker.addEventListener('controllerchange', resolve, {once:true}));
    }"""
    page.evaluate(await_control)
    for path, marker in [("/account", "synthetic-account"), ("/api/v1/auth/me", "synthetic-balance")]:
        page.goto(origin + path)
        assert marker in page.locator("body").inner_text()
    assert page.goto(origin + "/restricted").status == 401
    page.goto(origin + "/account")
    assert not page.evaluate("async () => !!(await caches.match('/'))"), "navigation persisted as public shell"
    assert page.evaluate("caches.keys()") == ["other-application"], "navigation cache leaked or unrelated cache removed"
    Origin.offline.set()
    response = page.goto(origin + "/auth/hosted#synthetic-reference")
    assert response.status == 503 and response.headers["cache-control"] == "no-store"
    assert "synthetic" not in page.locator("body").inner_text()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    assert page.get_by_role("button", name="Try again").evaluate(
        "el => el.offsetHeight >= 44 && el.getBoundingClientRect().bottom <= innerHeight")
    assert page.evaluate("""async () => {
      try { await fetch('/api/v1/auth/me'); return false; } catch { return true; }
    }""")
    Origin.offline.clear()
    with page.expect_navigation():
        page.get_by_role("button", name="Try again").click()
    assert page.url == origin + "/auth/hosted#synthetic-reference"
    assert page.locator("body").inner_text() == "public-shell"
    assert page.evaluate("caches.keys()") == ["other-application"]
    browser.close()
    server.shutdown()
