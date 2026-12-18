import * as http from 'http';
import { executeProtectedFillOrClear, ProtectedFillError } from '../../src/credential-use';
import { readBrowserDocumentBinding } from '../../src/routes/record-mode/recording-navigation';
import { ownBrowser } from './support/browser-fixture';

function fixtureServer(): http.Server {
  return http.createServer((_req, res) => {
    res.writeHead(200, { 'content-type': 'text/html' });
    res.end(`<!doctype html><form>
      <input id="username" autocomplete="username">
      <input id="password" type="password" autocomplete="current-password">
    </form>`);
  });
}

describe('driver-owned protected fill/clear', () => {
  const browserOwner = ownBrowser({ headless: true });
  let server: http.Server;
  let otherServer: http.Server;
  let origin: string;
  let otherOrigin: string;

  beforeAll(async () => {
    server = fixtureServer();
    otherServer = fixtureServer();
    await Promise.all([
      new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve)),
      new Promise<void>((resolve) => otherServer.listen(0, '127.0.0.1', resolve)),
    ]);
    const address = server.address();
    const otherAddress = otherServer.address();
    if (
      !address ||
      typeof address === 'string' ||
      !otherAddress ||
      typeof otherAddress === 'string'
    )
      throw new Error('protected-fill fixture did not bind');
    origin = `http://127.0.0.1:${address.port}`;
    otherOrigin = `http://127.0.0.1:${otherAddress.port}`;
  });

  afterAll(async () => {
    await Promise.all([
      new Promise<void>((resolve, reject) =>
        server.close((error) => (error ? reject(error) : resolve()))
      ),
      new Promise<void>((resolve, reject) =>
        otherServer.close((error) => (error ? reject(error) : resolve()))
      ),
    ]);
  });

  it('fills and clears bounded synthetic values in the observed top-level document', async () => {
    const { browser } = browserOwner;
    if (!browser) throw new Error('browser fixture was not started');
    const page = await browser.newPage();
    try {
      await page.goto(`${origin}/login`, { waitUntil: 'load' });
      const binding = await readBrowserDocumentBinding(page);
      if (!binding) throw new Error('missing browser binding');
      const filled = await executeProtectedFillOrClear(page, {
        mode: 'fill',
        expected: binding,
        fields: [
          { name: 'username', selector: '#username', value: 'synthetic-user' },
          { name: 'password', selector: '#password', value: 'synthetic-secret' },
        ],
      });
      expect(filled).toMatchObject({
        status: 'ok',
        operation_class: 'protected_fill',
        affected_count: 2,
      });
      expect(filled).not.toHaveProperty('values');
      expect(await page.inputValue('#username')).toBe('synthetic-user');
      expect(await page.inputValue('#password')).toBe('synthetic-secret');

      const cleared = await executeProtectedFillOrClear(page, {
        mode: 'clear',
        expected: binding,
        fields: [
          { name: 'username', selector: '#username' },
          { name: 'password', selector: '#password' },
        ],
      });
      expect(cleared).toMatchObject({
        status: 'ok',
        operation_class: 'protected_clear',
        affected_count: 2,
      });
      expect(await page.inputValue('#username')).toBe('');
      expect(await page.inputValue('#password')).toBe('');
    } finally {
      await page.close();
    }
  }, 30000);

  it('refuses a binding after reload and when the observed origin differs', async () => {
    const { browser } = browserOwner;
    if (!browser) throw new Error('browser fixture was not started');
    const page = await browser.newPage();
    try {
      await page.goto(`${origin}/login`, { waitUntil: 'load' });
      const binding = await readBrowserDocumentBinding(page);
      if (!binding) throw new Error('missing browser binding');
      await page.reload({ waitUntil: 'load' });
      await expect(
        executeProtectedFillOrClear(page, {
          mode: 'fill',
          expected: binding,
          fields: [{ name: 'username', selector: '#username', value: 'stale' }],
        })
      ).rejects.toMatchObject({ code: 'STALE_DOCUMENT' });

      await page.goto(`${otherOrigin}/login`, { waitUntil: 'load' });
      const otherBinding = await readBrowserDocumentBinding(page);
      if (!otherBinding) throw new Error('missing other-origin browser binding');
      await expect(
        executeProtectedFillOrClear(page, {
          mode: 'clear',
          expected: binding,
          fields: [{ name: 'username', selector: '#username' }],
        })
      ).rejects.toBeInstanceOf(ProtectedFillError);
      await expect(
        executeProtectedFillOrClear(page, {
          mode: 'clear',
          expected: { document_id: otherBinding.document_id, origin },
          fields: [{ name: 'username', selector: '#username' }],
        })
      ).rejects.toMatchObject({ code: 'ORIGIN_MISMATCH' });
    } finally {
      await page.close();
    }
  }, 30000);

  it('pre-qualifies every target: a missing or aliased second target changes nothing', async () => {
    const { browser } = browserOwner;
    if (!browser) throw new Error('browser fixture was not started');
    const page = await browser.newPage();
    try {
      await page.goto(`${origin}/independent-partial`, { waitUntil: 'load' });
      const binding = await readBrowserDocumentBinding(page);
      if (!binding) throw new Error('missing browser binding');
      await expect(
        executeProtectedFillOrClear(page, {
          mode: 'fill',
          expected: binding,
          fields: [
            { name: 'username', selector: '#username', value: 'must-not-land' },
            { name: 'missing', selector: '#does-not-exist', value: 'also-must-not-land' },
          ],
        })
      ).rejects.toMatchObject({ code: 'EXECUTION_FAILED' });
      expect(await page.inputValue('#username')).toBe('');

      await expect(
        executeProtectedFillOrClear(page, {
          mode: 'clear',
          expected: binding,
          fields: [
            { name: 'first', selector: '#username' },
            { name: 'alias', selector: 'input#username' },
          ],
        })
      ).rejects.toMatchObject({ code: 'EXECUTION_FAILED' });
      expect(await page.inputValue('#username')).toBe('');
    } finally {
      await page.close();
    }
  }, 30000);
});
