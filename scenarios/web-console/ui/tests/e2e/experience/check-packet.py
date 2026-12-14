from pathlib import Path
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect
import os
import json

prefix = "fixture-" + os.environ["WC_REVIEW_SOURCE"] + "-"
out = Path(os.environ['WC_REVIEW_OUTPUT'])
probe = Path(__file__).resolve().parents[5] / 'ui-health/api/internal/uiruntime/capture'

def capture(page, name):
    source = (probe / 'common.js').read_text() + (probe / (name + '.js')).read_text()
    return page.evaluate("() => {" + source + "}")

def check_frame_constraint(page, frame):
    # Inject actual overflow even when the layout absorbs stale frame heights.
    def sample():
        elements = capture(page, 'layout')['layout']['elements']
        return next(row for row in elements if row['tag'] == 'iframe' and row.get('dialogFrameHeight'))
    fit = sample()
    assert abs(fit['rect']['height'] - fit['dialogFrameHeight']) < 1, fit
    original = frame.evaluate("el => el.style.cssText")
    try:
        assert abs(fit['rect']['height'] - fit['inspectorFrameHeight']) < 1
        frame.evaluate("el => { el.style.flex = 'none'; el.style.height = '150px' }")
        collapsed = sample()
        assert collapsed['rect']['height'] == 150 and collapsed['inspectorFrameHeight'] == fit['inspectorFrameHeight']
        frame.evaluate("(el, value) => el.style.cssText = value", original)
        frame.evaluate("el => el.style.height = '80dvh'")
        protected = sample()
        assert abs(protected['rect']['height'] - fit['rect']['height']) < 1
        frame.evaluate("(el, px) => { el.style.flex = 'none'; el.style.height = px + 'px' }", fit['dialogFrameHeight'] + 64)
        clipped = sample()
        assert clipped['inScrollContainer']
        assert clipped['rect']['height'] - clipped['dialogFrameHeight'] > 40, clipped
    finally:
        frame.evaluate("(el, value) => el.style.cssText = value", original)

def check_control(page):
    # Replay an invisible grabber over the actual header action, after enough
    # background content to exhaust the former document-order capture budget.
    button = page.get_by_role('button', name='Text view')
    button.evaluate("""el => {
        const longList = document.createElement('div');
        longList.hidden = true;
        longList.id = 'prior-content';
        longList.innerHTML = '<div></div>'.repeat(300);
        document.body.prepend(longList);
        el.id = 'view-switch';
    }""")
    def target():
        rows = capture(page, 'layout')['layout']['elements']
        assert len(rows) <= 250
        return next(r for r in rows if r['nodeKey'] == '#view-switch')
    before = target()
    assert not before.get('centerInterceptedBy')
    button.focus()
    focus = capture(page, 'focus')['keyboardFocus']
    assert focus['nodeKey'] == before['nodeKey'] and focus['nodeIdentity'] == before['nodeIdentity']
    button.evaluate("""el => {
        const grabber = document.createElement('button');
        grabber.id = 'grabber';
        grabber.style.cssText = 'position:absolute;inset:0;z-index:20;opacity:0';
        el.parentElement.style.position = 'relative';
        el.parentElement.append(grabber);
    }""")
    assert target()['centerInterceptedBy'] == '#grabber'
    page.evaluate("""() => {
        const grabber = document.getElementById('grabber');
        grabber.parentElement.style.removeProperty('position');
        grabber.remove();
        document.getElementById('prior-content').remove();
    }""")
    assert not target().get('centerInterceptedBy')
    button.evaluate("el => el.removeAttribute('id')")

