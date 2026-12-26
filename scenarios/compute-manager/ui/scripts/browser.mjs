/**
 * What the picture and story scripts share: a browser, a development server
 * with the invented world, and one opened scene.
 */
import { existsSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const UI = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
export const REPOSITORY = path.resolve(UI, "../../..");

export const SIZES = {
  wide: { viewport: { width: 1440, height: 900 } },
  mid: { viewport: { width: 1024, height: 760 } },
  phone: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true },
  small: { viewport: { width: 360, height: 640 }, hasTouch: true, isMobile: true },
};

/** Playwright is api-base's own test dependency, so this app needs none. */
const { chromium } = createRequire(path.join(REPOSITORY, "packages/api-base/package.json"))("playwright");

export async function openBrowser() {
  const installed = ["/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"].find((file) => existsSync(file));
  return chromium.launch({ ...(installed ? { executablePath: installed } : {}), args: ["--disable-dev-shm-usage"] });
}

/** The address of a development server: the one given, or one of our own on a free port. */
export async function serve(base) {
  if (base) return { base: base.replace(/\/$/, ""), stop: async () => undefined };
  const { createServer } = await import("vite");
  const server = await createServer({ root: UI, configFile: path.join(UI, "vite.config.ts"), logLevel: "error", server: { host: "127.0.0.1", port: 0, hmr: false } });
  await server.listen();
  return { base: server.resolvedUrls.local[0].replace(/\/$/, ""), stop: () => server.close() };
}

/** Waits until nothing on the page has changed for a moment. */
export async function settled(page, quietMs = 350) {
  await page.evaluate((quiet) => new Promise((resolve) => {
    let timer = setTimeout(done, quiet);
    const watch = new MutationObserver(() => { clearTimeout(timer); timer = setTimeout(done, quiet); });
    const limit = setTimeout(done, 6000);
    function done() { watch.disconnect(); clearTimeout(timer); clearTimeout(limit); resolve(); }
    watch.observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true });
  }), quietMs);
  await page.evaluate(() => document.fonts.ready);
}

/** Opens a scene and waits until its steps have been played. Collects every console error. */
export async function openScene(browser, base, name, { size = "wide", pace, locale = "en-US", theme, broken = false } = {}) {
  const context = await browser.newContext({ ...SIZES[size], locale, timezoneId: "America/New_York", reducedMotion: "reduce" });
  // An invented provider's site leads nowhere.
  await context.route(/\.example(\/|$)/, (route) => route.abort());
  const page = await context.newPage();
  // Something every page needs is gone, so nothing but the crash page can be drawn.
  if (broken) await page.addInitScript(() => { delete Intl.ListFormat; });
  const errors = [];
  page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()); });
  page.on("pageerror", (error) => { errors.push(String(error)); });
  const query = new URLSearchParams({ scene: name, ...(pace === undefined ? {} : { pace: String(pace) }), ...(theme ? { theme } : {}) });
  await page.goto(`${base}/?${query}`);
  await page.waitForFunction((wanted) => document.documentElement.dataset.scene === wanted, name, { timeout: 20_000 });
  await page.waitForSelector("main > *");
  await settled(page);
  return { page, errors, close: () => context.close() };
}

export const option = (name) => {
  const at = process.argv.indexOf(`--${name}`);
  return at < 0 ? undefined : process.argv[at + 1];
};
