import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { BrowserContext, Page } from 'playwright-core';
import { ownBrowser } from './support/browser-fixture';
import {
  createRecordingContextInitializer,
  RecordingPipelineManager,
  type TimelineEntry,
} from '../../src/recording';
import { RecordingSource } from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';

describe('Recording across document changes', () => {
  const browser = ownBrowser({ headless: true });
  let server: Server;
  let context: BrowserContext;
  let page: Page;
  let manager: RecordingPipelineManager;
  let origin: string;
  let entries: TimelineEntry[];
  let resume: () => void;

  beforeAll(async () => {
    server = createServer((req, res) => {
      if (req.url === '/deferred.js') {
        res.setHeader('Content-Type', 'text/javascript');
        resume = (): void => {
          res.end('');
        };
        return;
      }
      res.setHeader('Content-Type', 'text/html');
      res.end(
        `<!doctype html><title>Fixture</title>
        <a id="link" href="/b">Next</a>
        <button id="go" onclick="location.href='/b'">Continue</button>
        <button id="stay" onclick="document.title='Saved'">Save</button>` +
          (req.url === '/waiting' ? '<script defer src="/deferred.js"></script>' : '')
      );
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    origin = 'http://127.0.0.1:' + (server.address() as AddressInfo).port;
  });
  afterAll(async () => {
    server.closeAllConnections();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  });

  beforeEach(async () => {
    entries = [];
    context = await browser.browser.newContext();
    page = await context.newPage();
    await page.goto(origin + '/a');
    manager = new RecordingPipelineManager(
      () => page,
      context,
      createRecordingContextInitializer(),
      {
        sessionId: 'document-changes',
      }
    );
    await manager.startRecording({
      sessionId: 'document-changes',
      onEntry: (entry) => {
        entries.push(entry);
      },
    });
  });
  afterEach(async () => {
    try {
      resume?.();
      if (manager.isRecording()) await manager.stopRecording();
    } finally {
      await context.close();
    }
  });

  const labels = (): Array<string | undefined> =>
    entries.map((entry) => {
      const params = entry.action?.params;
      if (params?.case === 'click') return params.value.selector;
      if (params?.case === 'navigate') return new URL(params.value.url).pathname;
      return params?.case;
    });

  it.each(['#link', '#go'])(
    'keeps both clicks around %s and one observed transition',
    async (selector) => {
      await page.click('#stay');
      await page.click(selector);
      await page.waitForURL(origin + '/b');
      await page.click('#stay');
      await manager.stopRecording();
      expect(await page.title()).toBe('Saved');
      expect(labels()).toEqual(['/a', '#stay', selector, '/b', '#stay']);
      expect(entries[3].context?.source).toBe(RecordingSource.OBSERVATION);
    }
  );

  it('records each committed page, back and forward once without a polling delay', async () => {
    await page.goto(origin + '/b');
    await page.goto(origin + '/c');
    await page.goBack();
    await page.goForward();
    await page.click('#stay');
    await manager.stopRecording();
    expect(labels()).toEqual(['/a', '/b', '/c', '/b', '/c', '#stay']);
  });

  it('captures usable controls before a deferred script finishes loading', async () => {
    await page.goto(origin + '/waiting', { waitUntil: 'commit' });
    await page.click('#stay', { noWaitAfter: true, timeout: 2000 });
    expect(await page.title()).toBe('Saved');
    resume();
    await page.waitForLoadState('domcontentloaded');
    await manager.stopRecording();
    expect(labels()).toEqual(['/a', '/waiting', '#stay']);
  });
});
