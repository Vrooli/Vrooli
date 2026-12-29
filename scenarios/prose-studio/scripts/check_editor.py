#!/usr/bin/env python3
"""Check the built editor against disposable storage and a local gateway fixture.

Run with python3 scripts/check_editor.py [path-to-built-dist] after the UI build.
Set CHROMIUM_BIN if Playwright's default Chromium is unavailable.
Set PROSE_EDITOR_PROOF_DIR to record continuity videos and screenshots.
"""
from __future__ import annotations

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

from playwright.sync_api import Browser, Page, expect, sync_playwright


def new_brief(page: Page, base: str) -> str:
    api = base + "/api/v1/studio"
    original = "The ferry leaves at five."
    run = page.request.post(api + "/save", data={
        "message": "Ferry notice", "draft": original, "localOnly": True,
    }, fail_on_status_code=True).json()
    project = page.request.post(api + "/projects", data={
        "title": "Tide tables",
        "format": "Book",
        "pieces": [{
            "title": "Crossings", "format": "Chapter", "text": original,
            "runId": run["id"], "version": 1, "source": "Timetable confirms six.",
        }],
    }, fail_on_status_code=True).json()
    route = "/pieces/" + project["pieces"][0]["id"]
    page.goto(base + route + "/brief")
    page.get_by_label("Reader and intended effect").fill("Make the last sailing clear.")
    page.get_by_role("button", name="Save brief").click()
    expect(page.get_by_role("textbox", name="Manuscript")).to_have_value(original)
    page.get_by_role("link", name="Give feedback").click()
    page.get_by_label("What should change, and why?").fill("Update the last sailing.")
    page.locator(".rvMore summary").click()
    page.get_by_label("Use the current brief").check()
    with page.expect_response(lambda r: r.url.endswith("/requests") and r.request.method == "POST") as pending:
        page.get_by_role("button", name="Suggest changes").click()
    request = pending.value.json()
    assert request["newBrief"] and request["runId"] != run["id"]
    job = page.request.get(api + "/runs/" + request["runId"], fail_on_status_code=True).json()
    inputs = job["request"]
    assert inputs["localOnly"] and not inputs.get("revisionOf") and not inputs.get("research")
    assert "Make the last sailing clear." in inputs["context"]
    assert "Timetable confirms six." in inputs["context"]
    page.get_by_role("button", name="Accept changes").click()
    expect(page.get_by_role("textbox", name="Manuscript")).to_have_value("The last ferry leaves at six.")
    return route


def review(page: Page, base: str, route: str) -> None:
    api = base + "/api/v1/studio" + route

    def current() -> dict:
        return page.request.get(api, fail_on_status_code=True).json()

    page.request.post(api + "/notes", data={"text": "Confirm this schedule."}, headers={
        "If-Match": f'"{current()["generation"]}"',
    }, fail_on_status_code=True)
    page.goto(base + route + "/proof?mode=Return")
    page.locator(".edRelease summary").click()
    page.get_by_label("Last thoughts").fill("Read the schedule.")
    page.get_by_role("button", name="Mark reviewed").click()
    expect(page.locator(".edRelease").get_by_role("status")).to_be_visible()
    page.reload()
    expect(page.locator(".pfSeal")).to_have_text("Reviewed")
    saved = current()
    assert saved["reviewed"] and saved["openNotes"] == 1
    page.goto(base + route + "/brief")
    page.get_by_label("Private facts, excerpts and sources").fill("Corrected source.")
    page.get_by_role("button", name="Save brief").click()
    expect(page.get_by_role("textbox", name="Manuscript")).to_be_visible()
    page.goto(base + route + "/proof?mode=Return")
    expect(page.locator(".pfSeal")).to_have_text("Changed")
    assert not current()["reviewed"]


