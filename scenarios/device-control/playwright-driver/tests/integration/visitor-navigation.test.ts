import { chromium } from 'playwright-core';
import { probeFragments } from '../../src/capture/visitor-navigation';

const address = 'https://example.invalid/en/download?lang=en';
describe.each([390, 1440])('visitor section checks at %dpx', (width) => {
  it('preserves the path and query, requires a visible destination and detects prevented navigation', async () => {
    const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_BIN });
    try {
      for (const [base, extra, want] of [
        ['/', '', 'fail'],
        ['/en/download', '', 'fail'],
        [address, '', 'pass'],
        [address, 'onclick="event.preventDefault()"', 'fail'],
      ] as const) {
        const context = await browser.newContext({ hasTouch: width < 600 });
        try {
          let requests = 0;
          await context.route('**/*', (route) => {
            requests++;
            return route.fulfill({
              contentType: 'text/html',
              body: `<base href="${base}"><a ${extra} href="#files">My files</a><p style="height:200vh">Scroll</p><h2 id="files">Your download</h2>`,
            });
          });
          const result = await probeFragments(context, address, width, 844);
          expect(result.map((action) => action.status)).toEqual([want]);
          expect(requests).toBe(1);
        } finally {
          await context.close();
        }
      }
    } finally {
      await browser.close();
    }
  }, 30000);
});

it('distinguishes repeated section controls and holds an offscreen tap for review', async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_BIN });
  try {
    const context = await browser.newContext({ hasTouch: true });
    await context.route('**/*', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `
 <a href="#files" style="position:absolute;left:-500px">Skip to files</a>
 <a href="#files">Download</a><h2 id="files">Files</h2>`,
      })
    );
    const results = await probeFragments(context, address, 390, 844);
    expect(results.map((r) => r.status)).toEqual(['unknown', 'pass']);
    expect(results[1]?.sha256).not.toBe(results[0]?.sha256);
  } finally {
    await browser.close();
  }
});
