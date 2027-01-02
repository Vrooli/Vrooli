"""Reopen a deferred, built-in probe with a keyboard, touch and Arabic layout."""
import io
import os
from pathlib import Path

from PIL import Image
import requests

from browser import API, URL, CHROME, ready, page_for, sync_playwright


def probe():
    buffer = io.BytesIO()
    Image.new("RGB", (112, 84), (18, 107, 121)).save(buffer, "PNG")
    accepted = requests.post(
        API + "/analysis/probe",
        headers={"Prefer": "respond-async"},
        files={"file": ("print.png", buffer.getvalue(), "image/png")},
        timeout=10,
    )
    assert accepted.status_code == 202, (accepted.status_code, accepted.text[:120])
    job = accepted.json().get("jobId") or accepted.json()["job_id"]
    rpc = URL + "/vrooli.image_tools.v1.jobs.JobsService/"
    try:
        final = requests.post(rpc + "WaitJob", json={"id": job}, timeout=30)
    except requests.Timeout:
        requests.post(rpc + "CancelJob", json={"id": job}, timeout=5).raise_for_status()
        raise
    final.raise_for_status()
    assert final.json()["job"]["state"].endswith("SUCCEEDED"), final.text[:300]
    return job


def check_dimensions(report):
    # Logical text alone also matches if bidi layout reverses width and height.
    report.wait_for()
    coords = report.evaluate("""element => {
        const range = document.createRange();
        const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
        const x = {};
        while (walker.nextNode()) {
            const node = walker.currentNode;
            for (const part of ["112", "×", "84", "PNG"]) {
                const i = node.data.indexOf(part);
                if (i >= 0 && !(part in x)) {
                    range.setStart(node, i);
                    range.setEnd(node, i + part.length);
                    x[part] = range.getBoundingClientRect().x;
                }
            }
        }
        return x;
    }""")
    assert coords["112"] < coords["×"] < coords["84"] < coords["PNG"], coords


def inspect(page, job, layout):
    errors, reads = [], []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("request", lambda req: reads.append(req.url) if "/blobs/out/analysis-" in req.url else None)
    arabic = layout == "ar"
    if arabic:
        page.goto(URL + "/settings")
        for option in ("Night", "Larger", "العربية"):
            page.get_by_role("button", name=option, exact=True).tap()
        page.locator("html[lang=ar] .app[data-theme=night]").wait_for()
        page.set_viewport_size({"width": 320, "height": 700})
    page.goto(URL + "/activity?job=" + job)
    dialog = page.get_by_role("dialog")
    reveal = dialog.get_by_role("button", name="عرض التقرير" if arabic else "Show report")
    reveal.wait_for()
    assert not reads
    if layout == "wide":
        reveal.focus()
        page.keyboard.press("Enter")
    else:
        reveal.tap()
    page.evaluate("document.fonts.ready")
    if arabic:
        assert page.locator("html").get_attribute("dir") == "rtl"
    check_dimensions(dialog.get_by_text("112 × 84 · PNG", exact=False))
    assert len(reads) == 1 and reads[0].endswith("analysis-" + job + ".json"), reads
    assert dialog.evaluate("el => el.scrollWidth <= el.clientWidth + 1")
    shots = os.getenv("IMAGE_TOOLS_TEST_SHOTS")
    if shots:
        Path(shots).mkdir(exist_ok=True, parents=True)
        page.screenshot(path=Path(shots) / (layout + "-report.png"))
    if layout == "wide":
        dialog.get_by_role("button", name="4", exact=True).click()
        dialog.get_by_role("textbox").fill("Accurate size")
        dialog.get_by_role("button", name="Rate result").click()
    elif layout == "phone":
        # A new browser context must recover the rating from the service.
        assert dialog.get_by_role("button", name="4", exact=True).get_attribute("aria-pressed") == "true"
        assert dialog.get_by_role("textbox").input_value() == "Accurate size"
        dialog.get_by_role("button", name="Clear rating").tap()
        dialog.get_by_role("button", name="Clear rating").tap()
    else:
        assert dialog.get_by_role("button", name="4", exact=True).get_attribute("aria-pressed") == "false"
        page.keyboard.press("Escape")
    dialog.wait_for(state="hidden")
    assert "job=" not in page.url and not errors, (page.url, errors)
    print(layout, "deferred probe, 112 × 84 in display order, one reveal and return", flush=True)


ready()
requests.post(API + "/library/libraries", json={"name": "Test prints", "timezone": "UTC"}, timeout=5).raise_for_status()
job_id = probe()
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=CHROME)
    try:
        for size in ("wide", "phone", "ar"):
            test_page = page_for(browser, phone=size != "wide")
            try:
                inspect(test_page, job_id, size)
            finally:
                test_page.context.close()
    finally:
        browser.close()
