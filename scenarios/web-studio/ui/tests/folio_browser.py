"""Exercise Folio on the running UI without writing operator feedback."""
import argparse
from playwright.sync_api import sync_playwright, expect


def exercise(browser, url, width):
    page = browser.new_page(viewport={"width": width, "height": 920})
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.set_default_timeout(9000)
    page.goto(url + "/#/library")
    library = page.frame_locator("#library")
    brief = page.frame_locator("#commission")

    def check():
        assert not errors, errors
        assert library.locator("body").evaluate(
            "() => document.documentElement.scrollWidth <= innerWidth"
        )

    expect(library.locator(".tile").first).to_be_visible()
    assert library.locator(".tile").count() >= 230
    assert library.locator(".tile img").count() >= 84
    check()
    for title in ("synthwave", "line and spectrum"):
        library.locator('[aria-label="Search"]').fill(title)
        library.locator(".tile").first.click()
        library.locator(".mini").nth(2).click()
        check()
        library.get_by_text("+ Add to brief", exact=True).click()
        if title == "synthwave":
            library.locator(".hero button").first.click()
    library.get_by_text("Preview brief", exact=False).first.click()
    library.locator("dialog textarea").first.fill("Only the colors")
    library.get_by_text("Use in brief", exact=True).click()
    expect(brief.locator('[data-a^="detach:"] img')).to_have_count(2)
    brief.locator("#goal").fill("A field study")
    brief.locator('[data-a="review"]').click()
    prompt = brief.locator("#prompt").input_value()
    assert "Only the colors" in prompt and "folio:line-and-spectrum:2" in prompt
    brief.locator('[data-a="home"]').click()
    brief.locator('[data-a="strategy"]').click()
    brief.locator('[data-a="proven"]').click()
    expect(library.locator('[aria-label="Coverage"]')).to_have_value("Repeated task success")
    page.goto(url + "/#/quality")
    expect(library.locator("#lab")).to_be_visible()
    check()
    library.get_by_text("Schedule", exact=True).click()
    expect(library.locator("#hours")).to_be_visible()
    check()
    library.locator("dialog").get_by_text("Close", exact=True).click()
    expect(library.locator("nav button")).to_have_count(0)
    page.goto(url + "/#/library")
    expect(page).to_have_url(url + "/#/library")
    check()
    page.close()
    print(f"Folio passed at {width}px")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    with sync_playwright() as runner:
        chromium = runner.chromium.launch(executable_path=args.chromium)
        for size in (1440, 390, 320):
            exercise(chromium, args.url.rstrip("/"), size)
