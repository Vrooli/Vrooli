"""Exercise studio preferences with all notification traffic intercepted."""
import argparse
from playwright.sync_api import sync_playwright, expect


def run(browser, url, width):
    page = browser.new_page(viewport={"width": width, "height": 740}, color_scheme="light")
    page.set_default_timeout(5000)
    settings = dict(created=True, updated=False, decisions=True)
    writes = []
    reads = []

    def notifications(route):
        if route.request.method == "PUT":
            writes.append(route.request.post_data_json)
            if len(writes) == 1:
                return route.fulfill(status=503, json={"error": "Unavailable"})
            settings.update(writes[-1])
        else:
            reads.append(True)
            if len(reads) == 1:
                return route.fulfill(status=503, json={"error": "Unavailable"})
        route.fulfill(json=settings)

    page.route("**/api/v1/settings/notifications*", notifications)
    schedule = dict(enabled=True, notifications=True, sessions=1, minutesPerItem=5, maxMinutes=30)

    def reviews(route):
        if route.request.method == "PUT":
            schedule.update(route.request.post_data_json)
        route.fulfill(json=dict(settings=schedule, pending=3, status=dict(state="placed")))

    page.route("**/api/v1/settings/reviews*", reviews)
    page.goto(url.rstrip("/") + "/#/settings")
    view = page.locator(".settings-page")
    expect(view.get_by_role("heading", name="Settings")).to_be_visible()
    view.get_by_role("button", name="Dark theme").click()
    expect(page.locator("html")).to_have_attribute("data-theme", "dark")
    view.get_by_role("button", name="System theme").click()
    expect(page.locator("html")).to_have_attribute("data-theme", "light")
    page.emulate_media(color_scheme="dark")
    expect(page.locator("html")).to_have_attribute("data-theme", "dark")
    save = view.get_by_role("button", name="Save notifications")
    expect(save).to_be_disabled()
    view.get_by_role("button", name="Retry").click()
    updated = view.get_by_role("switch", name="Changes to work")
    expect(updated).to_be_enabled()
    expect(updated).not_to_be_checked()
    updated.click()
    assert not writes
    save.click()
    expect(save).to_be_enabled()
    expect(updated).to_be_checked()
    save.click()
    expect(view.get_by_role("status")).to_have_text("Notifications saved")
    assert writes == [dict(created=True, updated=True, decisions=True)] * 2
    sessions = view.get_by_label("Sessions per day")
    sessions.fill("2")
    reminders = view.get_by_role("switch", name="Review reminders")
    reminders.click()
    view.get_by_role("button", name="Save schedule").click()
    expect(view.get_by_text("Schedule saved")).to_be_visible()
    assert schedule == dict(enabled=True, notifications=False, sessions=2, minutesPerItem=5, maxMinutes=30)
    page.reload()
    expect(sessions).to_have_value("2")
    expect(reminders).not_to_be_checked()
    expect(updated).to_be_checked()
    expect(view.get_by_role("button", name="System theme")).to_have_attribute("aria-pressed", "true")
    assert view.evaluate("e => e.scrollWidth <= e.clientWidth"), width
    page.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("url")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium, args=["--no-sandbox"])
        for width in (1440, 390, 320):
            run(browser, args.url, width)
            print("Passed", width)
        browser.close()