def check_direct_links(page):
    held = []
    attempts = 0
    def approval(route):
        nonlocal attempts
        key = urlparse(route.request.url).path.split('/')[-1]
        if key == 'missing':
            return route.fulfill(status=404, json={'message': 'missing'})
        if key == 'older':
            held.append(route)
            return
        assert key == 'latest'
        attempts += 1
        if attempts == 1:
            return route.fulfill(status=503, json={'message': 'temporary outage'})
        route.fulfill(json={'approval': {'id': key, 'question': 'Review the new plan?',
            'state': 'pending', 'recommended': 'yes', 'reversible': True,
            'options': [{'key': 'yes', 'label': 'Proceed'}, {'key': 'no', 'label': 'Wait'}]}})

    pattern = '**/api/v1/approvals/*'
    page.route(pattern, approval)
    page.evaluate("openDecision('missing')")
    expect(page.get_by_text("This decision is no longer available.", exact=True)).to_be_visible()
    page.get_by_role('button', name='View all', exact=True).click()
    expect(page.get_by_test_id('approval-row-packet')).to_be_visible()
    page.evaluate("openDecision('older')")
    expect(page.get_by_text('Loading approvals…', exact=True)).to_be_visible()
    page.evaluate("openDecision('latest')")
    page.get_by_role('button', name='Retry', exact=True).click()
    note = page.get_by_test_id('approvals-note')
    note.fill('Keep this draft')
    assert attempts == 2 and len(held) == 1
    with page.expect_request_finished(predicate=lambda r: r.url.endswith('/approvals/older')):
        held.pop().fulfill(json={'approval': {'id': 'older', 'question': 'Old plan?', 'state': 'answered'}})
    page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
    expect(note).to_have_value('Keep this draft')
    expect(page.get_by_test_id('approvals-answer-recommended')).to_be_enabled()
    # The host toolbar and RCL inspector must change layout together without
    # remounting the decision or discarding edits on either side of 56rem.
    if page.viewport_size['width'] == 390:
        back = page.get_by_role('button', name='View all', exact=True)
        for width in (896, 895, 896):
            page.set_viewport_size({'width': width, 'height': 820})
            if width == 895:
                expect(back).to_be_visible()
                expect(page.get_by_role('searchbox')).to_be_hidden()
            else:
                expect(back).to_be_hidden()
                expect(page.get_by_role('searchbox')).to_be_visible()
                expect(page.get_by_test_id('approval-row-packet')).to_be_visible()
            expect(note).to_be_visible()
            expect(note).to_have_value('Keep this draft')
    page.unroute(pattern, approval)

def route(request):
    url = urlparse(request.request.url)
    if url.hostname not in ('hub.test', 'console.test'):
        return request.abort()
    if url.path in ('/', '/embedded/asks/packet'):
        return request.fulfill(content_type='text/html', body='<!doctype html><meta name="viewport" content="width=device-width"><link rel="stylesheet" href="/style.css"><div id="root"></div><script type="module" src="/app.js"></script>')
    if url.path == "/api/v1/auth/subscription/access-token":
        return request.fulfill(json={"access_token": "fixture", "expires_at": "2099-01-01T00:00:00Z"})
    if url.path.endswith('/packet-host'):
        return request.fulfill(content_type='text/plain', body='https://console.test')
    if url.path.endswith('/brief.html'):
        # Use the real Hub kit and bridge. The document can draft an answer,
        # while the enclosing host retains the only submission control.
        return request.fulfill(content_type='text/html', body="""<main>
          <h1>More room for the conversation</h1>
          <p>Back stays beside the session name. Close moves into More.</p>
          <div class="hub-pair">
            <section><strong>320 px phone</strong><p>70 → 154 px for the title</p></section>
            <section><strong>390 px phone</strong><p>79 → 163 px for the title</p></section>
          </div>
          <div class="hub-groups"><details class="hub-group"><summary>Review changes</summary>
            <p>Retain keyboard focus on return. Keep the same message reader open across window sizes.</p>
          </details></div>
          <button onclick="hub.prefill('answer','yes')">Draft Ship</button>
          <button class="is-quiet" onclick="hub.prefill('answer','no')">Draft Hold</button>
        </main>""")
    build = Path(os.environ['WC_REVIEW_BUILD'])
    root = Path(os.environ['WC_REVIEW_HUB']) if url.hostname == 'hub.test' else build / 'console'
    file = (root / url.path.lstrip('/')).resolve()
    if root in file.parents and file.is_file():
        return request.fulfill(path=str(file))
    return request.abort()

