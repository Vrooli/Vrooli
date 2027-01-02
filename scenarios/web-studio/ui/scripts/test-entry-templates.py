"""Exercise the CLI's generated entries in Chromium. No live workspace needed."""
import os
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright

cli = Path(__file__).resolve().parents[2] / "cli"
title = 'Pier 6 · Print & paper <fair>'
with TemporaryDirectory() as tmp, sync_playwright() as pw:
    binary = Path(tmp) / 'web-studio'
    subprocess.run(['go', 'build', '-o', binary, '.'], cwd=cli, check=True)
    browser = pw.chromium.launch(executable_path=os.getenv('CHROMIUM'))
    page = browser.new_page()
    errors = []
    page.on('pageerror', lambda error: errors.append(str(error)))
    page.on('requestfailed', lambda request: errors.append(request.url))
    page.set_default_timeout(3000)
    for template in ['presentation', 'before-after', 'gallery', 'review-shell', 'ux-decision',
                     'option-compare', 'section-review']:
        subprocess.run([binary, 'init', title, '--template', template, '--id', template,
                        '--root', tmp, '--json'], check=True, stdout=subprocess.DEVNULL)
        for width in [1440, 390, 320]:
            page.set_viewport_size(dict(width=width, height=850))
            page.goto((Path(tmp) / template / 'index.html').as_uri())
            if template == 'review-shell':
                # A live prototype carries its own page headings; Studio supplies the title.
                expect(page.locator('.shell')).to_be_visible()
            else:
                expect(page.locator('h1')).to_have_text(title)
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
            assert not page.locator('a[href="#"]').count()
            if template == 'presentation':
                for i in range(2):
                    page.locator('.open').nth(i).click()
                    expect(page.locator('dialog')).to_be_visible()
                    expect(page.locator('dialog .art')).to_have_count(1)
                    page.keyboard.press('Escape')
                    expect(page.locator('dialog')).to_be_hidden()
            elif template == 'before-after':
                for value in ['100', '0', '50']:
                    page.click(f'[data-value="{value}"]')
                    expect(page.locator('#wipe')).to_have_value(value)
                    expect(page.locator('output')).to_have_text(value + '% proposal')
                page.locator('#wipe').press('ArrowRight')
                expect(page.locator('output')).to_have_text('51% proposal')
            elif template == 'gallery':
                page.click('[data-toggle=dark]')
                page.click('[data-toggle=compact]')
                card = page.locator('article').first
                for action in ['Check file', 'See result', 'Use fixed PDF']:
                    card.get_by_role('button', name=action).click()
                expect(card).to_contain_text('All fonts embedded')
                page.click('#reset')
                expect(card).to_contain_text('Ready to check')
                expect(page.locator('.board')).to_have_class('board')
            elif template == 'section-review':
                first = page.locator('section').first
                first.get_by_role('button', name='Change').click()
                expect(page.locator('#n-change')).to_have_text('1')
                expect(page.locator('#n-approve')).to_have_text('0')
                expect(page.locator('#n-none')).to_have_text('2')
            else:
                # review-shell, ux-decision and option-compare: load cleanly and keep their regions.
                expect(page.locator('main, .shell').first).to_be_visible()
            assert not errors, errors
    browser.close()
