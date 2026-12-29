/**
 * The picture as a person sees it: every check looks at a screenshot of the page, because a picture can
 * be right in the graphics context and still never reach the screen. Needs a Chromium; without one it is
 * skipped. `HOUSE_WORLD_ALL=1` draws every house in every place, day and night.
 */
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import { homedir, tmpdir } from 'node:os';
import { dirname, join, normalize } from 'node:path';
import { fileURLToPath } from 'node:url';
import { inflateSync } from 'node:zlib';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { houses, places } from '../src/catalog.js';

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const playwright = join(homedir(), '.cache', 'ms-playwright');
const chrome = [
  process.env.CHROME_PATH,
  ...(existsSync(playwright) ? readdirSync(playwright).filter((n) => /^chromium-\d+$/.test(n)).sort().reverse().map((n) => join(playwright, n, 'chrome-linux', 'chrome')) : []),
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
].find((path) => path && existsSync(path));

const SOFTWARE = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader'];
const CARD = ['--use-angle=gl-egl', '--ignore-gpu-blocklist'];
const PHONE = [390, 844] as const;
const DESK = [1440, 900] as const;

type Scene = [house: string, place: string, light: 'night' | 'day', view?: 'front' | 'cellar' | 'street' | 'near'];

const every: Scene[] = houses.flatMap((h) => places.flatMap((p) => (['night', 'day'] as const).map((l): Scene => [h.id, p.id, l])));
/* Each house and each place once by night and once by day, and the views that have been black. */
const some: Scene[] = [
  ...houses.map((h, i): Scene => [h.id, places[i]!.id, 'night']),
  ...houses.map((h, i): Scene => [h.id, places[(i + 3) % places.length]!.id, 'day']),
  ['town', 'moon', 'night'],
  ['castle', 'clouds', 'night'],
  ['castle', 'clouds', 'day'],
];
/* Glass, glow, fog, water, and the edges of every view. */
const seeThrough: Scene[] = [
  ['light', 'shore', 'night'],
  ['rocket', 'moon', 'night'],
  ['castle', 'clouds', 'day'],
  ['tree', 'deep', 'night'],
  ['log', 'snow', 'day'],
  ['town', 'hills', 'night', 'cellar'],
  ['pagoda', 'blossom', 'day', 'street'],
  ['burrow', 'desk', 'night', 'near'],
];

interface Shot {
  width: number;
  height: number;
  /** Four values a pixel. */
  rgba: Uint8Array;
}

function decode(png: Buffer): Shot {
  let at = 8;
  let width = 0;
  let height = 0;
  let size = 4;
  const data: Buffer[] = [];
  while (at < png.length) {
    const length = png.readUInt32BE(at);
    const kind = png.toString('ascii', at + 4, at + 8);
    const body = png.subarray(at + 8, at + 8 + length);
    if (kind === 'IHDR') {
      width = body.readUInt32BE(0);
      height = body.readUInt32BE(4);
      size = body[9] === 6 ? 4 : 3;
    } else if (kind === 'IDAT') data.push(body);
    at += length + 12;
  }
  const raw = inflateSync(Buffer.concat(data));
  const stride = width * size;
  const rgba = new Uint8Array(width * height * 4).fill(255);
  let above = new Uint8Array(stride);
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)]!;
    const line = new Uint8Array(raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1)));
    for (let x = 0; x < stride; x++) {
      const a = x < size ? 0 : line[x - size]!;
      const b = above[x]!;
      const c = x < size ? 0 : above[x - size]!;
      const p = a + b - c;
      const paeth = Math.abs(p - a) <= Math.abs(p - b) && Math.abs(p - a) <= Math.abs(p - c) ? a : Math.abs(p - b) <= Math.abs(p - c) ? b : c;
      line[x] = line[x]! + [0, a, b, (a + b) >> 1, paeth][filter]!;
    }
    for (let x = 0; x < width; x++) rgba.set(line.subarray(x * size, x * size + size), (y * width + x) * 4);
    above = line;
  }
  return { width, height, rgba };
}

/** The share of pixels that are black, or show what lies under the page. */
function holes({ rgba }: Shot): number {
  let count = 0;
  for (let i = 0; i < rgba.length; i += 4) {
    const [r, g, b, a] = [rgba[i]!, rgba[i + 1]!, rgba[i + 2]!, rgba[i + 3]!];
    if (a < 255 || (r === 0 && g === 0 && b === 0) || (r === 255 && g === 0 && b === 255)) count++;
  }
  return count / (rgba.length / 4);
}