def keyboard(browser: Browser, base: str, route: str) -> None:
    for locale in ("ar", "ja"):
        page = browser.new_page(locale=locale, viewport={"width": 320, "height": 820})
        page.goto(base + route + "/write")
        trigger = page.locator(".edOpen")
        expect(trigger).to_be_visible()
        expect(page.locator("html")).to_have_attribute("lang", locale)
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        first = page.locator(".edTabs a").first
        trigger.focus()
        page.keyboard.press("Enter")
        expect(first).to_be_focused()
        page.keyboard.press("Shift+Tab")
        assert page.evaluate("document.activeElement.closest('.edAside') !== null")
        page.keyboard.press("Escape")
        expect(trigger).to_be_focused()
        page.close()


def continuity(browser: Browser, base: str, width: int) -> None:
    proof = os.environ.get("PROSE_EDITOR_PROOF_DIR")
    context = browser.new_context(
        locale="en-US", viewport={"width": width, "height": 860}, has_touch=width < 700,
        record_video_dir=proof, record_video_size={"width": width, "height": 860},
    )
    page = context.new_page()
    page.set_default_timeout(6000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    api = base + "/api/v1/studio"
    original = "I was nine. The lift stopped at 17:30. Four people stepped out."
    other = "I was eleven. The lift stopped at 17:08. Three people stepped out."
    project = page.request.post(api + "/projects", data={
        "title": "The landing", "format": "Book",
        "pieces": [
            {"title": "The witness", "format": "Chapter", "text": original,
             "source": "The guard saw three people at 17:08."},
            {"title": "The register", "format": "Chapter", "text": other},
        ],
    }, fail_on_status_code=True).json()
    first, second = ["/pieces/" + p["id"] for p in project["pieces"]]

    def shot(name: str) -> None:
        assert not errors, errors
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if proof:
            page.screenshot(path=Path(proof) / f"continuity-{width}-{name}.png")

    def read(route: str) -> dict:
        return page.request.get(api + route, fail_on_status_code=True).json()

    def click(name: str) -> None:
        page.get_by_role("button", name=name, exact=True).click()

    page.goto(base + first + "/proof?mode=Evidence")
    expect(page.get_by_role("heading", name="Different times")).to_be_visible()
    expect(page.locator(".pfEvidence mark")).to_have_text("17:08")
    click("Next finding")
    expect(page.get_by_role("heading", name="Different counts")).to_be_visible()
    expect(page.locator(".pfEvidence mark")).to_have_text("three people")
    page.get_by_role("link", name="Continuity").click()
    expect(page.get_by_role("heading", name="Different ages")).to_be_visible()
    shot("comparison")
    click("Keep with reason")
    expect(page.get_by_role("button", name="Save decision")).to_be_disabled()
    reason = "The two interviews took place two years apart."
    page.get_by_label("Reason", exact=True).fill(reason)
    click("Save decision")
    expect(page.locator(".pfSaved p[role=status]")).to_have_text(reason)
    page.reload()
    expect(page.locator(".pfSaved p[role=status]")).to_have_text(reason)
    page.get_by_role("link", name="Read & edit related piece").click()
    expect(page.locator(".pfProof > .tag")).to_have_text("The register")
    expect(page.locator(".pfSaved p[role=status]")).to_have_text(reason)
    assert second in page.url
    page.locator(".pfSaved").scroll_into_view_if_needed()
    shot("kept")
    click("Reopen")
    expect(page.get_by_role("button", name="Keep with reason")).to_be_visible()
    assert read(first)["openNotes"] == 1 and read(second)["openNotes"] == 1
    click("Keep with reason")
    expect(page.get_by_role("textbox", name="Reason")).to_have_value(reason)
    click("Save decision")
    expect(page.locator(".pfSaved p[role=status]")).to_have_text(reason)
    click("Next finding")
    expect(page.get_by_role("heading", name="Different times")).to_be_visible()
    click("Revise")
    page.get_by_role("textbox", name="Revision").fill("17:30")
    click("Review changes")
    expect(page.get_by_role("button", name="Accept changes")).to_be_visible()
    shot("diff")
    click("Accept changes")
    updated = other.replace("17:08", "17:30")
    expect(page.get_by_role("textbox", name="Manuscript")).to_have_value(updated)
    assert read(first)["text"] == original and read(second)["text"] == updated
    for route in (first, second):
        notes = read(route)["notes"]
        assert len(notes) == 1 and notes[0]["resolved"] and notes[0]["reason"] == reason
    page.goto(base + first + "/proof?mode=Continuity")
    expect(page.locator(".pfSaved p[role=status]")).to_have_text(reason)
    click("Next finding")
    expect(page.get_by_role("heading", name="Different counts")).to_be_visible()
    shot("after")
    video = page.video
    context.close()
    if video and proof:
        video.save_as(Path(proof) / f"continuity-{width}.webm")
        video.delete()


def citation_revision(browser: Browser, base: str, width: int) -> None:
    """A percentage copied from another sentence cannot justify a checkout claim."""
    proof = os.environ.get("PROSE_EDITOR_PROOF_DIR")
    page = browser.new_page(locale="en-US", viewport={"width": width, "height": 920})
    page.set_default_timeout(7000)
    api = base + "/api/v1/studio"
    source = "[1] Checkout recovered 12% of interrupted orders. Billing recovered 72% of pending charges."
    text = "Checkout recovered 72% of interrupted orders [1]."
    result = page.request.post(api + "/projects", data={
        "title": "Recovery rates", "format": "Article",
        "pieces": [{"title": "Payment review", "text": text, "source": source}],
    }, fail_on_status_code=True).json()
    route = "/pieces/" + result["pieces"][0]["id"]
    facts = base + route + "/proof?mode=Evidence"
    page.goto(facts)
    expect(page.get_by_role("heading", name="Check this citation")).to_be_visible()
    expect(page.locator(".pfQuote mark")).to_have_text(text[:-1])
    expect(page.locator(".pfEvidence")).to_contain_text(source)
    page.locator(".pfEvidence").scroll_into_view_if_needed()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    if proof:
        page.screenshot(path=Path(proof) / f"citation-{width}.png")
    page.get_by_role("button", name="Revise", exact=True).click()
    corrected = text.replace("72%", "12%")
    page.get_by_role("textbox", name="Revision").fill(corrected[:-1])
    page.get_by_role("button", name="Review changes").click()
    page.get_by_role("button", name="Accept changes").click()
    expect(page.get_by_role("textbox", name="Manuscript")).to_have_value(corrected)
    with page.expect_response("**/inspection/analyze") as response:
        page.goto(facts)
    assert response.value.ok and not response.value.json().get("citationChecks")
    expect(page.get_by_role("heading", name="Check this figure")).to_be_visible()
    expect(page.locator(".pfQuote mark")).to_have_text("12%")
    assert page.request.get(api + route).json()["source"] == source
    page.close()


def check(dist: Path) -> None:
    root = Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory(prefix="prose-editor-") as folder:
        (Path(folder) / "dist").symlink_to(dist.resolve(strict=True), target_is_directory=True)
        marker = Path(folder) / "url"
        with subprocess.Popen(
            ["go", "test", "-count=1", "-timeout=3m", "-run", "^TestBrowserDesk$", "."],
            cwd=root / "api",
            env={**os.environ, "PROSE_BROWSER_TEST_DIR": folder, "PROSE_BROWSER_FIXTURE_GATEWAY": "1"},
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
                    route = new_brief(page, base)
                    review(page, base, route)
                    keyboard(browser, base, route)
                    for width in (1360, 320):
                        citation_revision(browser, base, width)
                        continuity(browser, base, width)
                    browser.close()
            finally:
                marker.unlink(missing_ok=True)
            if server.wait():
                raise RuntimeError("Browser fixture failed")
    print("Fresh local request, final read, source changes, keyboard return, citation revision and paired continuity checks passed.")


if __name__ == "__main__":
    check(Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).resolve().parents[1] / "ui/dist")
