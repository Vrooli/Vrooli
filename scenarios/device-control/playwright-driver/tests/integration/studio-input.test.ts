import type { Page } from 'playwright-core';
import { handleRecordInput } from '../../src/routes/record-mode/recording-input';
import { clickWithContact } from '../../src/session/journey-input';
import type { SessionManager } from '../../src/session';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../helpers';
import { itWithBrowser } from './support/browser-fixture';

type Command = (body: object, status?: number) => Promise<Record<string, unknown>>;

function commands(page: Page): Command {
  const cfg = createTestConfig();
  const owner = {
    page,
    phase: 'ready',
    ownerExecutionId: 'test',
    leaseId: 'lease',
    createdAt: new Date(),
    instructionCount: 0,
  };
  const manager = {
    getSessionForLease: () => owner,
    updateActivity: () => {},
  } as unknown as SessionManager;
  return async (body: object, status = 200): Promise<Record<string, unknown>> => {
    const res = createMockHttpResponse();
    await handleRecordInput(
      createMockHttpRequest({
        method: 'POST',
        body: { execution_id: 'test', lease_id: 'lease', recording_hint: true, ...body },
      }),
      res,
      'one',
      manager,
      cfg
    );
    expect(res.statusCode).toBe(status);
    return res.getJSON();
  };
}

itWithBrowser(
  'Studio forwards each click ordinal once with framed, anonymous target hints',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage({ viewport: { width: 800, height: 600 } });
    await page.setContent(`<iframe id="pane" style="position:absolute;top:0;left:0;border:none" srcdoc='<button id="send" style="margin:0;position:absolute;left:0;top:0;width:160px;height:60px;">Private example</button>'></iframe>
 <script>window.seen=[];document.getElementById('pane').addEventListener('load',function(){
   this.contentDocument.addEventListener('click',event=>window.seen.push(event.isTrusted?event.detail:-1));
 });</script>`);
    const input = commands(page);
    const data = { type: 'pointer', action: 'click', x: 45, y: 25 };
    for (let n = 1; n <= 3; n++) {
      const req = { ...data, input_id: 'event' + n, click_count: n };
      const hint = await input(req);
      expect(hint).toMatchObject({
        selector: '#send',
        frame_path: ['#pane'],
        target_offset_x: -35,
        target_offset_y: -5,
        click_count: n,
      });
      expect(JSON.stringify(hint)).not.toContain('Private');
      expect(await input(req)).toEqual({ ...hint, replayed: true });
    }
    expect(await page.evaluate('window.seen')).toEqual([1, 2, 3]);
    await input({ ...data, click_count: 4 }, 400);
    await input({ ...data, click_count: 1.5 }, 400);
    await input({ ...data, action: 'up', click_count: 2 }, 400);
    await input(
      {
        type: 'touch',
        action: 'tap',
        x: 40,
        y: 20,
        expected_viewport_width: 800,
        expected_viewport_height: 600,
      },
      400
    );
    expect(await page.evaluate('window.seen')).toEqual([1, 2, 3]);
    const stale = await clickWithContact(page, () => page.mouse.click(45, 25), {
      frame_path: ['#pane'],
      selector: '#other',
    });
    expect(stale).toMatchObject({ matched: false, ordinal: 1 });
    await page.close();
  }
);

itWithBrowser(
  'Studio delivers native contact with bounded timing and no mouse fallback',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage({
      viewport: { width: 390, height: 800 },
      hasTouch: true,
      isMobile: true,
    });
    await page.setContent(`<meta name="viewport" content="width=device-width,initial-scale=1"><button id="go" style="width:300px;height:400px;touch-action:none">Go</button>
 <script>window.seen=[];for(const name of ['touchstart','touchend','click']) document.addEventListener(name,event=>window.seen.push([name,event.isTrusted,event.detail]));</script>`);
    const input = commands(page);
    const data = {
      type: 'touch',
      x: 95,
      y: 140,
      expected_viewport_width: 390,
      expected_viewport_height: 800,
    };
    const count = async (name: string): Promise<number> =>
      page.evaluate(
        (label) =>
          (window as Window & typeof globalThis & { seen: string[][] }).seen.filter(
            ([kind]) => kind === label
          ).length,
        name
      );
    await input({ ...data, action: 'swipe', x2: -12, y2: 140, duration_ms: 150 }, 400);
    await input({ ...data, action: 'long-press', duration_ms: 0 }, 400);
    await input({ ...data, action: 'long-press', duration_ms: 4001 }, 400);
    await input({ ...data, action: 'tap', click_count: 2 }, 400);
    expect(await count('touchstart')).toBe(0);
    expect(await input({ ...data, action: 'tap' })).toMatchObject({
      selector: '#go',
      click_count: 1,
    });
    expect(await count('click')).toBe(1);
    await input({ ...data, action: 'swipe', x2: 95, y2: 45, duration_ms: 110 });
    const hold = { ...data, action: 'long-press', duration_ms: 630, input_id: 'long-press-1' };
    const held = await input(hold);
    expect(held).not.toHaveProperty('click_count');
    expect(await input(hold)).toMatchObject({ ...held, replayed: true });
    expect(await count('touchstart')).toBe(3);
    expect(await count('touchend')).toBe(3);
    const before = await count('click');
    // A native hold can generate a compatibility click. We never send a second press.
    expect(before).toBeLessThanOrEqual(2);
    await input({ ...data, action: 'double-tap' });
    expect(await count('touchstart')).toBe(5);
    expect(await count('touchend')).toBe(5);
    expect(await count('click')).toBe(before + 2);
    expect(await page.evaluate('window.seen.every(event=>event[1])')).toBe(true);
    await page.close();
  }
);
