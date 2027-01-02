"""Intercept every browser request. Render the actual Channel Manager build
with a historical comparison re-read from the disposable store and no account."""
from playwright.sync_api import sync_playwright
import json
import sys
from pathlib import Path
from urllib.parse import urlparse

root, assets = (Path(arg).resolve() for arg in sys.argv[1:])
snapshot = json.loads((root / "comparison.json").read_text())
latest = json.loads((root / "latest.json").read_text())
previous = snapshot["comparison"]["report"]["digest"]
assert latest["comparison"]["previous"] == previous
assert latest["comparison"]["prior"]["bundle"] == snapshot["comparison"]["report"]["bundle"]
assert latest.get("historical")
assert snapshot.get("historical") and all(binding["releaseId"].startswith("fixture-") for binding in snapshot["comparison"]["bindings"])
workspace = {"revision": 1, "state":{"s":{"name":"Renamed campaign","goal":"Make a sale","url":"https://vrooli.com/apps/aquila","custom":True,"accounts":[],"posts":[],"msgs":[],"logs":[],"checks":[],"paused":False},"prefs":{"apps":{"Site analytics":True}}}}

def run(browser,width):
    context = browser.new_context(viewport={"width":width,"height":850}, has_touch=width==390, service_workers="block")
    requests = []
    errors = []
    def handle(route):
        req=route.request
        u=urlparse(req.url)
        if u.hostname!="rehearsal.invalid":
            return route.abort()
        if "/api/" in u.path:
            requests.append([req.method,u.path,u.query])
            if u.path.endswith("/workspace"):
                return route.fulfill(json=workspace)
            if u.path.endswith("/results"):
                if not u.query:
                    return route.fulfill(json={"through":"2026-04-01T00:00:00Z","days":[]})
                if u.query=="source=site&snapshot=latest" and req.method=="GET":
                    return route.fulfill(json=latest)
                if u.query==f"source=site&snapshot={previous}" and req.method=="GET":
                    return route.fulfill(json=snapshot)
                if u.query=="source=site" and req.method=="POST":
                    return route.fulfill(status=502,json={"error":"The site report could not be verified."})
            return route.fulfill(status=404,json={})
        path=assets/(u.path.lstrip("/") or "index.html")
        if not path.is_file() or assets not in path.resolve().parents:
            return route.abort()
        return route.fulfill(path=path)
    context.route("**/*",handle)
    page=context.new_page()
    page.on("pageerror",lambda err: errors.append(str(err)))
    page.set_default_timeout(15000)
    try:
        page.goto("https://rehearsal.invalid/#/results")
        page.get_by_text("Check sales",exact=True).click()
        page.get_by_text("The site report could not be verified.",exact=True).wait_for()
        page.get_by_text("Last saved comparison",exact=True).click()
        page.get_by_text("Saved comparison",exact=True).wait_for()
        page.get_by_text("1 of 10 visits",exact=False).wait_for()
        page.get_by_text("What the screenshot missed",exact=True).wait_for(state="attached")
        page.wait_for_timeout(450)
        page.screenshot(path=root/f"revised-{width}.png")
        page.get_by_text("Check the bundle and source coverage",exact=True).click()
        page.get_by_text("Initial refunds up USD 5.00",exact=True).wait_for()
        page.get_by_text("Processor net down USD 5.00",exact=True).evaluate("(node) => node.scrollIntoView({block:'center'})")
        page.wait_for_timeout(400)
        assert "79.65" in page.locator("body").inner_text()
        page.screenshot(path=root/f"refund-{width}.png")
        page.get_by_text("Previous comparison",exact=True).click()
        page.get_by_text("Saved comparison",exact=True).wait_for()
        page.get_by_text("1 of 10 visits",exact=False).wait_for()
        assert [r[2] for r in requests if r[2].startswith("source=site")] == ["source=site", "source=site&snapshot=latest", f"source=site&snapshot={previous}"]
        assert "Processor net down" not in page.locator("body").inner_text()
        page.wait_for_timeout(450)
        page.screenshot(path=root/f"comparison-{width}.png")
        page.get_by_text("Check the bundle and source coverage",exact=True).click()
        page.get_by_text("1 of 2 orders linked",exact=False).evaluate("(node) => node.scrollIntoView({block:'center'})")
        page.wait_for_timeout(450)
        page.get_by_text("1 of 2 orders linked",exact=False).wait_for()
        assert "84.65" in page.locator("body").inner_text()
        assert "79.65" not in page.locator("body").inner_text()
        page.screenshot(path=root/f"bundle-{width}.png")
        overflow=page.evaluate("Array.from(document.querySelectorAll('.oc-placement')).some(e=>e.scrollWidth>e.clientWidth+2)")
        assert not overflow
        page.get_by_text("30 days",exact=True).click()
        page.get_by_text("Inspect evidence",exact=True).first.click()
        page.get_by_text("Placement pl_G8MumkG3LARfD_rvhou7yA",exact=True).wait_for()
        assert not errors
        print(json.dumps({"width":width,"requests":requests,"overflow":overflow,"errors":errors}),flush=True)
    except Exception:
        print(width,requests,errors,page.locator("body").inner_text()[:650],flush=True)
        page.screenshot(path=root/f"failed-checks-{width}.png")
        raise
    finally:
        context.close()

with sync_playwright() as p:
    browser=p.chromium.launch(channel="chrome")
    try:
        for w in [390,1280]: run(browser,w)
    finally:
        browser.close()
