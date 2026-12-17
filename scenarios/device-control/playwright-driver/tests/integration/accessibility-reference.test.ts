import {
  observeAccessibilityTree,
  referenceLocator,
} from '../../src/tracing/accessibility-observation';
import { DriverPageBindings } from '../../src/session/page-bindings';
import type { SessionState } from '../../src/types/session';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser(
  'uses exact semantic targets, suppresses editing values and invalidates reloads',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    try {
      page.setDefaultTimeout(2500);
      const bindings = new DriverPageBindings();
      const session = {
        page,
        frameStack: [],
        context: page.context(),
        pageBindings: bindings,
      } as SessionState;
      bindings.attachContext(session);
      const form = `<label>Project <input value="private field contents"></label>
      <button onclick="document.title='done'">Continue</button>
      <button id="a" onclick="document.title='A'">Save</button>
      <button id="b" onclick="document.title='B'">Save</button>
      <button>Duplicate</button><button>Duplicate</button>`;
      await page.goto('data:text/html,' + encodeURIComponent(form));
      const tree = await observeAccessibilityTree(page);
      expect(tree.truncated).toBe(false);
      expect(JSON.stringify(tree)).not.toContain('private field contents');
      const targets = [...tree.agentReferenceTargets!.values()];
      const before = targets.find((item) => item.name === 'Continue')!;
      expect(before.selector).toBe('');
      const button = referenceLocator(page, before)!;
      await button.click();
      expect(await page.title()).toBe('done');
      // Legitimate rerenders can keep the same role and name. A changed
      // action or ambiguous match must never silently target the first node.
      await page
        .locator('button')
        .first()
        .evaluate((node) => (node.textContent = 'Delete'));
      expect(await button.count()).toBe(0);
      const saveB = targets.find((item) => item.selector === 'button[id="b"]')!;
      await referenceLocator(page, saveB)!.click();
      expect(await page.title()).toBe('B');
      const duplicate = targets.find((item) => item.name === 'Duplicate')!;
      await expect(referenceLocator(page, duplicate)!.click({ timeout: 500 })).rejects.toThrow(
        /strict mode/
      );
      session.accessibilityReferenceTargets = new Map();
      await page.reload();
      expect(session.accessibilityReferenceTargets).toBeUndefined();
    } finally {
      await page.close();
    }
  }
);

itWithBrowser(
  'indexes a long page without per-control browser requests',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    try {
      const markup = Array.from(
        { length: 250 },
        (_, i) => `<button data-testid="n${i}">Item ${i}</button>`
      ).join('');
      await page.goto('data:text/html,' + encodeURIComponent(markup), { timeout: 2000 });
      const locator = jest.spyOn(page, 'locator');
      const tree = await observeAccessibilityTree(page);
      expect(tree.agentReferenceTargets?.size).toBe(250);
      expect(locator).not.toHaveBeenCalled();
    } finally {
      await page.close();
    }
  }
);

itWithBrowser(
  'redacts phone-shaped text without losing the managed qualification challenge',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    try {
      const execution = 'abcd0123-1234-4567-8901-bcde01234567';
      const challenge = execution.replaceAll('-', '_');
      const markup = `<title>${challenge}</title><p>${execution}</p>`;
      await page.goto('data:text/html,' + encodeURIComponent(markup), { timeout: 2000 });
      const tree = await observeAccessibilityTree(page);
      expect(tree.root.name).toBe(challenge);
      expect(JSON.stringify(tree.root)).toContain('[REDACTED]');
      expect(JSON.stringify(tree.root)).not.toContain(execution);
    } finally {
      await page.close();
    }
  },
);
