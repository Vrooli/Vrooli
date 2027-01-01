#!/usr/bin/env python3
"""Verify the Atlas direction starter. --exercise retains one independent fork per width."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
from uuid import uuid4

from playwright.sync_api import expect, sync_playwright


def default_url():
    port = subprocess.check_output(
        ['vrooli', 'scenario', 'port', 'tech-tree-designer', 'ui'], text=True
    ).strip()
    return f'http://localhost:{int(port)}/'


def fork(width):
    """Pin the original example. Later edits to Learning systems cannot affect this run."""
    response = subprocess.check_output([
        'tech-tree-designer', 'world', 'create', f'Lab handoff rehearsal · {width} px',
        '--description', 'A browser exercise with illustrative returned evidence and local review.',
        '--from', 'learning', '--source-revision', '1', '--request-id', str(uuid4()), '--json'
    ], text=True)
    world = json.loads(response)['world']
    assert world['source_world_id'] == 'learning' and world['source_revision'] == 1, world
    return world['id']


class Journey:
    def __init__(self, browser, width, url, output):
        self.width, self.url, self.output = width, url, output
        self.page = browser.new_page(
            viewport={'width': width, 'height': 735 if width < 700 else 900},
            has_touch=width < 700,
            reduced_motion='reduce' if width in (1440, 320) else 'no-preference'
        )
        self.errors = []
        self.page.set_default_timeout(12000)
        self.page.on('pageerror', lambda error: self.errors.append(str(error)))
        self.dialog = self.page.locator('dialog')
        self.article = self.dialog.locator('article.ins-paper')

    def panel(self, world, route):
        self.page.goto(f'{self.url}?world={world}#plan///{route}')
        # Follow direct links in a fresh document even when only the fragment changed.
        self.page.reload()
        expect(self.dialog).to_be_visible()

    def press(self, item):
        if self.width < 700:
            item.tap()
        elif self.width == 1024:
            item.focus()
            self.page.keyboard.press('Enter')
        else:
            item.click()

    def hit(self, name, within=None):
        self.press((within or self.dialog).get_by_role('button', name=name, exact=True))

    def check(self, stage):
        self.page.evaluate('document.fonts.ready')
        overflow = self.page.evaluate("""() => [
            ...document.querySelectorAll('body,dialog,.atlas-root,.modal-inner,.ins-shell,.ins-list,'+
                '.ins-paper,.ins-form,.ins-row,.ins-check,.ins-properties,.ins-timeline,.ins-queue,.ins-commit')
        ].filter(e=>e.clientWidth && e.scrollWidth>e.clientWidth+1)
         .map(e=>[e.className,e.clientWidth,e.scrollWidth])""")
        if self.output:
            self.page.screenshot(path=self.output/f'{self.width}-{stage}.png')
        assert not self.errors, (stage, self.errors)
        assert not overflow, (stage, overflow)
        print(self.width, stage, flush=True)

    def direction(self):
        self.panel('atlas', 'knowledge/atlas-purpose')
        expect(self.article.locator('.ins-note')).to_contain_text('Compass')
        expect(self.article.locator('.ins-original')).to_contain_text('original chat')
        source = self.article.get_by_role('link', name='Web Studio · Commissioning decision').first
        assert source.get_attribute('href').endswith('research.html#readiness')
        self.check('direction')
        self.hit('Investigate')
        expect(self.article.locator('.ins-check')).to_have_count(3)
        expect(self.article.locator('.ins-check').last).to_contain_text('Change a premise in a fork')
        self.check('investigation')

    def decision(self, world):
        self.panel(world, 'capture')
        page = self.page
        thought = 'Maybe Lease Broker could serve two labs. Can each group keep its own session?'
        page.set_input_files('input[type="file"]', {
            'name': 'Observation.md', 'mimeType': 'text/markdown', 'buffer': thought.encode()
        })
        expect(page.locator('.ins-capture')).to_have_value(thought)
        self.check('capture')
        self.hit('Save thought')
        expect(self.article.locator('.ins-original')).to_contain_text(thought)
        self.hit('Add structure')
        self.hit('Suggest structure')
        self.press(page.locator('form button').filter(has_text='Lease Broker').first)
        page.get_by_role('textbox', name='Hypothesis').fill('Pool the lab seats.')
        page.get_by_role('combobox', name='Strategic importance').select_option('4')
        self.check('structure')
        self.hit('Save structure')
        self.hit('Decide')
        page.fill('[name=choice]', 'Share the seats.')
        page.fill('[name=reason]', 'Keep one record per reservation.')
        self.hit('Record decision')
        self.hit('Add evidence')
        page.select_option('[name=stance]', label='Challenges')
        page.fill('[name=finding]', 'Dedicated seats required during exams.')
        page.fill('[name=source]', 'Exam schedule')
        self.hit('Save evidence')
        expect(self.article.locator('.ins-warning')).to_contain_text('Dedicated seats')
        self.check('revisit')
        if self.width <= 760:
            self.press(self.article.locator('button').filter(has_text='Thoughts ·'))
        self.hit('What changed')
        expect(self.article.get_by_text('Decisions to reconsider', exact=True)).to_be_visible()
        self.check('digest')

    def export(self):
        self.hit('Export brief')
        self.hit('For an agent')
        packet = json.loads(self.page.input_value('.ins-preview'))
        assert packet['executionAuthorized'] is False and 'cost' not in packet['application']
        return packet

    def insert(self, reply):
        self.article.get_by_role('textbox', name='Agent reply', exact=True).fill(json.dumps(reply))
        self.hit('Fill from reply')

    def contribute(self, world):
        self.panel(world, 'briefs/turn-queue')
        page = self.page
        # The brief must open with the resolved provider set, even on cold navigation.
        expect(self.article.locator('.ins-brief h1')).to_have_text('Lease Broker',timeout=32000)
        self.check('plan')
        self.hit('Edit brief')
        page.fill('[name=checks]', 'Only one seat\nLate release cannot cancel a new lease')
        self.hit('Save brief')
        self.hit('Claim work')
        page.check('input[value="Agent"]')
        page.fill('[name=name]', 'Lab planner')
        page.fill('[name=reviewer]', 'Morgan')
        self.hit('Confirm claim')
        reply = self.export()['reply']
        reply.update(summary='One exclusive lease', replay='Retry a release after lease expiry.')
        reply['checks'][0].update(result='Pass', evidence='One active seat.')
        reply['checks'][1].update(result='Fail', evidence='Late release removed B.')
        self.check('export')
        self.hit('Back', self.article)
        self.hit('Return evidence')
        self.insert(dict(reply, review='Accept'))
        expect(self.article.get_by_role('status')).to_contain_text('reply template')
        self.insert(reply)
        self.hit('Save for review')
        self.hit('Review evidence')
        option = page.locator('[name=verdict] option[value=accept]')
        assert option.get_attribute('disabled') is not None
        page.fill('[name=note]', 'Retry with two distinct lease IDs.')
        self.check('review')
        self.hit('Record decision')
        revised = self.export()
        assert reply['ticket'] not in json.dumps(revised)
        self.hit('Back', self.article)
        self.hit('Return evidence')
        self.insert(reply)
        expect(self.article.get_by_role('status')).to_contain_text('old brief')
        reply['ticket'] = revised['reply']['ticket']
        reply['checks'][1].update(result='Pass', evidence='The second lease remains intact.')
        self.insert(reply)
        self.hit('Save for review')
        self.hit('Review evidence')
        page.select_option('[name=verdict]', 'accept')
        page.fill('[name=note]', 'Replayed both scenarios.')
        self.hit('Record decision')
        expect(self.article.locator('[data-state=Accepted]')).to_be_visible()
        self.check('accepted')
        self.press(self.article.locator('button').filter(has_text='Next · Turn Queue'))
        next_brief = json.dumps(self.export())
        assert 'The second lease remains intact.' in next_brief
        assert reply['ticket'] not in next_brief
        self.hit('Back', self.article)
        page.reload()
        expect(self.article.locator('[data-state="Ready to claim"]')).to_be_visible()
        self.check('reloaded')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--url', help='Atlas UI root for the server used by the local CLI')
    parser.add_argument('--width', action='append', type=int, help='Repeat to cover more widths')
    parser.add_argument('--exercise', action='store_true', help='Save decisions and review work in new forks')
    parser.add_argument('--screenshots', type=Path, help='Optional directory for browser evidence')
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(exist_ok=True, parents=True)
    url = args.url or default_url()
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.getenv('CHROME') or shutil.which('google-chrome'))
        try:
            for width in args.width or [1440, 1024, 390, 320]:
                run = Journey(browser, width, url, args.screenshots)
                try:
                    run.direction()
                    if args.exercise:
                        world = fork(width)
                        print(f'Fork retained at {url}?world={world}', flush=True)
                        run.decision(world)
                        run.contribute(world)
                finally:
                    run.page.close()
        finally:
            browser.close()


if __name__ == '__main__':
    main()
