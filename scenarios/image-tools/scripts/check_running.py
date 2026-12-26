"""Check that the running home UI and API serve the intended image-tools build."""
import argparse
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import subprocess

import requests
from playwright.sync_api import sync_playwright


def check_identity(ui, api):
    for row, service in ((ui, "image-tools"), (api, "image-tools-api")):
        if row.get("service") != service or not row.get("readiness") or row.get("status") != "healthy":
            raise ValueError(f"{service} is not ready")
    for key in ("build_identity", "start_operation_id"):
        if not api.get(key) or ui.get(key) != api[key]:
            raise ValueError(f"Missing or inconsistent {key}")
    return ui["build_identity"]


def app_document(body, build):
    # API Base supplies these two tags at request time. Preserve the rest of
    # the document, including Vite's hashed script and stylesheet references.
    body = body.replace(b'\n<base data-vrooli-base="injected" href="/">', b'', 1)
    agent = re.search(rb'<script type="module" src="/__vrooli/experience/agent\.js" '
                      rb'data-vrooli-experience="1" [^>]*></script>\n', body)
    if agent:
        if f'data-build="{build}"'.encode() not in agent[0]:
            raise ValueError("The injected experience agent identifies another build")
        body = body[:agent.start()] + body[agent.end():]
    return body


def check_assets(bundle, fetch, build):
    if not (bundle / "index.html").is_file():
        raise ValueError(f"Missing index.html in {bundle}")
    hashes = {}
    for file in sorted(bundle.rglob("*")):
        if not file.is_file() or file.name == "index.html.freshness.json":
            continue
        name = file.relative_to(bundle).as_posix()
        body = app_document(fetch("/"), build) if name == "index.html" else fetch("/" + name)
        if body != file.read_bytes():
            raise ValueError(f"The running app does not match {name}")
        hashes[name] = sha256(body).hexdigest()
    return hashes


def render_home(url):
    # Never import fixtures into the live catalog or include photo text in the receipt.
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.environ.get("CHROME", "/usr/bin/google-chrome"))
        try:
            for layout, width, height in (("wide", 1440, 906), ("phone", 390, 790)):
                page = browser.new_page(viewport={"width": width, "height": height},
                                        is_mobile=layout == "phone", has_touch=layout == "phone")
                errors = []
                page.on("pageerror", lambda _error: errors.append("renderer"))
                page.goto(url)
                app = page.locator(f'#root .app[data-view="photos"][data-dev="{layout}"]')
                app.locator('button:visible:enabled').first.wait_for(timeout=12000)
                page.evaluate("document.fonts.ready")
                if errors or page.evaluate("document.documentElement.scrollWidth > innerWidth"):
                    raise ValueError(f"{layout} home failed to render within the viewport")
                page.context.close()
        finally:
            browser.close()


def local_url(port):
    command = ["vrooli", "scenario", "port", "image-tools", port]
    return f"http://127.0.0.1:{int(subprocess.check_output(command))}"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--bundle", type=Path, default=Path(__file__).resolve().parents[1] / "ui/dist")
    args = parser.parse_args()
    ui, api = local_url("UI_PORT"), local_url("API_PORT")
    with requests.Session() as client:
        client.trust_env = False

        def get(url):
            response = client.get(url, timeout=10, allow_redirects=False)
            if response.status_code != 200:
                raise ValueError(f"HTTP {response.status_code} for {url}")
            return response.content

        home = json.loads(get(ui + "/health"))
        build = check_identity(home, json.loads(get(api + "/health")))
        files = check_assets(args.bundle, lambda path: get(ui + path), build)
        render_home(ui)
        # A replacement during the check would mix evidence from two starts.
        check_identity(home, json.loads(get(api + "/health")))
        print(json.dumps({"build_identity": build, "start_operation_id": home["start_operation_id"],
                          "home": ui, "api": api, "viewports": [1440, 390], "files": files}, indent=2))


if __name__ == "__main__":
    main()
