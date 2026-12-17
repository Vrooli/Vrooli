import { execFileSync, spawnSync } from 'node:child_process';
import { mkdtemp, realpath, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const root = fileURLToPath(new URL('../../../../', import.meta.url));

export function parseViewport(value) {
  const match = /^(\d{3,4})x(\d{3,4})$/.exec(value ?? '');
  if (!match) throw new Error('viewport must use WIDTHxHEIGHT, for example 1440x900 or 390x844');
  const width = Number(match[1]);
  const height = Number(match[2]);
  if (width < 320 || width > 2560 || height < 568 || height > 2000) throw new Error('viewport is outside the supported review range');
  return { width, height };
}

// Only browser operations require the Linux capture package. Reading and
// comparing inventory files remains possible on any development machine.
export async function launchCaptureBrowser() {
  const keys = ['HOME', 'PATH', 'XDG_CACHE_HOME', 'GOROOT', 'GOPATH', 'GOCACHE', 'GOMODCACHE'];
  const env = Object.fromEntries(keys.filter(key => process.env[key]).map(key => [key, process.env[key]]));
  const runtime = JSON.parse(execFileSync('go', [
    'run', '-mod=readonly', './scenarios/device-control/playwright-driver/scripts/capture-runtime',
  ], {
    cwd: root,
    env: { ...env, GOWORK: 'off', GOPROXY: 'off', GOTOOLCHAIN: 'local' },
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'inherit'],
  }));
  // Run the actual capture under the verified Node. The child rechecks the
  // package itself so it cannot inherit a forged browser or helper path.
  if (await realpath(process.execPath) !== await realpath(runtime.node)) {
    const child = spawnSync(runtime.node, process.argv.slice(1), { env, stdio: 'inherit' });
    if (child.error) throw child.error;
    process.exit(child.status ?? 1);
  }
  const { chromium } = await import(pathToFileURL(runtime.core));
  const home = await mkdtemp(path.join(tmpdir(), 'device-control-capture-'));
  const clean = () => rm(home, { recursive: true, force: true });
  try {
    const browser = await chromium.launch({
      executablePath: runtime.browser, headless: true, chromiumSandbox: true,
      env: {
        HOME: home, TMPDIR: home, PATH: '/usr/bin:/bin', LANG: 'en_US.UTF-8',
        ...(runtime.helper ? { CHROME_DEVEL_SANDBOX: runtime.helper } : {}),
      },
    });
    return {
      async newPage(options) {
        const page = await browser.newPage({ ...options, serviceWorkers: 'block', acceptDownloads: false });
        // Deny real sockets from every frame and popup in this capture.
        await page.context().routeWebSocket(/.*/, socket => socket.close({ code: 1000, reason: 'capture' }));
        return page;
      },
      close: async () => {
        try { await browser.close(); } finally { await clean(); }
      },
    };
  } catch (error) {
    await clean();
    throw error;
  }
}
