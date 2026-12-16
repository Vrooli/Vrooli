import { createServer } from 'node:http';
import { monitorTransfers } from '../../src/session/transfer-meter';
import { ownBrowser } from './support/browser-fixture';

describe('session HTTP transfers', () => {
  const owner = ownBrowser({ headless: true });

  it('counts redirect headers and subresources across tabs and starts fresh per context', async () => {
    const { browser } = owner;
    if (!browser) throw new Error('browser fixture was not started');
    const server = createServer((req, res) => {
      res.setHeader('cache-control', 'no-store');
      if (req.url === '/cached') {
        res.setHeader('cache-control', 'max-age=600');
        res.end('cached');
      } else if (req.url === '/') {
        res.writeHead(302, { location: '/page', 'x-padding': 'a'.repeat(12000) });
        res.end();
      } else if (req.url === '/style') {
        res.writeHead(200, { 'content-type': 'text/css' });
        res.end('/*' + 'b'.repeat(32000) + '*/');
      } else {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end('<link rel="stylesheet" href="/style">');
      }
    });
    const context = await browser.newContext();
    try {
      await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
      const address = server.address();
      if (!address || typeof address === 'string') throw new Error('fixture did not bind');
      const read = monitorTransfers(context);
      let previous = 0;
      for (let tab = 0; tab < 2; tab++) {
        const page = await context.newPage();
        await page.goto(`http://127.0.0.1:${address.port}/`);
        await page.evaluate(async () => {
          for (let i = 0; i < 2; i++) await (await fetch('/cached')).text();
        });
        const totals = await read();
        expect(totals.transfer_errors).toBe(0);
        expect(totals.transfer_bytes - previous).toBeGreaterThan(44000);
        previous = totals.transfer_bytes;
      }
      const fresh = await browser.newContext();
      try {
        expect((await monitorTransfers(fresh)()).transfer_bytes).toBe(0);
      } finally {
        await fresh.close();
      }
    } finally {
      await context.close();
      server.close();
    }
  });
});
