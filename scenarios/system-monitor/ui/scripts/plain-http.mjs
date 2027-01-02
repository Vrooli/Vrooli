/**
 * Opens the app the way another device at home does: over plain http, under an
 * address that is not localhost. Browsers leave some functions out there. Then
 * it presses every kind of button once and collects whatever goes wrong.
 */
import { existsSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const REPOSITORY = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../..");

/** Playwright is api-base's own test dependency, so this app needs none. */
const { chromium } = createRequire(path.join(REPOSITORY, "packages/api-base/package.json"))("playwright");

export const SIZES = {
  wide: { viewport: { width: 1440, height: 900 } },
  phone: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true },
};

/**
 * What a page says when something went wrong. A press whose key can't be made
 * ends in such a sentence, and nothing reaches the console.
 */
const FAILURE = /failed to render|could not be shown|can.t remember the request|^that didn.t work|isn.t answering/i;

/** React's development build says this of a closing dialog in the library. The shipped build doesn't. */
const LIBRARY_NOTE = /Received an empty string for a boolean attribute .* inert$/s;

/** Any name but localhost will do. The browser finds this one on this computer. */
const NAME = "home-device.test";
const PRESSES = 900;
const REOPENINGS = 8;

export const browserFile = () => ["/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser", chromium.executablePath()].find((file) => existsSync(file));

/**
 * The next control nobody pressed yet, in the front dialog if there is one.
 * What closes something comes last. Marks it for the click.
 */
function nextControl(seen) {
  const NAMELESS = "(no name)";
  const shown = (element) => element.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && element.getClientRects().length > 0;
  const dialogs = [...document.querySelectorAll('[role="dialog"], dialog[open]')].filter(shown);
  // Two can be open, and the later one in the page isn't always the one on top.
  const front = dialogs.findLast((dialog) => {
    const { left, right, top, bottom } = dialog.getBoundingClientRect();
    const middle = (from, to, size) => (Math.max(from, 0) + Math.min(to, size)) / 2;
    return dialog.contains(document.elementFromPoint(middle(left, right, innerWidth), middle(top, bottom, innerHeight)));
  }) ?? dialogs.at(-1);
  const place = front ? (front.getAttribute("aria-label") || front.querySelector("h1, h2, h3")?.textContent || "dialog") : "";
  // A scene answers for the Plan page only, not for the menus around it.
  const root = front ?? (document.documentElement.dataset.scene ? document.querySelector("main") : document);
  const found = [];
  for (const old of document.querySelectorAll("[data-press]")) old.removeAttribute("data-press");
  for (const element of root.querySelectorAll('button, summary, [role="button"], [role="tab"], input[type="checkbox"], input[type="radio"]')) {
    if (!shown(element) || element.disabled || element.getAttribute("aria-disabled") === "true" || element.closest("[inert]")) continue;
    const name = (element.getAttribute("aria-label") || element.innerText || element.labels?.[0]?.innerText || element.title || NAMELESS).replace(/\s+/g, " ").trim();
    const kind = `${place} > ${name}`.replace(/\d+/g, "#");
    if (seen.includes(kind)) continue;
    found.push({ element, kind, name });
  }
  const onward = found.find(({ name }) => !/^(close|cancel|done|back|don.t)\b|^←/i.test(name));
  const next = onward ?? found[0];
  // A switch or a box lies behind its label, and people press the label.
  (next?.element.labels?.[0] ?? next?.element)?.setAttribute("data-press", "");
  return { kind: next?.kind, name: next?.name, dialog: Boolean(front), closes: Boolean(front) && !onward, place, left: found.length };
}

/** Waits until the page rests for a moment, but not for long: live figures never rest. */
const rest = (page) => page.evaluate(() => new Promise((resolve) => {
  let timer = setTimeout(done, 120);
  const watch = new MutationObserver(() => { clearTimeout(timer); timer = setTimeout(done, 120); });
  const limit = setTimeout(done, 600);
  function done() { watch.disconnect(); clearTimeout(timer); clearTimeout(limit); resolve(); }
  watch.observe(document.body, { subtree: true, childList: true, attributes: true });
}));

/**
 * One browser each: two that copy at the same time would share a clipboard.
 * `pictures` is the folder for a picture of every problem, and of every page as
 * it was left, because a button that was missed can only be seen there.
 */
