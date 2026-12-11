import { chromium, type Browser, type Page } from 'rebrowser-playwright';
import { captureCollectionLayouts, captureNavigationPaths } from '../../src/tracing/collection-layout';

jest.setTimeout(30000);

describe('collection layout observation', () => {
  let browser: Browser;
  let page: Page;

  beforeAll(async () => {
    browser = await chromium.launch({ headless: true, args: ['--no-sandbox'], executablePath: process.env.BAS_TEST_CHROMIUM_PATH });
  });

  afterAll(async () => {
    await browser?.close();
  });

  beforeEach(async () => {
    page = await browser.newPage({ viewport: { width: 390, height: 844 } });
  });

  afterEach(async () => {
    await page?.close();
  });

  it('finds a trailing form outside the component while excluding continuation and footer forms', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main>
        <div data-rcl-collection-page data-rcl-library-id="react-component-library:CollectionPage" data-rcl-library-version="1.7.6">
          <form><input aria-label="Search"></form>
          <div data-rcl-collection-primary>
            <div data-rcl-collection-results><ul><li>Meal</li></ul></div>
            <div data-rcl-collection-continuation><form><button>Next</button></form></div>
          </div>
        </div>
        <form><input aria-label="Capture"></form>
        <div style="position:fixed;top:0"><form><input aria-label="Quick action"></form></div>
        <footer><form><input aria-label="Subscribe"></form></footer>
      </main>
    `)}`);
    const layouts = await captureCollectionLayouts(page);
    expect(layouts).toHaveLength(1);
    expect(layouts[0]).toEqual(expect.objectContaining({ trailingForms: 1, atScrollStart: true, componentId: 'react-component-library:CollectionPage', componentVersion: '1.7.6' }));
    expect(layouts[0].resultTop).toBeGreaterThanOrEqual(0);
  });

  it('reports the scrollable viewport and whether the page has been scrolled', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main style="height:200px;overflow:auto">
        <div data-rcl-collection-page>
          <div style="height:400px"></div>
          <div data-rcl-collection-primary><ul><li>Meal</li></ul></div>
        </div>
      </main>
    `)}`);
    const initial = (await captureCollectionLayouts(page))[0];
    expect(initial.resultTop).toBeGreaterThan(initial.viewportBottom);
    expect(initial.atScrollStart).toBe(true);
    await page.locator('main').evaluate((main) => { main.scrollTop = 100; });
    expect((await captureCollectionLayouts(page))[0].atScrollStart).toBe(false);
  });

  it('reports when an opaque surface covers the visible results', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul style="height:300px"><li>Meal</li></ul></div>
      </div></div></main>
    `)}`);
    expect((await captureCollectionLayouts(page))[0].resultsOccluded).toBe(false);
    await page.evaluate(() => {
      const cover = document.createElement('div');
      Object.assign(cover.style, { position: 'fixed', inset: '0', zIndex: '100', background: 'black' });
      document.body.append(cover);
    });
    expect((await captureCollectionLayouts(page))[0].resultsOccluded).toBe(true);
    await page.locator('body > div').evaluate((cover) => {
      cover.setAttribute('role', 'dialog');
      cover.setAttribute('aria-modal', 'true');
    });
    expect((await captureCollectionLayouts(page))[0].resultsOccluded).toBeUndefined();
  });

  it('flags substantial partial coverage but does not claim hit tests detect noninteractive overlays', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul style="height:300px"><li>Meal</li></ul></div>
      </div></div></main>
    `)}`);
    await page.evaluate(() => {
      const list = document.querySelector('ul')!.getBoundingClientRect();
      const cover = document.createElement('div');
      Object.assign(cover.style, { position: 'fixed', left: `${list.left}px`, top: `${list.top}px`, width: `${list.width / 2}px`, height: `${list.height}px`, zIndex: '100', background: 'black' });
      document.body.append(cover);
    });
    expect((await captureCollectionLayouts(page))[0].resultsOccluded).toBe(true);
    await page.locator('body > div').evaluate((cover: HTMLElement) => { cover.style.pointerEvents = 'none'; });
    expect((await captureCollectionLayouts(page))[0].resultsOccluded).toBe(false);
  });

  it('observes scroll and clipping inside the collection component', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results style="height:120px;overflow:auto">
          <ul style="height:500px"><li>Meal</li></ul>
        </div>
      </div></div></main>
    `)}`);
    const initial = (await captureCollectionLayouts(page))[0];
    expect(initial.viewportBottom - initial.viewportTop).toBe(120);
    expect(initial.atScrollStart).toBe(true);
    await page.locator('[data-rcl-collection-results]').evaluate((region) => { region.scrollTop = 50; });
    expect((await captureCollectionLayouts(page))[0].atScrollStart).toBe(false);
  });

  it('does not attribute a form after a second collection to the first', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main>
        <div data-rcl-collection-page><div data-rcl-collection-primary><ul><li>First</li></ul></div></div>
        <div data-rcl-collection-page><div data-rcl-collection-primary><ul><li>Second</li></ul></div></div>
        <form><input aria-label="Capture"></form>
      </main>
    `)}`);
    const layouts = await captureCollectionLayouts(page);
    expect(layouts.map((layout) => layout.trailingForms)).toEqual([0, 1]);
  });

  it('does not attribute nested collection results to an empty outer collection', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page data-rcl-library-version="outer">
        <div data-rcl-collection-primary>
          <div data-rcl-collection-page data-rcl-library-version="inner">
            <div data-rcl-collection-primary><div data-rcl-collection-results><ul><li>Meal</li></ul></div></div>
          </div>
        </div>
      </div></main>
    `)}`);
    const layouts = await captureCollectionLayouts(page);
    expect(layouts).toHaveLength(2);
    expect(layouts[0].resultTop).toBeUndefined();
    expect(layouts[1].resultTop).toBeDefined();
  });

  it('does not attribute a nested collection form to its outer collection', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul><li>Outer</li></ul></div>
        <div data-rcl-collection-page><div data-rcl-collection-primary>
          <ul><li>Inner</li></ul><form><button>Save</button></form>
        </div></div>
      </div></div></main>
    `)}`);
    const layouts = await captureCollectionLayouts(page);
    expect(layouts.map((layout) => layout.trailingForms)).toEqual([0, 1]);
  });

  it('reviews a trailing action section without flagging continuation, footers or forms twice', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul><li>Meal</li></ul></div>
        <div data-rcl-collection-continuation><section><h2>More</h2><button>Next</button></section></div>
      </div></div>
      <section><h2>Import meals</h2><button>Import</button><section><h3>Options</h3><button>Choose</button></section></section>
      <section><h2>Capture</h2><form><button>Save</button></form></section>
      <footer><section><h2>Links</h2><a href="/help">Help</a></section></footer>
      <section style="position:fixed"><h2>Quick action</h2><button>Add</button></section>
      </main>
    `)}`);
    expect((await captureCollectionLayouts(page))[0]).toEqual(expect.objectContaining({ trailingForms: 1, trailingActionSections: 1 }));
  });

  it('reviews standalone controls after results while excluding continuation and footer actions', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul><li>Meal</li></ul></div>
        <div data-rcl-collection-continuation><button>Next</button></div>
      </div></div><div><button>Import</button><button>Export</button></div>
      <footer><a href="/help">Help</a></footer></main>
    `)}`);
    expect((await captureCollectionLayouts(page))[0].trailingActionSections).toBe(1);
  });

  it('reviews actions alongside forms and ignores hidden forms when grouping actions', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul><li>Meal</li></ul></div>
      </div></div>
      <section><h2>Import</h2><form><button>Submit</button></form><button>Browse</button></section>
      <section><h2>Export</h2><form style="display:none"><button>Hidden</button></form><button>Download</button></section>
      </main>
    `)}`);
    expect((await captureCollectionLayouts(page))[0]).toEqual(expect.objectContaining({ trailingForms: 1, trailingActionSections: 2 }));
  });

  it('does not count a nested collection control as an outer action area', async () => {
    await page.goto(`data:text/html,${encodeURIComponent(`
      <main><div data-rcl-collection-page><div data-rcl-collection-primary>
        <div data-rcl-collection-results><ul><li>Outer</li></ul></div>
        <section><h2>Inner collection</h2><div data-rcl-collection-page><div data-rcl-collection-primary>
          <div data-rcl-collection-results><ul><li>Inner</li></ul></div><button>Inner action</button>
        </div></div></section>
      </div></div></main>
    `)}`);
    const layouts = await captureCollectionLayouts(page);
    expect(layouts.map((layout) => layout.trailingActionSections)).toEqual([0, 1]);
  });

  it('discovers same-origin navigation paths without query values or action routes', async () => {
    await page.route('https://example.test/**', (route) => route.fulfill({
      contentType: 'text/html',
      body: '<nav><a href="/meals">Meals</a><a href="/meals">Meals again</a><a href="/logout">Sign out</a><a href="/settings?token=secret">Settings</a><a href="https://elsewhere.test/">Outside</a><a style="display:none" href="/hidden">Hidden</a></nav><a href="/content">Content</a>',
    }));
    await page.goto('https://example.test/');
    expect(await captureNavigationPaths(page)).toEqual({ paths: ['/meals'], truncated: false });
  });
});
