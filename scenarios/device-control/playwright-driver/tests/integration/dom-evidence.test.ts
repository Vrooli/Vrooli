import { captureDOMSnapshot } from '../../src/telemetry/dom';
import { createTestConfig } from '../helpers';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser(
  'captures public structure without private values, page mutation or unbounded text',
  { headless: true },
  async (browser) => {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html>
      <title>Profile</title>
      <style>.concealed { display:none }</style>
      <div class="concealed"><span>fixture-secret</span></div>
      <section data-sensitive><h1 id="fixture-secret">Private</h1></section>
      <div contenteditable><b>fixture-secret</b></div>
      <div role="textbox">fixture-secret</div>
      <select><option selected>fixture-secret</option></select>
      <input type="password" value="fixture-secret">
      <textarea>fixture-secret</textarea>
      <iframe srcdoc="<b>fixture-secret</b>"></iframe>
      <section data-redact="true">fixture-secret</section>
      <p>password=fixture-secret</p>
      <p>https://example.test/item?code=fixture-secret</p>
      <div aria-hidden="true">fixture-secret</div>
      <script>const opaque = "fixture-secret";</script>
      <p data-experience-state="ready">Ready &lt;now&gt; &amp; later</p>
      <button id="action" class="primary" onclick="console.log(opaque)">Go</button>
      <input type="hidden" name="code" value="fixture-secret">
      <img alt="fixture-secret">
      <div data-testid="last">End</div>`);
    const config = createTestConfig();
    const before = await page.content();
    const snapshot = await captureDOMSnapshot(page, config);
    expect(snapshot?.truncated).toBe(false);
    expect(snapshot?.html).toContain(
      '<p data-experience-state="ready">Ready &lt;now&gt; &amp; later</p>'
    );
    expect(snapshot?.html).toContain('<button id="action" class="primary">Go</button>');
    expect(snapshot?.html).toContain('<div data-testid="last">End</div>');
    expect(snapshot?.html).not.toContain('fixture-secret');
    expect(snapshot?.preview).not.toContain('fixture-secret');
    expect(await page.content()).toBe(before);
    await page.locator('body').evaluate((body) => body.prepend('🙂'.repeat(20_000)));
    config.telemetry.dom.maxSizeBytes = 1024;
    const clipped = await captureDOMSnapshot(page, config);
    expect(clipped?.truncated).toBe(true);
    expect(clipped?.html).toContain('🙂');
    expect(clipped?.html).not.toContain('�');
    expect(Buffer.byteLength(clipped?.html ?? '')).toBeLessThanOrEqual(1024);
  }
);
