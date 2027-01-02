import { captureElementContext } from '../../src/telemetry/element-context';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser(
  'keeps target geometry and workflow evidence without copying editable values or private regions',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    await page.setContent(`
    <input type="password" value="SENTINEL" placeholder="SENTINEL" aria-label="SENTINEL" name="SENTINEL">
    <textarea>SENTINEL</textarea>
    <div contenteditable><span id="child">SENTINEL</span></div>
    <section data-private><button title="SENTINEL">SENTINEL</button></section>
    <label>Draft <textarea id="draft">SENTINEL</textarea></label>
    <a href="/return?code=SENTINEL">Continue</a>
    <div role="textbox">SENTINEL</div>
    <div data-experience-surface="check" data-experience-state="ready">Ready</div>
  `);
    for (const selector of [
      'input',
      'textarea:first-of-type >> nth=0',
      '[contenteditable]',
      '#child',
      'button',
      'label',
      'a',
      '[role=textbox]',
    ]) {
      const result = await captureElementContext(page, selector);
      expect(result.matchCount).toEqual(1);
      expect(result.boundingBox?.width).toBeGreaterThan(0);
      expect(JSON.stringify(result)).not.toContain('SENTINEL');
    }
    const ready = await captureElementContext(page, '[data-experience-surface]');
    expect(ready.elementMeta?.innerText).toBe('Ready');
    expect(ready.elementMeta?.attributes).toMatchObject({
      'data-experience-surface': 'check',
      'data-experience-state': 'ready',
    });
    const link = await captureElementContext(page, 'a');
    expect(link.elementMeta?.role).toBe('link');
    expect(link.elementMeta?.innerText).toBe('Continue');
    expect(await page.locator('input').inputValue()).toBe('SENTINEL');
  }
);

itWithBrowser(
  'uses the main viewport for frame targets and never guesses among matches',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    await page.setContent(`
    <button>First</button><button>Second</button>
    <iframe style="position:absolute;left:212px;top:107px" srcdoc="<button>Next</button>"></iframe>
  `);
    const frame = page.frames()[1]!;
    const locator = frame.locator('button');
    const expected = await locator.boundingBox();
    const result = await captureElementContext(frame, 'button');
    expect(result.boundingBox).toMatchObject(expected!);
    const ambiguous = await captureElementContext(page, 'button');
    expect(ambiguous.matchCount).toBe(2);
    expect(ambiguous.boundingBox).toBeUndefined();
    expect(ambiguous.elementMeta).toBeUndefined();
    expect((await captureElementContext(page, '#gone')).matchCount).toBe(0);
  }
);
