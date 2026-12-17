import { create } from '@bufbuild/protobuf';
import type { Browser, Page } from 'playwright-core';
import {
  ActionDefinitionSchema,
  ActionType,
  GestureParamsSchema,
  GestureType,
  SwipeDirection,
  type ActionDefinition,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import { GestureHandler } from '../../src/handlers/gesture';
import { rawBrowserEventToTimelineEntry } from '../../src/proto/recording';
import {
  generateActivationScript,
  generateDeactivationScript,
} from '../../src/recording/capture/init-script-generator';
import { createRecordingContextInitializer } from '../../src/recording/io/context-initializer';
import { logger, metrics } from '../../src/utils';
import { createTestConfig } from '../helpers';
import { itWithBrowser } from './support/browser-fixture';

const origin = 'https://gesture.invalid';
const sessionId = 'touch-rehearsal';
async function fixture(
  browser: Browser,
  mobile = false
): Promise<{ actions: ActionDefinition[]; page: Page }> {
  const context = await browser.newContext({
    hasTouch: mobile,
    isMobile: mobile,
    viewport: { width: mobile ? 390 : 1100, height: 800 },
  });
  const actions: ActionDefinition[] = [];
  const page = await context.newPage();
  const recorder = createRecordingContextInitializer();
  recorder.setEventHandler((raw) => {
    const entry = rawBrowserEventToTimelineEntry(raw, {
      sessionId,
      sequenceNum: actions.length + 1,
    });
    if (!entry.action) throw new Error('missing recorded action');
    actions.push(entry.action);
  });
  await recorder.initialize(context);
  await page.route(origin + '/', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `<meta name="viewport" content="width=device-width,initial-scale=1">
      <style>button,div {display:block; width:260px; height:90px; margin:20px; touch-action:none}
      #target {height:240px; border:3px solid; box-sizing:border-box}</style>
      <button id="tap">Click</button>
      <div id="source" draggable="true">Drag</div>
      <div id="target">Drop</div>
      <script>
        window.events = [];
        for (const name of ['touchstart','touchend','click','dblclick','dragstart','drop']) {
          document.addEventListener(name, event => events.push({ name, trusted:event.isTrusted, x:event.clientX, y:event.clientY }));
        }
        document.querySelector('#target').ondragover = e => e.preventDefault();
      </script>`,
    })
  );
  await page.goto(origin);
  await page.evaluate(generateActivationScript(sessionId));
  return { page, actions };
}

function replay(
  page: Page,
  action: ActionDefinition,
  abort?: AbortController
): ReturnType<GestureHandler['execute']> {
  return new GestureHandler().execute(
    { index: 0, nodeId: 'recorded', action },
    {
      page,
      browserContext: page.context(),
      config: createTestConfig(),
      logger,
      metrics,
      sessionId,
      workspace: abort && { allowed: (): boolean => !abort.signal.aborted, signal: abort.signal },
    }
  );
}

itWithBrowser(
  'one completed native drop produces one replayable drag at the recorded offset',
  { headless: true },
  async (browser) => {
    const { actions, page } = await fixture(browser);
    const source = page.locator('#source');
    await source.dragTo(page.locator('#target'), { targetPosition: { x: 90, y: 70 }, steps: 12 });
    await page.evaluate(generateDeactivationScript());
    const drops = (): Promise<{ trusted: boolean; x: number; y: number }[]> =>
      page.evaluate('events.filter(e => e.name === "drop")');
    const recorded = await drops();
    expect(recorded).toHaveLength(1);
    expect(actions.map((action) => action.params.case)).toEqual(['dragDrop']);
    expect(actions[0]?.params.value).toMatchObject({
      sourceSelector: '#source',
      targetSelector: '#target',
    });
    const action = actions[0];
    if (!action) throw new Error('No recorded action');
    expect((await replay(page, action)).error).toBeUndefined();
    const played = await drops();
    expect(played).toEqual([recorded[0], recorded[0]]);
    expect(played[1]?.trusted).toBe(true);
    await page.context().close();
  }
);

