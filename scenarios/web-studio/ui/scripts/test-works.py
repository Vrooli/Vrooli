"""Run with Python Playwright and Chromium. Uses an isolated design library."""
import os
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

src = Path(os.getenv('WEB_STUDIO_DIST', Path(__file__).resolve().parents[1] / 'dist'))
works = {}
for key in ['Print', 'Shipping', 'Billing', 'Archive']:
    works[key] = dict(id=key, title=key, archived=key == 'Archive',
                      primaryLabel='v1', projectId='store',
                      versions=[dict(label='v2', status='in_review'),
                                dict(label='v1', status='reviewed')])
overview = dict(works=works, workOrder=list(works), projectOrder=['store'],
                projects={'store': dict(name='Store')},
                reviews=[dict(id='Print--v2', workId='Print', versionLabel='v2', state='needs_answer')])

def serve(route):
    path = route.request.url.split('studio.test/')[-1]
    file = src / (path or 'index.html')
    if path == 'api/v1/overview':
        route.fulfill(json=overview)
    elif file.is_file():
        route.fulfill(path=file)
    else:
        route.abort()

with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv('CHROMIUM'))
    page = browser.new_page()
    page.route('**/*', serve)
    page.goto('http://studio.test/#/works')
    cards = page.locator('#worksGrid > .work-card:visible')
    expect(cards).to_have_count(3)
    assert cards.nth(0).bounding_box()['y'] == cards.nth(1).bounding_box()['y']
    page.select_option('#libraryFilter', 'needs')
    expect(cards).to_have_count(1)
    expect(cards).to_contain_text('Reviewed')
    expect(cards.locator('.wc-open')).to_have_attribute('href', '#/work/Print/v1')
    expect(cards.locator('.wc-ask')).to_have_attribute('href', '#/work/Print/v2')
    page.fill('#librarySearch', 'Billing')
    expect(page.locator('#libraryEmpty')).to_be_visible()
    page.click('[data-action=clear-library-filters]')
    expect(cards).to_have_count(3)
    page.select_option('#libraryFilter', 'archived')
    expect(cards).to_have_count(1)
    expect(cards).to_contain_text('Archive')
    page.set_viewport_size({'width': 375, 'height': 820})
    assert page.locator('.works-page').evaluate('el => el.scrollWidth <= el.clientWidth')
    page.click('.work-needs')
    expect(page.locator('.review-row')).to_have_count(1)
    expect(page.locator('.review-row')).to_contain_text('v2')
    expect(page.locator('#reviewFocus')).to_be_empty()
    page.set_viewport_size({'width': 1360, 'height': 860})
    expect(page.locator('#reviewFocus')).not_to_be_empty()
    page.set_viewport_size({'width': 375, 'height': 820})
    expect(page.locator('#reviewFocus')).to_be_empty()
    page.goto('http://studio.test/#/ratings')
    expect(page.locator('[data-action=set-review-filter].active')).to_have_attribute('data-filter', 'all')
    # Exercise the built bridge from a real parent window at both viewport sizes.
    for width in (375, 1360):
        page.set_viewport_size({'width': width, 'height': 820})
        page.set_content("""
            <script>
              window.events = [];
              addEventListener('message', e => events.push(e.data));
            </script>
            <iframe width="100%" height="780" src="/#/works"></iframe>
        """)
        page.wait_for_function("""() => events.some(e => e.t === 'HELLO' && e.appId === 'web-studio')
            && events.some(e => e.t === 'READY')""", timeout=4000)
        expect(page.frame_locator('iframe').locator('#worksGrid > .work-card:visible')).to_have_count(3)
    browser.close()