with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.environ.get('CHROME_BIN'))
    page = browser.new_page(color_scheme="dark")
    page.route('**/*', route)
    errors = []
    page.on('pageerror', lambda error: errors.append(str(error)))
    page.set_default_timeout(6500)
    draft_label = "Choose an answer"
    for width, height in [(1200,820),(390,820),(320,820),(667,390),(844,390)]:
        page.set_viewport_size({'width':width, 'height':height})
        page.goto('https://console.test/')
        row = page.get_by_test_id('approval-row-packet')
        row.wait_for()
        page.evaluate("async () => {await new Promise(requestAnimationFrame); await Promise.allSettled(document.getAnimations().filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished))}")
        expect(row).to_contain_text('Archive reader release')
        deletion = page.get_by_test_id('approval-row-other0')
        expect(deletion).to_contain_text('Delete 43 builds and their logs permanently?')
        expect(deletion).to_contain_text('Not reversible')
        expect(page.get_by_test_id('approval-row-other1')).not_to_contain_text('Not reversible')
        assert deletion.evaluate('el => el.scrollWidth <= el.clientWidth+1')
        search = page.get_by_role('searchbox', name='Search attention…')
        assert page.locator('[data-rcl-input-group] select').first.evaluate("el => getComputedStyle(el).appearance !== 'none'")
        # Exercise an independently resizing toolbar without changing viewport size.
        original = search.evaluate("el => el.style.cssText")
        try:
            for pixels, hint in [(190, 'Search attention…'), (100, 'Search'), (28, ''), (190, 'Search attention…')]:
                search.evaluate("""(el, w) => {
                    el.style.setProperty('inline-size', w+'px', 'important')
                    el.style.setProperty('min-inline-size', w+'px', 'important')
                    el.style.setProperty('max-inline-size', w+'px', 'important')
                }""", pixels)
                expect(search).to_have_attribute('placeholder', hint)
                expect(search).to_have_accessible_name('Search attention…')
                if pixels == 100:
                    def overflow():
                        rows = capture(page, 'layout')['layout']['elements']
                        return next(row['placeholderOverflowPx'] for row in rows
                                    if row['tag'] == 'input' and row['type'] == 'search')
                    assert overflow() == 0
                    try:
                        search.evaluate("el => el.placeholder = 'Search attention…'")
                        assert overflow() > 1
                    finally:
                        search.evaluate("(el, hint) => el.placeholder = hint", hint)
        finally:
            search.evaluate('(el, css) => el.style.cssText = css', original)
        page.evaluate("() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))")
        # Short metadata and risk should share a line. Longer localized
        # labels wrap without squeezing the title or overflowing the list.
        assert deletion.evaluate('''el => {
            const meta = el.querySelector('[data-rcl-collection-meta]');
            const badge = el.querySelector('[data-rcl-status-badge]');
            const center = node => node.getBoundingClientRect().top + node.getBoundingClientRect().height / 2;
            const shared = Math.abs(center(meta) - center(badge)) < 1;
            const original = meta.textContent;
            try {
                meta.textContent = 'Long project name '.repeat(12);
                return shared && badge.getBoundingClientRect().top >= meta.getBoundingClientRect().bottom
                    && el.scrollWidth <= el.clientWidth + 1;
            } finally { meta.textContent = original; }
        }''')
        labels = page.locator('[data-rcl-collection-group]')
        expect(labels).to_have_count(3)
        expect(labels.first).to_contain_text('Web Console')
        expect(labels.first).to_contain_text('2')
        expect(labels.last).to_contain_text('No group')
        expect(row).not_to_contain_text('Web Console')
        assert labels.first.evaluate("el => !el.closest('[data-rcl-collection-key]')")
        assert page.locator('[data-rcl-collection-key]').evaluate_all("rows => rows.map(row => row.dataset.rclCollectionKey)") == ['approval:packet','approval:other1','approval:other0','approval:other2']
        if width < 896:
            page.screenshot(path=str(out/f'{prefix}attention-list-{width}.png'))
            row.click()
        frame = page.locator('iframe[title="Interactive decision"]')
        try:
            frame.wait_for(state='visible')
            sealed = frame.content_frame.frame_locator('iframe[sandbox="allow-scripts"]')
            document = frame.content_frame.locator('iframe[sandbox="allow-scripts"]')
            document.wait_for(state="visible")
            lead = document.evaluate("el => el.getBoundingClientRect().top + scrollY")
            print("space above HTML", width, lead)
            assert 0 < lead <= 80, (width, lead)
            sealed.get_by_text('Review changes').click()
            sealed.get_by_text('Retain keyboard focus', exact=False).last.wait_for()
            expect(sealed.locator("summary")).to_be_in_viewport(ratio=0.99)
            assert frame.content_frame.locator("body").evaluate("b => b.scrollWidth <= innerWidth + 1")
            box = frame.bounding_box()
            print(width,box)
            assert box['width'] > width * 0.45 and box['height'] > height * (0.80 if height >= 800 else 0.60)
            # Keep at least three quarters of landscape height for the packet.
            if height == 390:
                assert box["height"] >= height * .75, box
            elif width <= 390:
                assert box["height"] >= height * .86, box
            assert frame.evaluate("f => Math.abs(f.getBoundingClientRect().height - f.parentElement.clientHeight) <= 1")
            # Check clipping by the drawer as well as the browser viewport.
            expect(frame).to_be_in_viewport(ratio=0.995)
            for label in ['Previous conversation', 'Next conversation']:
                expect(frame.content_frame.get_by_role('button', name=label)).to_have_count(0)
            if width < 768:
                choose = frame.content_frame.get_by_role('button', name=draft_label, exact=True)
                choose.scroll_into_view_if_needed()
                expect(choose).to_be_in_viewport(ratio=0.99)
                choose.click(trial=True)
            elif height == 390:
                send = frame.content_frame.get_by_role("button", name="Send answer", exact=True)
                send.scroll_into_view_if_needed()
                expect(send).to_be_in_viewport(ratio=0.99)
                send.click(trial=True)
                sealed.get_by_role("button", name="Draft Hold").click(trial=True)
            assert box['y'] >= 0 and box['y'] + box['height'] <= page.viewport_size['height'] + 1
            assert box['x'] >= 0 and box['x'] + box['width'] <= width + 1
            if width in (320, 390):
                draft_label = "Hold" if width == 390 else "Ship"
                sealed.get_by_role("button", name="Draft " + draft_label).click()
                expect(frame.content_frame.get_by_role("button", name=draft_label, exact=True)).to_be_visible()
                frame.content_frame.locator("body").evaluate("el => window.scrollTo(0,0)")
                assert document.evaluate("el => el.clientHeight > innerHeight * 0.5")
            frame.content_frame.locator("body").evaluate("el => window.scrollTo(0,0)")
            if width in (320, 390):
                # The host must never cover a recommendation or a document action.
                bar = frame.content_frame.get_by_role("button", name=draft_label, exact=True)
                geometry = bar.evaluate("""button => {
                    const body = button.closest("section[aria-labelledby='ask-heading']").firstElementChild
                    body.scrollTop = body.scrollHeight
                    const bottom = body.getBoundingClientRect().bottom
                    const top = button.parentElement.getBoundingClientRect().top
                    const result = [bottom, top, body.scrollTop, document.documentElement.scrollHeight - innerHeight]
                    body.scrollTop = 0
                    return result
                }""")
                assert geometry[0] <= geometry[1]+1 and geometry[2]>0 and geometry[3]<=1, geometry
            page.screenshot(path=str(out/f'{prefix}packet-{width}.png'))
            if width in (320, 390):
                expect(bar).to_have_attribute("aria-haspopup","dialog")
                bar.click()
                dismiss = frame.content_frame.get_by_role("dialog").get_by_role("button", name="Close choices", exact=True)
                dismiss.click()
                expect(bar).to_have_attribute("aria-expanded","false")
                expect(bar).to_be_in_viewport(ratio=0.99)
            if height == 390 or width == 1200:
                check_frame_constraint(page, frame)
            check_control(page)
            page.get_by_role('button', name='Text view').click()
            expect(page.get_by_test_id('approval-question')).to_have_text('Ship the archive reader?')
            expect(page.get_by_role('heading', name='Archive reader release')).to_be_visible()
            page.get_by_role('button', name='Interactive decision').click()
            assert sealed.locator('details[open]').count() == 1
            if width in (320, 390):
                expect(frame.content_frame.get_by_role("button", name=draft_label, exact=True)).to_be_visible()
        except Exception:
            for f in page.frames:
                print(f.url, f.locator('body').inner_text()[:200])
            raise
    assert not errors, errors
    for width, height in [(390,820),(1200,900),(844,390)]:
        page.set_viewport_size({'width':width, 'height':height})
        page.goto(f'https://console.test/?width={width}#long')
        row = page.get_by_test_id('approval-row-packet')
        row.wait_for()
        page.evaluate("async () => {await new Promise(requestAnimationFrame); await Promise.allSettled(document.getAnimations().filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished))}")
        viewport = row.evaluate_handle("""el => {
            for (; el; el = el.parentElement)
                if (el.scrollHeight > el.clientHeight && /auto|scroll/.test(getComputedStyle(el).overflowY)) return el
        }""").as_element()
        assert viewport
        box = viewport.bounding_box()
        print('queue viewport', width, box)
        drawer = page.get_by_test_id('approvals-drawer').bounding_box()
        gap = drawer['y'] + drawer['height'] - box['y'] - box['height']
        assert 0 <= gap <= 48, (box,drawer)
        assert page.locator('[data-rcl-collection-key]').count() < 100
        if width < 896:
            viewport.evaluate("el => el.scrollTop = el.scrollHeight / 2")
            page.wait_for_function("""() => document.querySelector('[data-testid^="approval-row-review"]')""")
            page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
            key = viewport.evaluate("""el => {
                const box = el.getBoundingClientRect()
                return [...el.querySelectorAll('[data-rcl-collection-key]')].find(row => {
                    const r = row.getBoundingClientRect()
                    return r.top >= box.top && r.top < box.bottom
                })?.dataset.rclCollectionKey
            }""")
            assert key, box
            opener = page.locator(f'[data-rcl-collection-key="{key}"]')
            opener.evaluate("el => el.scrollIntoView({block: 'center'})")
            opener.focus()
            expect(opener).to_be_in_viewport(ratio=0.99)
            before = opener.bounding_box()
            opener.press("Enter")
            page.get_by_role("button", name="View all", exact=True).click()
            page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
            expect(opener).to_be_focused()
            expect(opener).to_be_in_viewport(ratio=0.99)
            assert abs(opener.bounding_box()['y'] - before['y']) < 3, (before, opener.bounding_box())
        assert not errors, errors
    for width in (390, 1200):
        page.set_viewport_size({'width': width, 'height': 820})
        page.goto('https://console.test/')
        page.get_by_test_id('approval-row-packet').wait_for()
        check_direct_links(page)
        assert not errors, errors
        print(f'PASS {width}px direct links, retry and late response')
    # Two consequential answers have identical prefixes on a narrow phone.
    for locale, title, review_label, send_label, close_label, keep, delete in [
        ("en", "Interactive decision", "Review", "Send", "Close choices",
         "Remove the deployment and keep the backups", "Remove the deployment and delete the backups"),
        ("ar", "القرار التفاعلي", "مراجعة", "إرسال", "إغلاق الخيارات",
         "إزالة النشر والاحتفاظ بالنسخ الاحتياطية", "إزالة النشر وحذف النسخ الاحتياطية"),
        ("ja", "対話型の決定画面", "確認", "送信", "選択肢を閉じる",
         "デプロイを削除してバックアップを保持する", "デプロイを削除してバックアップも削除する"),
    ]:
        page = browser.new_page(locale=locale, color_scheme="dark")
        page.route("**/*", route)
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.set_default_timeout(6500)
        choices = [dict(key="yes",label=keep), dict(key="no",label=delete)]
        page.add_init_script("if (location.hostname === 'hub.test') localStorage.setItem('vrooli.locale', 'en')")
        page.add_init_script("window.longChoices = " + json.dumps(choices))
        page.set_viewport_size(dict(width=320, height=740))
        page.goto("https://console.test/")
        page.get_by_test_id("approval-row-packet").click()
        hub = page.frame_locator(f'iframe[title="{title}"]')
        hub.frame_locator('iframe[sandbox="allow-scripts"]').get_by_role("button", name="Draft Hold").click()
        expect(hub.locator("html")).to_have_attribute("lang", locale)
        assert hub.locator("html").evaluate("() => localStorage.getItem('vrooli.locale')") == "en"
        expect(hub.locator("html")).to_have_attribute("dir", "rtl" if locale=="ar" else "ltr")
        review = hub.get_by_role("button", name=review_label, exact=True)
        expect(review).to_be_visible()
        expect(hub.get_by_role("button", name=send_label, exact=True)).to_have_count(0)
        send = hub.get_by_role("button", name=send_label, exact=True)
        expect(review.get_by_text(send_label, exact=True)).to_be_hidden()
        page.set_viewport_size(dict(width=740, height=740))
        expect(send).to_be_visible()
        expect(send.get_by_text(review_label, exact=True)).to_be_hidden()
        page.set_viewport_size(dict(width=320, height=740))
        expect(review).to_be_visible()
        expect(review).to_be_in_viewport(ratio=0.99)
        assert review.evaluate("el => el.scrollWidth <= el.clientWidth + 1")
        page.screenshot(path=str(out/f'{prefix}answer-{locale}-320.png'))
        review.click()
        drawer = hub.get_by_role("dialog")
        for choice in choices:
            label = drawer.get_by_text(choice["label"],exact=True).first
            expect(label).to_be_visible()
            assert label.evaluate("el => el.scrollWidth <= el.clientWidth + 1")
        expect(drawer.locator('[data-option-key="no"]')).to_be_checked()
        assert not errors, errors
        drawer.get_by_role("button",name=close_label,exact=True).click()
        expect(review).to_be_visible()
        page.close()
        print("PASS long answer review",locale)
    browser.close()
