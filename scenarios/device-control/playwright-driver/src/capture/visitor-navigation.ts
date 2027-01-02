import { createHash } from 'node:crypto';
import type { BrowserContext } from 'playwright-core';
import { waitForPaintReadinessInPage } from './paint';

export type VisitorNavigation = {
  schema: 'visitor-navigation.v1';
  status: number;
  matches: boolean;
  redirected: boolean;
  settled: boolean;
  canonicals: number;
  structured: number;
  actions: Array<{ sha256: string; status: 'pass' | 'fail' | 'unknown'; reason: string }>;
};

// Exercise only simple page-fragment controls. No free-form selectors, typed
// values or arbitrary commands cross the public-capture boundary. A separate
// page preserves the original links, which redaction rewrites in the snapshot.
export async function probeFragments(
  context: BrowserContext,
  url: string,
  width: number,
  height: number
) {
  const page = await context.newPage();
  const results: VisitorNavigation['actions'] = [];
  try {
    await page.setViewportSize({ width, height });
    const response = await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 10000 });
    if (response?.status() !== 200 || response.request().redirectedFrom()) return results;
    const paint = await page.evaluate(waitForPaintReadinessInPage, {
      timeoutMs: 3000,
      quietMs: 300,
    });
    if (!paint.content || !paint.settled || page.url() !== url) return results;
    // Even a page with a delegated click handler cannot send a form or open a
    // remote document through the capture's request route during this probe.
    // Intercept a mistaken cross-document navigation without replacing the
    // page, so the remaining controls can be tested against the same source.
    let leftDocument = false;
    await context.route('**/*', (route) => {
      if (route.request().isNavigationRequest()) {
        leftDocument = true;
        return route.fulfill({ status: 204 });
      }
      return route.abort('blockedbyclient');
    });
    const anchors = page.locator('a[href^="#"]:not([download]):not([target]):not([ping])');
    const count = Math.min(32, await anchors.count());
    const seen = new Map<string, number>();
    const deadline = Date.now() + 6000;
    for (let i = 0; i < count && results.length < 8 && Date.now() < deadline; i++) {
      const link = anchors.nth(i);
      const raw = await link.getAttribute('href', { timeout: 300 });
      if (!raw || !/^#[\w:.-]{1,100}$/.test(raw)) continue;
      const ordinal = seen.get(raw) ?? 0;
      seen.set(raw, ordinal + 1);
      if (!(await link.isVisible())) continue;
      // A duplicated destination is not proof that each individual control works.
      const key = ordinal === 0 ? raw : raw + '\n' + ordinal;
      const sha256 = createHash('sha256').update(key).digest('hex');
      const expected = new URL(raw, url).href;
      leftDocument = false;
      const differentDocument =
        (await link.evaluate((el) => (el as HTMLAnchorElement).href)) !== expected;
      let dispatched = false;
      try {
        await link.scrollIntoViewIfNeeded({ timeout: 500 });
        if (width < 600) await link.tap({ timeout: 700 });
        else await link.press('Enter', { timeout: 700 });
        dispatched = true;
        if (leftDocument || (differentDocument && page.url() !== expected)) {
          results.push({ sha256, status: 'fail', reason: 'different-document' });
          continue;
        }
        await page.waitForFunction(
          ({ expected, id }) => {
            const target = document.getElementById(id);
            if (
              location.href !== expected ||
              !target ||
              !target.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })
            )
              return false;
            const r = target.getBoundingClientRect();
            return (
              r.width > 0 &&
              r.height > 0 &&
              r.top < innerHeight &&
              r.bottom > 0 &&
              r.left < innerWidth &&
              r.right > 0
            );
          },
          { expected, id: raw.slice(1) },
          { timeout: 1000 }
        );
        if (leftDocument) throw Error('Unexpected document navigation');
        results.push({ sha256, status: 'pass', reason: 'visible-target' });
      } catch {
        // Keyboard-only skip controls can be painted offscreen on touch
        // devices. A pointer that never landed cannot prove broken navigation.
        results.push(
          dispatched
            ? { sha256, status: 'fail', reason: 'target-not-reached' }
            : { sha256, status: 'unknown', reason: 'control-unavailable' }
        );
      }
      if (page.url().split('#')[0] !== url.split('#')[0]) break;
    }
    return results;
  } finally {
    await page.close();
  }
}
