import { once } from 'node:events';
import { createServer } from 'node:http';
import { PlaywrightBlocker } from '@ghostery/adblocker-playwright';
import { applyAdBlocking } from '../../src/browser-profile/ad-blocker';
import { itWithBrowser } from './support/browser-fixture';

// Only filter loading is substituted. Ghostery owns the routing and sees
// a live page from the driver's pinned Chromium and Playwright core.
itWithBrowser(
  'applies local filters to a real driver page',
  { headless: true },
  async (browser) => {
    const requested: string[] = [];
    const server = createServer((request, response) => {
      if (request.url?.endsWith('.js')) {
        requested.push(request.url);
        response.writeHead(200, { 'Content-Type': 'application/javascript' });
        response.end('void 0');
      } else {
        response.writeHead(200, { 'Content-Type': 'text/html' });
        response.end('<title>Filter fixture</title>');
      }
    });
    server.listen(0, '127.0.0.1');
    await once(server, 'listening');
    const context = await browser.newContext();
    try {
      const address = server.address();
      if (!address || typeof address === 'string') throw new Error('Missing fixture address');
      const origin = 'http://127.0.0.1:' + address.port;
      const page = await context.newPage();
      await page.goto(origin);
      const engine = PlaywrightBlocker.parse('|' + origin + '/ad.js|$script');
      jest.spyOn(PlaywrightBlocker, 'fromPrebuiltAdsOnly').mockResolvedValue(engine);
      expect(await applyAdBlocking(context, 'ads_only')).toBe(true);
      await page.addScriptTag({ url: origin + '/page.js' });
      await expect(page.addScriptTag({ url: origin + '/ad.js' })).rejects.toThrow();
      expect(requested).toEqual(['/page.js']);
    } finally {
      jest.restoreAllMocks();
      await context.close();
      await new Promise<void>((done) => server.close(() => done()));
    }
  }
);
