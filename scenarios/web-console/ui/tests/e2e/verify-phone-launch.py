"""Check the served phone launch metadata without running application code."""
import argparse
import json
from urllib.parse import urljoin, urlsplit

from playwright.sync_api import sync_playwright


def verify(browser, port):
    origin = f"http://localhost:{port}/"
    page = browser.new_page(is_mobile=True, viewport={"width": 390, "height": 844},
                            service_workers="block", java_script_enabled=False)

    def static_only(route):
        request = route.request
        path = urlsplit(request.url).path
        if (request.method == "GET" and request.url.startswith(origin)
                and (request.url == origin or path.startswith("/public/"))
                and request.resource_type in {"document", "manifest", "image", "other"}):
            route.continue_()
        else:
            route.abort()

    page.route("**/*", static_only)
    page.goto(origin, wait_until="domcontentloaded")
    for key, value in {"mobile-web-app-capable": "yes", "apple-mobile-web-app-capable": "yes",
                       "apple-mobile-web-app-status-bar-style": "default"}.items():
        if page.locator(f'meta[name="{key}"]').get_attribute("content", timeout=3000) != value:
            raise ValueError(f"{origin} requires {key}={value}")
    link = page.locator('link[rel="manifest"]')
    if link.get_attribute("crossorigin", timeout=3000) != "use-credentials":
        raise ValueError(f"{origin} protected manifests need use-credentials")
    client = page.context.new_cdp_session(page)
    client.send("Page.enable")
    data = client.send("Page.getAppManifest")
    errors = data["errors"] + client.send("Page.getInstallabilityErrors")["installabilityErrors"]
    if errors:
        raise ValueError(f"{origin} installation findings: {errors}")
    manifest = json.loads(data["data"])
    if (manifest["display"] not in {"standalone", "fullscreen"}
            or {"browser", "minimal-ui"}.intersection(manifest.get("display_override", []))
            or any(urljoin(data["url"], manifest[key]) != origin for key in ("start_url", "scope"))):
        raise ValueError(f"{origin} invalid launch mode, URL or scope")
    print(f"{origin} {page.title()} passed Chromium installability and Home Screen metadata checks")
    page.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ports", type=int, nargs="+")
    parser.add_argument("--chromium", help="Path to an installed Chromium executable")
    args = parser.parse_args()
    with sync_playwright() as playwright:
        chromium = playwright.chromium.launch(executable_path=args.chromium)
        for ui_port in args.ports:
            verify(chromium, ui_port)
        chromium.close()
