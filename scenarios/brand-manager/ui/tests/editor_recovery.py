"""Run via TestEditorRecoveryBrowser against the production UI and a temporary repo."""
import os
import sys

from playwright.sync_api import expect, sync_playwright


def exercise(page, *, flat):
    def click(action):
        page.locator(f'[data-a="{action}"]:visible').first.click()

    page.goto(sys.argv[1] + ("/?no3d" if flat else ""))
    page.wait_for_selector("html[data-ready]")
    click("go:new")
    click("door:file")
    page.locator("#fi").set_input_files({
        "name": "Peak.svg",
        "mimeType": "image/svg+xml",
        "buffer": (
            b'<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512">'
            b'<rect width="512" height="512" fill="#103639"/>'
            b'<path d="M90 382L256 96L422 382Z" fill="#f6ad58"/></svg>'
        ),
    })
    page.wait_for_selector('[data-a="splitIt"],[data-a="ladd"]')
    if page.locator('[data-a="splitIt"]').is_visible():
        click("splitIt")
    expect(page.locator("#ms")).to_contain_text("Android foreground")

    if flat:
        expect(page.locator(".stage.no3")).to_be_visible()

    # Interrupt two browser APIs, leaving the actual editor, analysis, and
    # actions intact. This specifically covers a failure during a new edit.
    restore = page.evaluate_handle("""() => {
      const context = HTMLCanvasElement.prototype.getContext;
      const read = CanvasRenderingContext2D.prototype.getImageData;
      HTMLCanvasElement.prototype.getContext = function(...args) {
        if (this.matches(".stage canvas[data-l]")) throw Error("No canvas context");
        return context.apply(this, args);
      };
      CanvasRenderingContext2D.prototype.getImageData = function(...args) {
        if (this.canvas.width === 432 && args[2] === 432)
          throw Error("Cannot inspect the foreground");
        return read.apply(this, args);
      };
      return () => {
        HTMLCanvasElement.prototype.getContext = context;
        CanvasRenderingContext2D.prototype.getImageData = read;
      };
    }""")
    click("ladd")
    click("laddS:star")
    preview = page.get_by_role("button", name="Retry previews")
    expect(preview).to_have_count(1)
    expect(page.locator("#ms")).to_contain_text("Cannot inspect the foreground")
    expect(page.locator("#ms")).to_contain_text("light browser tab")
    restore.evaluate("restore => restore()")
    restore.dispose()
    preview.click()
    expect(preview).to_have_count(0)
    click("retryMeasurements")
    expect(page.locator("#ms")).to_contain_text("Android foreground")
    expect(page.locator("#ms [role=alert]")).to_have_count(0)
    expect(page.get_by_role("heading", name="Star", exact=True)).to_be_visible()
    assert page.locator(".stage canvas[data-l]").evaluate_all("""canvases =>
      canvases.some(c => c.getContext("2d").getImageData(0, 0, c.width, c.height)
        .data.some((value, i) => i % 4 === 3 && value > 0))"""), "Empty stage after retry"


with sync_playwright() as automation:
    browser = automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    try:
        for flat in (False, True):
            page = browser.new_page(viewport={"width": 1360, "height": 880})
            page.set_default_timeout(12000)
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            try:
                exercise(page, flat=flat)
                assert not errors, errors
            except Exception:
                print(page.locator("body").inner_text()[-1000:], errors)
                raise
            finally:
                page.context.close()
    finally:
        browser.close()
