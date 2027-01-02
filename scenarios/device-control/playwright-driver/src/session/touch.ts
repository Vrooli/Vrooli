import { setTimeout as pause } from 'node:timers/promises';
import type { Page } from 'playwright-core';
import { assertPhoneTouch } from './phone-emulation';
import { assertInputAllowed, type InputTurn } from './guarded-input';

type Point = { x: number; y: number };
type TouchKind = 'tap' | 'long-press' | 'double-tap' | 'swipe';
type TouchOptions = InputTurn & { end?: Point; steps?: number; durationMs?: number };

/** A single contact belongs to one turn. Cancellation must not commit a tap. */
export async function performTouch(
  page: Page,
  kind: TouchKind,
  start: Point,
  options: TouchOptions = {}
): Promise<void> {
  const { end, signal, steps = 8, durationMs = kind === 'long-press' ? 650 : 0 } = options;
  const viewport = page.viewportSize();
  const valid = (p: Point): boolean =>
    Number.isFinite(p.x) &&
    Number.isFinite(p.y) &&
    p.x >= 0 &&
    p.y >= 0 &&
    (!viewport || (p.x < viewport.width && p.y < viewport.height));
  if (!valid(start) || (kind === 'swipe' && (!end || !valid(end)))) {
    throw new Error('Touch is outside the viewport');
  }
  if (!Number.isInteger(steps) || steps < 1 || !Number.isFinite(durationMs) || durationMs < 0) {
    throw new Error('Invalid touch timing');
  }
  assertInputAllowed(options);
  const cdp = await page.context().newCDPSession(page);
  let held = false;
  try {
    await assertPhoneTouch(cdp);
    const contact = async (point: Point, type: 'touchStart' | 'touchMove'): Promise<void> => {
      assertInputAllowed(options);
      held = true;
      await cdp.send('Input.dispatchTouchEvent', { type, touchPoints: [{ ...point, id: 0 }] });
    };
    const taps = kind === 'double-tap' ? 2 : 1;
    for (let tap = 0; tap < taps; tap++) {
      if (tap) await pause(55, undefined, { signal });
      await contact(start, 'touchStart');
      if (kind === 'long-press') await pause(durationMs, undefined, { signal });
      if (kind === 'swipe' && end) {
        const began = performance.now();
        for (let i = 1; i <= steps; i++) {
          const progress = i / steps;
          const wait = durationMs * progress - (performance.now() - began);
          if (wait > 0) await pause(wait, undefined, { signal });
          await contact(
            {
              x: start.x + (end.x - start.x) * progress,
              y: start.y + (end.y - start.y) * progress,
            },
            'touchMove'
          );
        }
      }
      assertInputAllowed(options);
      await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
      held = false;
    }
  } finally {
    if (held)
      await cdp
        .send('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] })
        .catch(() => undefined);
    await cdp.detach().catch(() => undefined);
  }
}