/* In the page: count the values that are not numbers in the picture before it is toned down to the screen. */
const WATCH = `
window.drawn = 0; window.notNumbers = 0;
performance.now = () => 0; /* a slow computer must not swap in the flat drawing while we look */
const draw = WebGL2RenderingContext.prototype.drawArrays;
WebGL2RenderingContext.prototype.drawArrays = function (...args) {
  if (this.getParameter(this.DRAW_FRAMEBUFFER_BINDING) === null) {
    if (location.search.includes('nodraw')) return;
    const unit = this.getParameter(this.ACTIVE_TEXTURE);
    this.activeTexture(this.TEXTURE0);
    const picture = this.getParameter(this.TEXTURE_BINDING_2D);
    const own = this.createFramebuffer();
    this.bindFramebuffer(this.READ_FRAMEBUFFER, own);
    this.framebufferTexture2D(this.READ_FRAMEBUFFER, this.COLOR_ATTACHMENT0, this.TEXTURE_2D, picture, 0);
    const w = this.drawingBufferWidth, h = this.drawingBufferHeight, values = new Float32Array(w * h * 4);
    this.readPixels(0, 0, w, h, this.RGBA, this.FLOAT, values);
    for (let i = 0; i < values.length; i++) if (!Number.isFinite(values[i])) window.notNumbers++;
    if (this.getError() === this.NO_ERROR) window.drawn++;
    this.bindFramebuffer(this.READ_FRAMEBUFFER, null);
    this.deleteFramebuffer(own);
    this.activeTexture(unit);
  }
  return draw.apply(this, args);
};`;

/** One browser on this package's demo page, spoken to over its own protocol. */
async function openBrowser(flags: string[], temp: string, port: number) {
  const profile = mkdtempSync(join(temp, 'profile-'));
  // No sandbox, as browser test tools run it: it only ever opens this package's own demo page.
  const child: ChildProcess = spawn(chrome!, ['--headless=new', '--no-sandbox', '--remote-debugging-port=0', `--user-data-dir=${profile}`, ...flags, '--hide-scrollbars', '--no-first-run', 'about:blank']);
  const address = await new Promise<string>((done, fail) => {
    child.stderr!.on('data', (chunk) => {
      const found = /ws:\/\/\S+/.exec(String(chunk));
      if (found) done(found[0]);
    });
    child.on('exit', () => fail(new Error('the browser did not start')));
  });
  const socket = new WebSocket(address);
  const waiting = new Map<number, (answer: { result?: any; error?: { message: string } }) => void>();
  socket.onmessage = (event) => {
    const answer = JSON.parse(String(event.data));
    waiting.get(answer.id)?.(answer);
    waiting.delete(answer.id);
  };
  await new Promise((done) => (socket.onopen = done));
  let next = 0;
  let session = '';
  const send = (method: string, params: object = {}): Promise<any> =>
    new Promise((done, fail) => {
      const id = ++next;
      waiting.set(id, ({ result, error }) => (error ? fail(new Error(`${method}: ${error.message}`)) : done(result)));
      socket.send(JSON.stringify({ id, method, params, sessionId: session || undefined }));
    });
  const run = async (expression: string): Promise<any> => {
    const { result, exceptionDetails } = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
    return result.value;
  };
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
  session = (await send('Target.attachToTarget', { targetId, flatten: true })).sessionId;
  await send('Page.enable');
  // Anything the page fails to paint shows this colour.
  await send('Emulation.setDefaultBackgroundColorOverride', { color: { r: 255, g: 0, b: 255, a: 1 } });
  await send('Page.addScriptToEvaluateOnNewDocument', { source: WATCH });

  const size = (width: number, height: number) => send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await size(...PHONE);
  const load = async (query = 'bare') => {
    await send('Page.navigate', { url: `http://127.0.0.1:${port}/demo/index.html?${query}&capture` });
    await run(`new Promise((done) => { const look = () => location.pathname === "/demo/index.html" && document.documentElement?.dataset.ready ? done() : setTimeout(look, 50); look(); })`);
  };
  const screenshot = async () => decode(Buffer.from((await send('Page.captureScreenshot', { format: 'png' })).data, 'base64'));
  /** Shows one scene and waits until it has been drawn and nothing more is coming. */
  const show = async ([house, place, light, view = 'front']: Scene) => {
    const before = await run('window.drawn');
    const panel = (await run('innerWidth')) < 700 ? '{ left: 0, bottom: 308 }' : '{ left: 470, bottom: 0 }';
    await run(`window.show({ spec: window.fixture(6, '${house}', '${place}', '${light}'), view: { at: '${view}' }, panel: ${panel} })`);
    await run(`new Promise((done) => { let seen = ${before}; let still = 0; const look = () => { still = window.drawn === seen && seen > ${before} ? still + 1 : 0; seen = window.drawn; still > 5 ? done() : setTimeout(look, 100); }; look(); })`);
  };
  const close = () => {
    socket.close();
    child.kill('SIGKILL');
  };
  return { send, run, size, load, screenshot, show, close };
}

