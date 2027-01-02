import { browserEnvironment } from '../../../src/session/browser-environment';
import { chromium, type Browser } from 'playwright-core';

type Options = Parameters<typeof chromium.launch>[0];
type Launcher = (options: Options) => Promise<Browser>;
type Hook = (callback: () => void | Promise<void>) => void;
type Hooks = { beforeAll: Hook; afterAll: Hook };

const launchChromium: Launcher = (options) =>
  chromium.launch({
    executablePath: process.env.BROWSER_EXECUTABLE_PATH,
    ...options,
    chromiumSandbox: true,
    env: browserEnvironment(),
  });

export function ownBrowser(
  options: Options,
  tolerateFailure = false,
  hooks: Hooks = { beforeAll, afterAll },
  launch: Launcher = launchChromium
): { browser?: Browser } {
  let browser: Browser | undefined;
  hooks.beforeAll(async () => {
    try {
      browser = await launch(options);
    } catch (error) {
      if (!tolerateFailure) throw error;
    }
  });
  hooks.afterAll(async () => {
    await browser?.close();
  });
  return {
    get browser(): Browser | undefined {
      return browser;
    },
  };
}

export async function withBrowser<T>(
  options: Options,
  run: (browser: Browser) => Promise<T>,
  launch: Launcher = launchChromium
): Promise<T> {
  const browser = await launch(options);
  try {
    return await run(browser);
  } finally {
    await browser.close();
  }
}

export function itWithBrowser<T>(
  name: string,
  options: Options,
  run: (browser: Browser) => Promise<T>,
  timeout?: number
): void {
  it(name, () => withBrowser(options, run), timeout);
}
