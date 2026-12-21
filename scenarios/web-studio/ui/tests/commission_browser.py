"""Exercise the live creative brief. Intercept saves by default to preserve the library."""
import argparse
from playwright.sync_api import sync_playwright, expect


def exercise(browser, url, width):
    page = browser.new_page(viewport={"width":width, "height":900})
    page.set_default_timeout(14000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    records = {}

    def briefs(route):
        request = route.request
        if request.method == 'POST':
            record = request.post_data_json
            record.update(createdAt="2026-01-01T13:00:00Z")
            records[record["id"]] = record
            route.fulfill(json=record, status=201)
        elif request.url.split("/")[-1] in records:
            route.fulfill(json=records[request.url.split("/")[-1]])
        else:
            route.fulfill(json={"briefs":list(records.values())})

    page.route("**/api/v1/briefs**", briefs)
    page.route("**/api/v1/briefs/*", briefs)
    page.goto(url + "/#/works")
    page.locator('.page [data-action="new-work"]').click()
    frame = page.frame_locator("#commission")
    find = frame.locator
    def click(action):
        find(f'[data-a="{action}"]').first.click()
    expect(find('#goal')).to_be_visible()
    assert find('body').evaluate('() => document.documentElement.scrollWidth <= innerWidth')
    expect(find('.ref')).to_have_count(0)
    find('#goal').fill("Design an appointment calendar in SwiftUI")
    click('project')
    find('#project').fill('Independent studio')
    click('close')
    click('works')
    find('#search').fill("guide-studio")
    find('#results button').first.click()
    find('#note0').fill('Paper tones')
    click('seed')
    find('#seed').fill("732")
    click('include')
    expect(frame.frame_locator('.ref iframe').locator('.scene')).to_be_visible()
    click('chip:1:Typography')
    click('review')
    prompt = find('#prompt').input_value()
    assert all(x in prompt for x in ("SwiftUI","Independent studio","guide-studio","Paper tones","732","Typography","inputs compose")),prompt[:1100]
    click('home')
    click('remove:1')
    click('remove:0')
    expect(find('.ref')).to_have_count(0)
    click('decisions')
    click("sub:0")
    click("field:0:0")
    find("#policy").select_option("Specify")
    find("#value").fill("Single column")
    click("apply")
    click("decisions")
    click('library')
    lib = page.frame_locator('#library')
    lib.locator('input').first.fill("Risograph")
    lib.locator('#results button').first.click()
    lib.locator('.use').click()
    expect(find('[data-a="detach:0"]')).to_be_visible()
    expect(find('#goal')).to_have_value("Design an appointment calendar in SwiftUI")
    click('seed')
    find('#seed').fill("732")
    click('studio')
    studio = page.frame_locator('#fieldwork')
    expect(studio.locator(".bottom input")).to_have_value("732")
    studio.locator('[data-action="useTreatment"]').first.click()
    expect(find('.ref')).to_have_count(1)
    assert find('body').evaluate('() => document.documentElement.scrollWidth <= innerWidth')
    click('review')
    assert 'Risograph' in find('#prompt').input_value()
    assert "Single column" in find("#prompt").input_value()
    page.goto(url + "/#/work/commissioning-a-design/remix")
    page.locator('a[href="#/commission/commissioning-a-design/remix"]').first.click()
    find('#goal').fill('Improve the workflow')
    click('review')
    assert 'commissioning-a-design--remix' in find('#prompt').input_value()
    click("submit")
    expect(find('[data-a="copy"]')).to_be_visible()
    saved = next(iter(records.values()))
    assert saved["parentLabel"] == "remix" and saved["workId"] == "commissioning-a-design"
    click("exit")
    expect(page).to_have_url(url + "/#/work/commissioning-a-design/remix")
    page.locator('[data-action="work-info"]').click()
    page.locator('#briefHistory summary').click()
    page.locator('#briefHistory a').first.click()
    expect(find('#prompt')).to_have_value(saved['prompt'])
    assert not errors, errors
    page.close()
    print(f"Creative brief passed at {width}px")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    with sync_playwright() as runner:
        chromium = runner.chromium.launch(executable_path=args.chromium)
        for size in (1440, 390, 320):
            exercise(chromium, args.url.rstrip('/'), size)
        chromium.close()
