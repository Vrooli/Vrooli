import * as http from 'http';
import { readBrowserDocumentObservation } from '../../src/routes/record-mode/recording-navigation';
import { ownBrowser } from './support/browser-fixture';

describe('navigation-state browser document observation', () => {
  const browserOwner = ownBrowser({ headless: true });
  let server: http.Server;
  let origin: string;

  beforeAll(async () => {
    server = http.createServer((_req, res) => {
      res.writeHead(200, { 'content-type': 'text/html' });
      res.end('<!doctype html><title>Local fixture</title><p>document observation</p>');
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    const address = server.address();
    if (!address || typeof address === 'string') throw new Error('local fixture did not bind');
    origin = `http://127.0.0.1:${address.port}`;
  });

  afterAll(async () => {
    await new Promise<void>((resolve, reject) =>
      server.close((error) => (error ? reject(error) : resolve()))
    );
  });

  it('keeps identity across same-document history and changes on reload at the same URL', async () => {
    const { browser } = browserOwner;
    if (!browser) throw new Error('browser fixture was not started');
    const page = await browser.newPage();
    try {
      await page.goto(`${origin}/fixture`, { waitUntil: 'load' });
      const first = await readBrowserDocumentObservation(page);
      expect(first.document_id_status).toBe('observed');
      expect(first.frame_id).not.toBe('');
      expect(first.document_id).not.toBe('');
      expect(first.origin).toBe(origin);

      await page.evaluate(() => history.pushState({}, '', '/fixture#same-document'));
      const sameDocument = await readBrowserDocumentObservation(page);
      expect(sameDocument.document_id).toBe(first.document_id);
      expect(sameDocument.origin).toBe(first.origin);

      await page.reload({ waitUntil: 'load' });
      const reloaded = await readBrowserDocumentObservation(page);
      expect(reloaded.document_id_status).toBe('observed');
      expect(reloaded.document_id).not.toBe(first.document_id);
      expect(reloaded.origin).toBe(first.origin);
    } finally {
      await page.close();
    }
  }, 30000);
});
