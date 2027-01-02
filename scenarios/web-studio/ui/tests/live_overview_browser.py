"""Exercise near-live updates against controlled overview responses in Chromium after pnpm build."""
import os
from playwright.sync_api import sync_playwright, expect
from pathlib import Path
from urllib.parse import urlparse
with sync_playwright() as p:
    b = p.chromium.launch(executable_path=os.getenv('CHROMIUM_PATH'))
    page = b.new_page()
    errors = []
    page.on('pageerror', lambda err: errors.append(err))
    page.set_default_timeout(3000)
    works = {}
    reviews = []

    def route(r):
        path = urlparse(r.request.url).path
        file = Path(__file__).resolve().parents[1] / 'dist' / (path[1:] or 'index.html')
        if path == '/api/v1/overview':
            r.fulfill(json=dict(reviews=reviews, works=works, workOrder=list(works)))
        elif path == '/api/v1/works/a' and r.request.method == 'PATCH':
            works['a'].update(r.request.post_data_json)
            r.fulfill(json=works['a'])
        elif path == '/preview':
            r.fulfill(content_type='text/html', body='<button>Preview</button>')
        elif file.is_file():
            r.fulfill(path=file)
        else:
            r.abort()
    page.route('**/*', route)
    # Keep real host load from advancing the next poll or dismissing the preview notice.
    page.clock.install(time="2026-01-01T00:00:00Z")
    page.clock.pause_at("2026-01-01T00:01:00Z")
    page.goto('http://ws.test/#/works')
    field = page.locator('#librarySearch')
    field.fill('new')
    works['a'] = dict(id='a', title='New Work', versions=[])
    page.clock.fast_forward(10500)
    expect(page.locator('.w-title')).to_have_text('New Work')
    expect(field).to_be_focused()
    expect(field).to_have_value('new')
    works['a']['versions'] = [dict(label='v1', preview='/preview', notes='First', feedback=dict(entries=[]), findings=[], inputs={})]
    reviews.append(dict(id='a1', workId='a', versionLabel='v1', state='in_review'))
    page.evaluate("location.hash='#/reviews'")
    expect(page.locator('#reviewFocusFrame')).to_have_count(1)
    page.evaluate("window.oldFrame=document.querySelector('#reviewFocusFrame')")
    works['a']['versions'][0]['notes'] = 'Changed'
    page.clock.fast_forward(10500)
    expect(page.locator('#reviewFocus')).to_contain_text('Changed')
    assert page.evaluate("window.oldFrame===document.querySelector('#reviewFocusFrame')")
    v = works['a']['versions'][0]
    works['a']['lifecycle'] = 'draft'
    page.evaluate("location.hash='#/work/a/v1'")
    page.locator('[data-tab="feedback"][role="tab"]').click()
    draft = page.locator('#feedbackComposerInput')
    draft.fill('a draft')
    page.evaluate("window.original=document.querySelector('#previewFrame'); document.querySelector('#feedbackComposerInput').setSelectionRange(2,4)")
    works['a']['versions'].insert(0, dict(v, label='v2'))
    works['a']['lifecycle'] = 'complete'
    v['feedback']['entries'].append(dict(id='e', body='remote note'))
    page.clock.fast_forward(10500)
    expect(page.locator('#feedbackFeed')).to_contain_text('remote note')
    expect(page.locator('#vhead-status')).to_contain_text('Complete')
    expect(page.locator('.version-switch')).to_contain_text('v2')
    expect(draft).to_have_value('a draft')
    expect(draft).to_be_focused()
    assert draft.evaluate('i=>[i.selectionStart,i.selectionEnd]') == [2, 4]
    assert page.evaluate("window.original && window.original===document.querySelector('#previewFrame')")
    v['sourceHash'] = 'updated'
    page.clock.fast_forward(10500)
    expect(page.locator('.toast')).to_contain_text('new preview')
    expect(page.locator('#feedbackComposerInput')).to_have_value('a draft')
    assert page.evaluate("window.original!==document.querySelector('#previewFrame')")
    page.locator('[data-stage]').click()
    page.locator('[value=partially_delivered]').check()
    page.get_by_text('Save status').click()
    expect(page.locator('#vhead-status')).to_contain_text('Partially delivered')
    expect(page.locator('[data-handoff]')).to_have_text('Finish delivery')
    expect(page.locator('#feedbackComposerInput')).to_have_value('a draft')
    b.close()
    assert not errors, errors
