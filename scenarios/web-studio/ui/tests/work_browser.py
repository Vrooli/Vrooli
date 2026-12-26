"""Exercise the review flow without altering operator work or sending notifications."""
import argparse
import re
from playwright.sync_api import sync_playwright, expect


def run(browser, url, width):
    page = browser.new_page(has_touch=width < 1024, viewport={"width": width, "height": 915})
    page.set_default_timeout(4500)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(url + "/#/works")
    expect(page.locator(".work-card").first).to_be_visible()
    assert not page.locator(".wc-version").count()
    expect(page.locator(".side-nav a")).to_have_count(4)
    expect(page.locator(".sidebar-top [data-nav=settings]")).to_have_count(1)
    expect(page.locator(".sidebar :is(.theme-group,.side-work,.sample-note)")).to_have_count(0)
    page.goto(url + "/#/work/library-and-quality")
    expect(page.locator(".vhead")).to_be_visible()
    for label in ["bench", "folio"]:
        target = url + "/#/work/library-and-quality/" + label
        page.goto(target)
        expect(page.locator(".version-thumb.active .vt-label")).to_have_text(label)
        assert page.locator(".vhead").evaluate("e=>e.scrollWidth <= e.clientWidth"), width
        assert not page.get_by_text("Request decision").count()
        assert not page.locator(".vhead [data-action=run-capture]").count()
        page.locator("[data-action=work-info]").click()
        expect(page.locator(".modal h3")).to_contain_text(label)
        page.locator(".modal [aria-label=Close]").click()
        page.locator("[data-stage]").click()
        expect(page.locator("dialog[open] input")).to_have_count(6)
        page.locator("dialog[open]").get_by_text("Close").click()
        if page.locator("[data-handoff]").count():
            page.locator("[data-handoff]").click()
            expect(page.locator("dialog[open] textarea")).to_have_value(re.compile(label))
            page.locator("dialog[open]").get_by_text("Close").click()
        page.get_by_text("Compare",exact=True).first.click()
        expect(page.locator("[data-compare-select=b]")).to_have_value(label)
        page.get_by_text("Exit compare",exact=True).click()
        expect(page).to_have_url(target)
        page.get_by_text("Request version",exact=True).click()
        frame = page.frame_locator("#commission")
        expect(frame.locator(".revision-origin")).to_contain_text(label)
        frame.locator('[data-a="exit"]').first.click()
        expect(page).to_have_url(target)
    for path, choice in [("personal-planner-redesign/v4-shell","Day"),
                         ("nooch-nutrition-planner-redesign/v3-shell","7:30 am")]:
        page.goto(url + "/#/work/" + path)
        if width < 1024:
            page.locator('[data-pane="preview"]').click()
        top = page.frame_locator('[data-shell-region="topbar"]')
        stage = page.frame_locator('#previewFrame')
        option = top.get_by_text(choice, exact=True).first
        expect(option).to_be_visible()
        option.evaluate("el => el.ownerDocument.fonts.ready.then(() => true)")
        expect(page.locator('[data-shell-region="topbar"].measured')).to_be_visible()
        expect(top.locator("[data-go]:visible, [data-act=pscreen]:visible, .ptitle:visible, .pc-id:visible")).to_have_count(0)
        assert top.locator("button:visible").evaluate_all("els=>Math.max(...els.map(e=>e.getBoundingClientRect().y))-Math.min(...els.map(e=>e.getBoundingClientRect().y)) < 6")
        if width < 1024:
            option.tap()
        else:
            option.click()
        expect(option).to_have_class(re.compile("on"))
        expect(stage.locator('[data-ws-region="topbar"]')).to_be_hidden()
        if width < 1024:
            page.locator('[data-pane="detail"]').click()
        sidebar = page.frame_locator('[data-shell-region="sidebar"]')
        expect(sidebar.locator(".notes")).to_be_visible()
        assert page.locator(".review-rail").evaluate("rail=>Math.abs(rail.clientHeight-rail.querySelector('[data-shell-region=sidebar]').clientHeight)<2")
        if width > 1024:
            assert page.locator("#detailTabs").evaluate("e=>Math.abs(e.getBoundingClientRect().left-document.querySelector('.review-rail').getBoundingClientRect().left)<2")
        page.locator('[data-tab="feedback"][role=tab]').click()
        page.locator('[data-tab="shell"][role=tab]').click()
        expect(sidebar.locator(".notes")).to_be_visible()
        if width < 1024:
            page.locator('[data-pane="preview"]').click()
        expect(option).to_have_class(re.compile("on"))
    assert not errors,errors
    page.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("url")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=args.chromium, args=["--no-sandbox"])
        for width in (1440,390,320):
            run(browser,args.url,width)
            print("Passed",width)
