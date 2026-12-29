"""Opt-in recording against the real private Linux builder and Test Genie."""
import json
import os
import re
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect


def run(browser, width, origin, tmp, out, encode):
    size = dict(width=width, height=900)
    page = browser.new_page(viewport=size, record_video_dir=tmp,
                            record_video_size=size, service_workers="block")
    page.set_default_timeout(20000)
    errors, calls = [], []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("response", lambda r: calls.append([r.request.method, urlsplit(r.url).path, r.status]))

    def local(route):
        req = route.request
        if not req.url.startswith(origin + "/"):
            return route.abort()
        if req.method == "POST" and req.url == origin + "/api/v1/builds":
            plan = req.post_data_json
            assert plan["scenario"] == "web-console" and plan["platforms"] == ["linux"]
        route.continue_(headers={**req.headers, "X-Browser-Test": os.environ["NASHIRA_BROWSER_KEY"]})

    def capture(name):
        page.wait_for_timeout(1100)
        page.screenshot(path=out / f"linux-{name}.png")
        assert page.locator("main").evaluate("el => el.scrollWidth <= el.clientWidth + 1"), name

    page.route("**/*", local)
    if path := os.getenv("NASHIRA_BROWSER_RESUME"):
        return resume(page, origin, json.loads(Path(path).read_text()), out, capture, errors, calls, encode)
    try:
        page.goto(origin + "/?page=prepare&app=web-console")
        version = page.get_by_label("Release version")
        expect(version).to_be_editable()
        version.fill("0.0.1")
        for name in ["Windows", "macOS", "Android", "iOS"]:
            page.get_by_role("checkbox", name=name, exact=True).uncheck()
        page.get_by_role("checkbox", name="Linux", exact=True).check()
        capture("plan")
        with page.expect_response(lambda r: r.request.method == "POST" and r.url == origin + "/api/v1/builds") as start:
            page.get_by_role("button", name=re.compile("^Build 1 target", re.I)).click()
        assert start.value.ok, start.value.text()
        job = start.value.json()["id"]
        print("Private build", job, flush=True)
        url = origin + "/api/v1/builds/" + job
        expect(page.locator(".track")).to_have_count(2)
        capture("start")
        previous = None
        while True:
            response = page.wait_for_event("response", predicate=lambda r: r.url == url, timeout=45000)
            result = response.json()
            tracks = result["tracks"]
            summary = [(t["id"], t["state"], t.get("message"), t.get("job_id"),
                        [s["id"] for s in (t.get("steps") or []) if s["state"] == "running"]) for t in tracks]
            if summary != previous:
                print(summary, flush=True)
                (out / "linux-build.json").write_text(json.dumps(result, indent=2))
                previous = summary
            if result.get("finished_at"):
                break
        (out / "linux-build.json").write_text(json.dumps(result, indent=2))
        review = page.get_by_role("button", name="Review release")
        expect(review).to_be_visible()
        capture("finished")
        page.locator(".track").last.click()
        capture("suite")
        review.click()
        expect(page.get_by_role("heading",name="Release checks")).to_be_visible()
        capture("review")
        assert not errors, errors
        assert not [c for c in calls if c[2] >= 400], calls
        assert tracks[0]["state"] == "completed" and len(tracks[0]["artifacts"][0]["sha256"]) == 64
        assert tracks[1]["job_id"] and tracks[1]["state"] in ("completed", "failed")
    except Exception:
        print(page.locator("body").inner_text()[:1200], errors, flush=True)
        page.screenshot(path=out / "linux-failure.png")
        raise
    finally:
        (out / "linux-requests.json").write_text(json.dumps(calls, indent=2))
        page.close()
        encode(page, "private-linux.mp4")


def resume(page, origin, record, out, capture, errors, calls, encode):
    try:
        job = record["id"]
        page.goto(origin + "/?page=building&id=" + job)
        review = page.get_by_role("button", name="Review release")
        expect(review).to_be_visible(timeout=60000)
        capture("recovered")
        page.locator(".track").last.click()
        page.get_by_text("View test phases").click()
        capture("phases")
        page.get_by_text("View test phases").click()
        page.get_by_role("button", name="Inspect files").click()
        page.get_by_text("Check offline launch").click()
        expect(page.get_by_text("Run offline check")).to_be_visible()
        capture("launch-confirmation")
        page.get_by_role("button", name="Cancel", exact=True).click()
        review.click()
        expect(page.get_by_role("heading", name="Release checks")).to_be_visible()
        capture("recovered-review")
        findings = page.get_by_role("button", name="Show findings")
        if findings.is_visible():
            findings.click()
            capture("findings")
            assert page.locator(".exception .failtag").first.evaluate("el => el.getBoundingClientRect().height < 36")
        result = page.evaluate("async url => (await fetch(url)).json()", "/api/v1/builds/" + job)
        (out / "recovered.json").write_text(json.dumps(result, indent=2))
        track = result["tracks"][1]
        assert track["job_id"] == record["tracks"][1]["job_id"]
        assert track["state"] in ("failed", "completed")
        assert not errors and all(c[2] < 400 for c in calls), (errors, calls)
        assert not any(c[0] == "POST" and c[1].startswith("/api/") for c in calls)
    finally:
        (out / "recovery-requests.json").write_text(json.dumps(calls, indent=2))
        page.close()
        encode(page, "recovery.mp4")