type Browser = Awaited<ReturnType<typeof openBrowser>>;

describe.skipIf(!chrome)('the picture on the screen', () => {
  const temp = mkdtempSync(join(tmpdir(), 'house-world-picture-'));
  let server: Server;
  const port = () => (server.address() as { port: number }).port;

  beforeAll(async () => {
    // The package as it is now, without touching the built one that apps use.
    const built = spawnSync(process.execPath, [join(root, 'node_modules', 'typescript', 'bin', 'tsc'), '-p', 'tsconfig.json', '--outDir', join(temp, 'dist')], { cwd: root });
    if (built.status !== 0) throw new Error(String(built.stdout));
    server = createServer((request, response) => {
      const path = normalize(decodeURIComponent(new URL(request.url!, 'http://x').pathname));
      try {
        const body = readFileSync(path.startsWith('/dist/') ? join(temp, path) : join(root, path));
        response.writeHead(200, { 'content-type': path.endsWith('.js') ? 'text/javascript' : 'text/html' }).end(body);
      } catch {
        response.writeHead(404).end();
      }
    });
    await new Promise<void>((done) => server.listen(0, '127.0.0.1', done));
  }, 120_000);

  afterAll(() => {
    server?.close();
    rmSync(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  });

  describe('on a phone without a graphics chip', () => {
    let browser: Browser;
    beforeAll(async () => {
      browser = await openBrowser(SOFTWARE, temp, port());
    }, 120_000);
    afterAll(() => browser?.close());

    const look = async (scene: Scene) => {
      await browser.show(scene);
      const shot = await browser.screenshot();
      return { scene: scene.join(' '), holes: holes(shot), notNumbers: (await browser.run('window.notNumbers')) as number };
    };
    const clean = (seen: Awaited<ReturnType<typeof look>>[]) => seen.filter((one) => one.holes > 0.001 || one.notNumbers > 0);

    it('has no black area and no broken value in any look', async () => {
      await browser.load();
      const seen = [];
      for (const scene of process.env.HOUSE_WORLD_ALL ? every : some) seen.push(await look(scene));
      expect(clean(seen)).toEqual([]);
    }, 3_000_000);

    /* A picture can be late, or be lost on its way to the screen. Then what lies behind must show: the sky, never black. */
    it('lets the page show through while there is no picture', async () => {
      await browser.load('bare&nodraw');
      await browser.run(`new Promise((done) => setTimeout(done, 1500))`);
      expect(holes(await browser.screenshot())).toBe(0);
    }, 600_000);

    it('does so from the first picture of a freshly opened page', async () => {
      const seen = [];
      for (let i = 0; i < 4; i++) {
        await browser.load();
        seen.push(await look(['town', 'moon', 'night']));
      }
      expect(clean(seen)).toEqual([]);
    }, 600_000);
  });

  /* The canvas is not opaque to the page, so a finished picture has to be: nothing behind it may tint it. */
  describe.each([
    ['without a graphics chip', SOFTWARE],
    ['with a graphics card', CARD],
  ])('once drawn, %s', (_name, flags) => {
    let browser: Browser;
    let software = true;
    beforeAll(async () => {
      browser = await openBrowser(flags, temp, port());
      await browser.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: 'reduce' }] });
      await browser.load();
      software = await browser.run(`(() => { const g = document.createElement('canvas').getContext('webgl2'); const i = g?.getExtension('WEBGL_debug_renderer_info'); return !i || /swiftshader|llvmpipe|software/i.test(g.getParameter(i.UNMASKED_RENDERER_WEBGL)); })()`);
    }, 120_000);
    afterAll(() => browser?.close());

    it.each([PHONE, DESK])('lets nothing behind it shine through at %i by %i', async (width, height) => {
      // A machine without a card has nothing to show for the second round.
      if (flags === CARD && software) return;
      await browser.size(width, height);
      await browser.load();
      const tinted: string[] = [];
      for (const scene of seeThrough) {
        await browser.show(scene);
        const behind = async (colour: string) => {
          await browser.run(`new Promise((done) => { for (const e of [document.documentElement, document.body, document.getElementById('stage')]) e.style.background = '${colour}'; requestAnimationFrame(() => requestAnimationFrame(done)); })`);
          return browser.screenshot();
        };
        const [one, other] = [await behind('#ff00ff'), await behind('#00ff00')];
        const differ = one.rgba.reduce((n, value, i) => n + (value === other.rgba[i] ? 0 : 1), 0);
        if (differ) tinted.push(`${scene.join(' ')}: ${differ} values differ`);
      }
      expect(tinted).toEqual([]);
    }, 900_000);
  });
});
