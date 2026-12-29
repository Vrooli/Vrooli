"""Exercise the installed web app without a network. Give it a built UI directory.

The test owns its web origin, including an unrelated application at /other/.
It serves the same build behind a path, as a gateway does. There is no live API.
"""
import sys
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

MOUNT = "/apps/setup/"


class StaticBuild(SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        path = urlsplit(self.path).path
        if path in ("/", "/other/"):
            self.send_response(204 if path == "/other/" else 200)
            self.send_header("Content-Type", "text/html")
            self.end_headers()
            return
        if not path.startswith(MOUNT):
            self.send_error(404)
            return
        self.path = "/" + path.removeprefix(MOUNT)
        if self.path in ("/welcome", "/apps", "/"):
            data = (Path(self.directory) / "index.html").read_text().replace(
                "<head>", f'<head><base href="{MOUNT}"><meta name="online-only" content="test">'
            ).encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/html")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        super().do_GET()


def check(server):
    base = f"http://127.0.0.1:{server.server_port}"
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path="/usr/bin/google-chrome")
        context = browser.new_context()
        page = context.new_page()
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.goto(base)
        await_names = ["other-app", "vrooli-onboarding:%2Fother%2F:kept", "vrooli-onboarding:%2Fapps%2Fsetup%2F:old"]
        page.evaluate("keys => Promise.all(keys.map(k => caches.open(k)))", await_names)
        page.goto(base + MOUNT + "welcome")
        expect(page.locator("h1")).to_contain_text("Put this computer to work")
        page.wait_for_function("navigator.serviceWorker.controller !== null", timeout=20000)
        caches = page.evaluate("""async () => Object.fromEntries(await Promise.all(
          (await window.caches.keys()).map(async key => [key, (await (await window.caches.open(key)).keys()).map(r => r.url)])
        ))""")
        assert set(await_names[:2]).issubset(caches), f"unrelated caches lost: {list(caches)}"
        assert await_names[2] not in caches, "obsolete copy was not retired"
        owned = [entry for key, entry in caches.items() if key not in await_names]
        assert len(owned) == 1 and owned[0], f"expected a populated shell cache: {caches}"
        assert all(url.startswith(base + MOUNT + "assets/") for url in owned[0]), "non-build URL was cached"

        # Chromium can keep worker fetches online when only the tab is offline.
        server.shutdown()
        server.server_close()
        context.set_offline(True)
        page.goto(base + MOUNT + "apps?target=example", wait_until="domcontentloaded")
        expect(page.locator("h1")).to_have_text("Your apps")
        expect(page.get_by_text("No answer.", exact=False).first).to_be_visible(timeout=15000)
        expect(page.get_by_role("button", name="Try again").first).to_be_visible()
        assert page.evaluate("document.baseURI") == base + MOUNT
        assert not page.locator('meta[name="online-only"]').count(), "session HTML was replayed"
        assert not errors, errors
        print(f"PASS: {len(owned[0])} static assets, scoped cleanup, offline first reload at a deep link and an actionable error")
        browser.close()


if __name__ == "__main__":
    build = Path(sys.argv[1]).resolve()
    assert (build / "sw.js").is_file() and (build / "index.html").is_file()
    with ThreadingHTTPServer(("127.0.0.1", 0), partial(StaticBuild, directory=str(build))) as server:
        Thread(target=server.serve_forever, daemon=True).start()
        try:
            check(server)
        finally:
            server.shutdown()
