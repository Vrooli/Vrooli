#!/usr/bin/env python3
"""Exercise the running UI and archive only the project created by this run.

Supply an output directory to retain a silent browser recording. The imported
document and measurements are synthetic and never visit a publisher.
"""
import argparse
from pathlib import Path
import re
import subprocess

from playwright.sync_api import sync_playwright

DATA = Path(__file__).parent / "testdata"


def exercise(page, base, output):
    def click(name):
        page.get_by_role("button", name=name, exact=True).first.click()
        if output:
            page.wait_for_timeout(600)

    def settle():
        if output:
            page.wait_for_timeout(1250)

    page.goto(base + "/#Start")
    page.fill("#url9", "https://example.com/field-guide?edition=winter")
    click("Check with Device Control")
    page.fill("#name", "Birch & Cairn · test data")
    page.fill("#aim", "Find the packing list for a winter walk")
    settle()
    projects = base + "/api/v1/projects"
    with page.expect_response(
        lambda response: response.url == projects and response.request.method == "POST"
    ) as created:
        click("Save without visiting")
    assert created.value.ok
    project = projects + "/" + created.value.json()["id"]
    try:
        click("Use my own HTML")
        page.fill("#markup", (DATA / "field-guide.html").read_text())
        settle()
        click("Inspect")
        page.get_by_text("Page evidence", exact=True).wait_for()
        page.mouse.wheel(0, 450)
        settle()
        click("Back to Now")
        page.locator(".desc9").filter(has_text="Section links").first.click()
        click("Review this task")
        page.get_by_role("switch", name=re.compile("Run local checks")).wait_for()
        settle()
        click("Start private work")
        page.get_by_text(re.compile("Verified 2 private")).first.wait_for(timeout=45000)
        settle()
        click("Review repair")
        dialog = page.locator("dialog")
        for expected in ("edition=winter#packing-list", "Passed · touch", "Passed · keyboard"):
            assert expected in dialog.inner_text(), expected
        settle()
        click("Close")
        click("Run history")
        dialog.locator("summary").filter(has_text="completed").wait_for()
        click("Close")
        click("Results")
        click("Import")
        page.set_input_files("#dailyCSV", DATA / "field-guide.csv")
        click("Review import")
        click("Save these results")
        chart = page.locator("#daily-chart")
        chart.wait_for()
        settle()
        chart.hover(position={"x": 220, "y": 140})
        chart.press("ArrowLeft")
        settle()
        chart.press("Enter")
        dialog.wait_for()
        settle()
        click("Close")
        page.reload()
        chart.wait_for()
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    finally:
        # The revision check fences edits made in another tab during cleanup.
        revision = page.request.get(project).json()["project"]["revision"]
        archived = page.request.delete(project, data={"revision": revision})
        if not archived.ok:
            raise RuntimeError("Could not archive " + project)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--record", type=Path)
    parser.add_argument("--chromium")
    args = parser.parse_args()
    port = int(subprocess.check_output(["vrooli", "scenario", "port", "seo-optimizer", "UI_PORT"]))
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=args.chromium)
        size = {"width": 1440, "height": 960}
        options = {"record_video_dir": args.record, "record_video_size": size} if args.record else {}
        page = browser.new_page(viewport=size, **options)
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        try:
            exercise(page, f"http://127.0.0.1:{port}", args.record)
            assert not errors, errors
        finally:
            page.context.close()
            if args.record:
                print(page.video.path())
            browser.close()


if __name__ == "__main__":
    main()
