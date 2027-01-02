// Build the actual browser owner and run it in a disposable home. No live
// scenario, user credentials or provider are required.
import { execFileSync, spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import fixtureSetup from './fixture-setup.mjs';
import teardown from './global-teardown.mjs';

export default async function globalSetup() {
  const home = await mkdtemp(join(tmpdir(), 'device-control-journeys-'));
  const binary = join(home, 'owner.test');
  const key = randomUUID();
  const namespace = 'journey-' + randomUUID().slice(0, 12);
  let stop;
  globalThis.__DEVICE_CONTROL_JOURNEY_OWNER__ = async () => {
    try {
      await stop?.();
    } finally {
      await rm(home, { force: true, recursive: true });
    }
  };
  try {
    await fixtureSetup();
    execFileSync('go', ['test', '-mod=readonly', '-c', '-o', binary, './browser'], {
      cwd: fileURLToPath(new URL('../../../api/', import.meta.url)),
      env: { ...process.env, GOPROXY: 'off', GOTOOLCHAIN: 'local' },
      timeout: 120_000,
    });
    const owner = spawn(binary, ['-test.run=^TestBrowserJourneyOwner$', '-test.timeout=30m'], {
      cwd: home,
      env: {
        PATH: process.env.PATH,
        HOME: home,
        // The authority uses the repository contract and the invoking
        // user's home for file locks. Resolve those locks under scratch.
        USER: 'journey-' + randomUUID(),
        VROOLI_ROOT: fileURLToPath(new URL('../../../../../', import.meta.url)),
        TMPDIR: home,
        XDG_RUNTIME_DIR: home,
        LANG: 'C.UTF-8',
        VROOLI_VARIANT: namespace,
        VROOLI_STORAGE_NAMESPACE: namespace,
        DEVICE_CONTROL_TEST_DRIVER_ROOT: fileURLToPath(new URL('../../', import.meta.url)),
        DEVICE_CONTROL_TEST_BROWSER_EXECUTABLE_PATH: process.env.BROWSER_EXECUTABLE_PATH,
        PLAYWRIGHT_BROWSERS_PATH: process.env.PLAYWRIGHT_BROWSERS_PATH,
        CHROME_DEVEL_SANDBOX: process.env.CHROME_DEVEL_SANDBOX,
        DEVICE_CONTROL_TEST_JOURNEY_KEY: key,
      },
      stdio: ['pipe', 'inherit', 'inherit', 'pipe'],
    });
    const done = new Promise((resolve) => {
      owner.once('error', () => resolve(-1));
      owner.once('close', resolve);
    });
    stop = async () => {
      owner.stdin.end();
      const timer = setTimeout(() => owner.kill('SIGKILL'), 30_000);
      try {
        if ((await done) !== 0) throw new Error('Disposable journey owner failed');
      } finally {
        clearTimeout(timer);
      }
    };
    const ready = createInterface({ input: owner.stdio[3] });
    const timer = setTimeout(() => ready.close(), 90_000);
    const { value } = await ready[Symbol.asyncIterator]()
      .next()
      .finally(() => {
        clearTimeout(timer);
        ready.close();
      });
    if (!value) throw new Error('Disposable journey owner did not report readiness');
    const { api, projects } = JSON.parse(value);
    if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(api)) throw new Error('Owner must be on loopback');
    Object.assign(process.env, {
      DEVICE_CONTROL_TEST_JOURNEY_API: api,
      DEVICE_CONTROL_TEST_JOURNEY_KEY: key,
      DEVICE_CONTROL_TEST_JOURNEY_ROOT: projects,
    });
  } catch (error) {
    await teardown();
    throw error;
  }
}