itWithBrowser(
  'a cancelled drag is not an action and double-clicks preserve the two native observations',
  { headless: true },
  async (browser) => {
    const { actions, page } = await fixture(browser);
    await page.locator('#source').hover();
    await page.mouse.down();
    await page.mouse.move(300, 200, { steps: 5 });
    await page.keyboard.press('Escape');
    await page.mouse.up();
    await page.locator('#tap').dblclick();
    await page.evaluate(generateDeactivationScript());
    expect(await page.evaluate('events.map(e => e.name)')).toEqual([
      'dragstart',
      'click',
      'click',
      'dblclick',
    ]);
    expect(
      actions.map((action) =>
        action.params.case === 'click' ? action.params.value.clickCount : action.params.case
      )
    ).toEqual([1, 2]);
    await page.context().close();
  }
);

itWithBrowser(
  'one tap stays one click and a swipe round-trips as trusted touch input',
  { headless: true },
  async (browser) => {
    const { actions, page } = await fixture(browser, true);
    await page.locator('#tap').tap();
    const cdp = await page.context().newCDPSession(page);
    const touch = (x: number): { x: number; y: number; id: number }[] => [{ x, y: 322, id: 2 }];
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: touch(80) });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: touch(220) });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    await cdp.detach();
    await page.evaluate(generateDeactivationScript());
    expect(actions.map((action) => action.params.case)).toEqual(['click', 'gesture']);
    expect(actions[1]?.params.value).toMatchObject({
      selector: '#target',
      direction: SwipeDirection.RIGHT,
      distance: 140,
      gestureType: GestureType.SWIPE,
    });
    const action = actions[1];
    if (!action) throw new Error('No recorded action');
    expect((await replay(page, action)).error).toBeUndefined();
    expect(
      await page.evaluate('events.filter(e => e.name === "touchend" && e.trusted).length')
    ).toBe(3);
    expect(await page.evaluate('events.filter(e => e.name === "click").length')).toBe(1);
    await page.context().close();
  }
);

itWithBrowser(
  'records a held touch once and preserves the following mouse click and tap',
  { headless: true },
  async (browser) => {
    const { page, actions } = await fixture(browser, true);
    const press = create(ActionDefinitionSchema, {
      type: ActionType.GESTURE,
      params: {
        case: 'gesture',
        value: create(GestureParamsSchema, { selector: '#tap', gestureType: GestureType.LONG_PRESS, durationMs: 600 }),
      },
    });
    expect((await replay(page, press)).success).toBe(true);
    await page.locator('#tap').click();
    await page.locator('#tap').tap();
    await page.evaluate(generateDeactivationScript());
    // The browser generates its own trusted click after the press. Replaying
    // the gesture produces that click again without a second instruction.
    expect(await page.evaluate('events.filter(e => e.name === "click" && e.trusted).length')).toBe(3);
    expect(actions.map(action => action.params.case)).toEqual(['gesture', 'click', 'click']);
    expect(actions[0]?.params.value).toMatchObject({ selector: '#tap', gestureType: GestureType.LONG_PRESS });
    await page.context().close();
  }
);

itWithBrowser(
  'takeover interrupts a held touch and leaves the next gesture usable',
  { headless: true },
  async (browser) => {
    const { page } = await fixture(browser, true);
    await page.evaluate(generateDeactivationScript());
    const abort = new AbortController();
    const action = (gestureType: GestureType): ActionDefinition =>
      create(ActionDefinitionSchema, {
        type: ActionType.GESTURE,
        params: {
          case: 'gesture',
          value: create(GestureParamsSchema, { selector: '#tap', gestureType, durationMs: 7000 }),
        },
      });
    await page.evaluate('document.addEventListener("touchcancel", () => window.cancelled = true)');
    const turn = replay(page, action(GestureType.LONG_PRESS), abort);
    await page.waitForFunction('events.some(e => e.name === "touchstart")', undefined, {
      timeout: 1500,
    });
    const at = Date.now();
    abort.abort();
    expect((await turn).success).toBe(false);
    await page.waitForFunction('window.cancelled', undefined, { timeout: 750 });
    expect(Date.now() - at).toBeLessThan(1200);
    expect((await replay(page, action(GestureType.DOUBLE_TAP))).success).toBe(true);
    expect(
      await page.evaluate('events.filter(e => e.name === "touchend" && e.trusted).length')
    ).toBe(2);
    await page.context().close();
  }
);