export async function pressEverything({ port, size, pages, pictures }) {
  const browser = await chromium.launch({ executablePath: browserFile(), args: ["--disable-dev-shm-usage", `--host-resolver-rules=MAP ${NAME} 127.0.0.1`] });
  const base = `http://${NAME}:${port}`;
  const context = await browser.newContext({ ...SIZES[size], locale: "en-US", timezoneId: "America/New_York", reducedMotion: "reduce" });
  // Another app's pages, and an invented provider's, lead nowhere.
  await context.route((url) => url.host !== `${NAME}:${port}`, (route) => route.abort());
  // Safari on a phone leaves this one out as well.
  if (size === "phone") await context.addInitScript(() => { delete window.Notification; });
  const paste = await context.newPage();
  const page = await context.newPage();
  const problems = new Set();
  const taken = [];
  let number = 0;
  /** A picture that says where it was: "wide 07 logs, copy message.jpg". */
  const picture = (of) => {
    const name = `${size} ${String(++number).padStart(2, "0")} ${of.replace(/[^\w#]+/g, " ").trim().slice(0, 80)}.jpg`;
    taken.push(page.screenshot({ path: path.join(pictures, name), type: "jpeg", quality: 60, timeout: 5000 }).catch(() => undefined));
  };
  /** The words, and what the page looked like then. One fault can repeat, so not without end. */
  const problem = (text) => {
    if (problems.has(text)) return;
    problems.add(text);
    if (problems.size <= 20) picture(`problem ${now}`);
  };
  const pressed = [];
  const copied = {};
  let now = "";
  page.on("popup", (popup) => { void popup.close(); });
  page.on("dialog", (dialog) => { void dialog.accept(); });
  page.on("console", (message) => { if (message.type() === "error" && !LIBRARY_NOTE.test(message.text())) problem(`${now}: ${message.text()}`); });
  page.on("pageerror", (error) => { problem(`${now}: ${String(error)}`); });

  const underWay = new Set();
  page.on("request", (request) => { if (request.resourceType() !== "eventsource") underWay.add(request); });
  for (const end of ["requestfinished", "requestfailed"]) page.on(end, (request) => { underWay.delete(request); });
  /** Nothing is on its way any more and the page rests. A busy computer answers late, so no fixed time would do. */
  const settled = async () => {
    const limit = Date.now() + 15_000;
    do {
      while (underWay.size > 0 && Date.now() < limit) await page.waitForTimeout(20);
      await rest(page);
    } while (underWay.size > 0 && Date.now() < limit);
  };
  const lookForFailure = async () => {
    const said = await page.getByText(FAILURE).filter({ visible: true }).allInnerTexts();
    if (said[0]) problem(`${now}: the page says "${said[0].slice(0, 160)}"`);
  };
  const open = async (address) => {
    // Only the part after the hash may differ, which would load nothing.
    await page.goto("about:blank");
    await page.goto(base + address);
    try {
      if (address.includes("scene=")) await page.waitForFunction(() => document.documentElement.dataset.scene, undefined, { timeout: 15_000 });
      await page.locator("main > *").first().waitFor({ timeout: 15_000 });
    } catch {
      problem(`${now}: the page never appears: ${(await page.locator("body").innerText()).slice(0, 200)}`);
    }
    await settled();
    await lookForFailure();
  };
  /** What a person would now paste somewhere. */
  const clipboard = async () => {
    await paste.goto(`${base}/paste`);
    await paste.bringToFront();
    await paste.locator("textarea").focus();
    await paste.keyboard.press("Control+V");
    const text = await paste.locator("textarea").inputValue();
    await page.bringToFront();
    return text;
  };

  await page.goto(`${base}/paste`);
  const missing = await page.evaluate(() => ({ secure: isSecureContext, randomUUID: typeof crypto.randomUUID, subtle: typeof crypto.subtle, clipboard: typeof navigator.clipboard, serviceWorker: "serviceWorker" in navigator }));

  for (const address of pages) {
    now = address;
    await open(address);
    const home = new URL(page.url()).pathname;
    /** Dialogs that closed with something left in them, and what opens each. */
    const unfinished = new Map();
    let last;
    for (let count = 0; count < PRESSES; count++) {
      let control = await page.evaluate(nextControl, pressed);
      if (!control.kind || control.closes) {
        // Something may still be on its way. A dialog that loads has only its way out.
        await page.waitForTimeout(400);
        await settled();
        control = await page.evaluate(nextControl, pressed);
      }
      if (!control.kind && control.dialog) {
        unfinished.delete(control.place);
        await page.keyboard.press("Escape");
        await settled();
        const after = await page.evaluate(nextControl, pressed);
        if (after.dialog && after.place === control.place && !after.kind) await open(address);
        continue;
      }
      if (!control.kind) {
        const [place, entry] = [...unfinished].find(([, { tries }]) => tries < REOPENINGS) ?? [];
        if (!entry) break;
        entry.tries++;
        if (pressed.includes(entry.opener)) pressed.splice(pressed.indexOf(entry.opener), 1);
        else unfinished.delete(place);
        await open(address);
        continue;
      }
      if (control.dialog) {
        const entry = unfinished.get(control.place) ?? { opener: last, tries: 0 };
        if (control.left > 1) unfinished.set(control.place, entry);
        else unfinished.delete(control.place);
      }
      if (control.name === "(no name)") problem(`${address}: a button in "${control.place}" after "${last}" has no name`);
      last = control.kind;
      pressed.push(control.kind);
      now = `${address} ${control.kind}`;
      try {
        // Long enough for a short notice in front of it to go away.
        await page.locator("[data-press]").click({ timeout: 10_000 });
      } catch (error) {
        // What was still loading may have made way for the real thing.
        if (!(await page.locator("[data-press]").count())) continue;
        // Or another window opened in front of it since. That one comes first, and this one after it.
        const others = pressed.filter((kind) => kind !== control.kind);
        if ((await page.evaluate(nextControl, others)).place !== control.place) {
          pressed.splice(0, pressed.length, ...others);
          continue;
        }
        problem(`${now}: cannot be pressed: ${/<.* intercepts pointer events/.exec(String(error))?.[0] ?? String(error).split("\n")[0]}`);
      }
      await settled();
      if (/^copy (?!files)/i.test(control.name)) copied[control.name] = await clipboard();
      await lookForFailure();
      if (new URL(page.url()).pathname !== home) await open(address);
    }
    picture(`left ${address}`);
    await Promise.all(taken);
  }
  await browser.close();
  return { missing, problems: [...problems], pressed, copied };
}
