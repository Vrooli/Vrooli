import { clickWithPosition } from '../../src/session/journey-input';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser(
  'collects the trusted contact, including scroll and navigation, without changing the document',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage({ viewport: { width: 600, height: 400 } });
    await page.setContent(
      `<button style="position:absolute; top:1400px; left:190px; width:163px; height:49px">Go</button>`
    );
    await page.evaluate(() => {
      document.addEventListener('click', (event) => {
        if (event.isTrusted) document.title = [event.clientX, event.clientY].join(',');
      });
    });
    const target = page.getByRole('button');
    const original = await page.evaluate(() => document.body.innerHTML);
    let attempts = 0;
    const execute = async () => {
      attempts++;
      // A script's click has no coordinates suitable for the viewer.
      await target.dispatchEvent('click', { clientX: 1, clientY: 2, detail: 1 });
      await target.click({ position: { x: 21, y: 14 } });
    };
    const at = await clickWithPosition(page, execute);
    expect(at).toBeDefined();
    expect(await page.title()).toBe([at?.x, at?.y].join(','));
    expect(await page.evaluate(() => document.body.innerHTML)).toBe(original);
    expect(attempts).toBe(1);
    expect(await clickWithPosition(page, () => target.dispatchEvent('click'))).toBeUndefined();
    await expect(
      clickWithPosition(page, async () => {
        attempts++;
        throw new Error('failed click');
      })
    ).rejects.toThrow('failed click');
    expect(attempts).toBe(2);
    await page.setContent(
      `<a href="about:blank" style="position:absolute; left:42px;top:50px">Leave</a>`
    );
    const link = await clickWithPosition(page, () =>
      page.getByRole('link').click({ position: { x: 6, y: 5 } })
    );
    expect(link).toEqual({ x: 48, y: 55 });
  }
);

itWithBrowser(
  'an unavailable observer never skips or repeats input',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    await page.close();
    let attempts = 0;
    expect(
      await clickWithPosition(page, async () => {
        attempts++;
      })
    ).toBeUndefined();
    expect(attempts).toBe(1);
  }
);
