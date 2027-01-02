import { createServer } from 'node:http';
import { once } from 'node:events';
import type { AddressInfo } from 'node:net';
import {
  createRecordingContextInitializer,
  generateActivationScript,
  generateDeactivationScript,
} from '../../src/recording';
import { itWithBrowser } from './support/browser-fixture';

describe('Recording on an offline-capable site', () => {
  for (const offline of [false, true]) {
    itWithBrowser(
      `delivers input with offline=${offline} and keeps it out of service worker traffic`,
      {},
      async (browser) => {
        const server = createServer((request, response) => {
          if (request.url === '/sw.js') {
            response.writeHead(200, { 'Content-Type': 'text/javascript' });
            response.end(`
            let requests = 0;
            self.oninstall = e => e.waitUntil(self.skipWaiting());
            self.onactivate = e => e.waitUntil(self.clients.claim());
            self.onfetch = e => e.respondWith(new Response(String(++requests)));
          `);
          } else {
            response.writeHead(200, { 'Content-Type': 'text/html' });
            response.end('<input aria-label="Name"><button>Continue</button>');
          }
        });
        server.listen(0, '127.0.0.1');
        await once(server, 'listening');
        const context = await browser.newContext();
        const initializer = createRecordingContextInitializer();
        try {
          const events: string[] = [];
          initializer.setEventHandler(({ actionType }) => {
            events.push(actionType);
          });
          const page = await context.newPage();
          await page.goto(`http://127.0.0.1:${(server.address() as AddressInfo).port}/`);
          await page.evaluate(async () => {
            await navigator.serviceWorker.register('/sw.js');
            await navigator.serviceWorker.ready;
          });
          await page.waitForFunction(() => !!navigator.serviceWorker.controller);
          await context.setOffline(offline);
          const workerCount = (): Promise<string> =>
            page.evaluate(async () => (await fetch('/probe')).text());
          expect(await workerCount()).toBe('1');
          await initializer.initialize(context);
          await page.evaluate(generateActivationScript('service-worker-fixture'));
          await page.getByRole('button').click();
          await page.getByRole('textbox').fill('Sample');
          await page.evaluate(generateDeactivationScript());
          await initializer.drain();
          expect(events.filter((type) => type === 'input' || type === 'click')).toEqual([
            'click',
            'input',
          ]);
          expect(initializer.getDeliveryStats()).toMatchObject({
            eventsProcessed: events.length,
            eventsDroppedNoHandler: 0,
            eventsWithErrors: 0,
          });
          await initializer.dispose();
          expect(await workerCount()).toBe('2');
        } finally {
          await context.close();
          server.closeAllConnections();
          server.close();
        }
      },
      15000
    );
  }
});
