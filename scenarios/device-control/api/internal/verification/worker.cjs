// Runs in a per-job network namespace. stdin and stdout are reserved for the
// parent broker. Never evaluate assertions or forward console strings as code.
"use strict";
const { chromium, devices } = require("/playwright");
const { existsSync, readFileSync } = require("node:fs");
// This process and Chromium have their own PID and network namespaces.
// Refuse a launch exposing a parent state mount, device endpoints or routes.
const security = readFileSync("/proc/self/status", "utf8");
if (["/state", "/app", "/home", "/run", "/sys", "/dev/dri", "/dev/input"].some(existsSync) ||
    readFileSync("/proc/net/dev", "utf8").trim().split("\n").slice(2).some(line => !line.trim().startsWith("lo:")) ||
    !/^NoNewPrivs:\s+1$/m.test(security) || !/^Seccomp:\s+2$/m.test(security) || !/^CapBnd:\s+0+$/m.test(security)) process.exit(1);
const { createInterface } = require("node:readline");
// The embedded probe is loaded first in this standalone CommonJS program.
const probe = module.exports;
const axe = readFileSync("/axe.js", "utf8");
if (require("node:crypto").createHash("sha256").update(axe).digest("hex") !== probe.axeSHA256) process.exit(1);
const measure = readFileSync("/geometry.js", "utf8");
const lines = createInterface({input: process.stdin, crlfDelay: Infinity});
const pending = new Map();
let sequence = 0;
let started = false;
const send = message => process.stdout.write(JSON.stringify(message) + "\n");

lines.on("line", line => {
  const message = JSON.parse(line);
  if (!started) {
    started = true;
    run(message).then(result => {
      send({result});
      lines.close();
      process.stdin.destroy();
    });
    return;
  }
  pending.get(message.id)?.(message);
  pending.delete(message.id);
});

function fetchResource(request) {
  return new Promise(resolve => {
    const id = ++sequence;
    pending.set(id, resolve);
    send({fetch: {id, url: request.url(), method: request.method(), kind: request.resourceType()}});
  });
}

// Measure from a separate JavaScript world. An application's own axe instance,
// patched globals, and console text have no role in deciding a check.
async function observe(page) {
  const session = await page.context().newCDPSession(page);
  const {frameTree} = await session.send("Page.getFrameTree");
  const {executionContextId} = await session.send("Page.createIsolatedWorld", {
    frameId: frameTree.frame.id, worldName: "device-control-verification",
  });
  async function evaluate(expression) {
    const {result, exceptionDetails} = await session.send("Runtime.evaluate", {
      contextId: executionContextId, expression, awaitPromise: true, returnByValue: true,
    });
    if (exceptionDetails) throw Error("Observation failed");
    return result.value;
  }
  await evaluate(axe + "\n;void 0");
  // Use the UI Health measurement on this authorized main document only.
  // A target's embedded preview must never select the page under test.
  const geometry = await evaluate(`(() => { ${measure}\nreturn documentGeometry(document); })()`);
  const accessibility = await evaluate(probe.axeExpression);
  await session.detach();
  if (!Number.isFinite(geometry.clientWidth) || !Number.isFinite(geometry.scrollWidth) ||
      geometry.clientWidth < 1 || !(accessibility.passes + accessibility.violations.length)) {
    throw Error("Missing observations");
  }
  return {geometry, accessibility};
}

async function visible(page, text, timeout, exact = false) {
  const match = page.getByText(text, {exact}).filter({visible:true}).first();
  if (!timeout) return match.isVisible();
  try {
    await match.waitFor({state:"visible", timeout});
    return true;
  } catch (error) {
    if (error.name !== "TimeoutError") throw error;
    return false;
  }
}

async function interact(page, input) {
  const button = page.getByRole("button", {name:input.click, exact:true});
  const matches = await button.count();
  if (!matches) return [false, "No button matched the requested name."];
  if (matches > 1) return [false, matches + " buttons matched. Use a unique button name."];
  const allowed = await button.evaluate(element =>
    !element.closest("a,form") && !element.hasAttribute("form") && !element.hasAttribute("formaction") &&
    (element.tagName === "BUTTON" || element.getAttribute("role") === "button"));
  if (!allowed) throw Error("Forms and links are outside the interaction policy");
  if (await visible(page, input.expect_text, 0, true)) return [false, "The expected text was already visible before the click."];
  try {
    await button.click({timeout:2000});
  } catch (error) {
    if (error.name !== "TimeoutError") throw error;
    return [false, "The browser couldn’t click the button within 2 seconds."];
  }
  return await visible(page, input.expect_text, 2000, true)
    ? [true, "The button revealed the expected text."]
    : [false, "The expected text didn’t appear within 2 seconds of the click."];
}

async function checkViewport(browser, job, view) {
  const mobile = view.name === "mobile";
  const context = await browser.newContext({
    ...(mobile ? devices["Pixel 5"] : {}),
    viewport: {width:view.width, height:view.height},
    screen: {width:view.width, height:view.height},
    deviceScaleFactor: 1, isMobile:mobile, hasTouch:mobile,
    locale:"en-US", timezoneId:"UTC", reducedMotion:"reduce",
    acceptDownloads:false, serviceWorkers:"block",
  });
  let stage = "navigation_unavailable";
  let blocked = false;
  let errors = 0;
  let exceptions = 0;
  let network = 0;
  let outstanding = 0;
  let rejected = 0;
  const statuses = new Set();
  try {
    const page = await context.newPage();
    context.on("page", popup => { blocked = true; void popup.close().catch(() => {}); });
    page.on("dialog", dialog => void dialog.dismiss().catch(() => {}));
    page.on("console", msg => { if (msg.type() === "error") errors++; });
    page.on("pageerror", () => exceptions++);
    page.on("requestfailed", () => rejected++);
    await context.routeWebSocket("**/*", socket => {blocked=true; void socket.close();});
    await context.route("**/*", async route => {
      const request = route.request();
      if (request.isNavigationRequest() &&
          (request.frame() !== page.mainFrame() || request.url() !== job.target)) {
        blocked = true;
        return route.abort("blockedbyclient");
      }
      outstanding++;
      const answer = await fetchResource(request);
      outstanding--;
      if (answer.error) { blocked = true; return route.abort("blockedbyclient"); }
      network++;
      if (answer.status >= 400) {
        statuses.add(answer.status);
        rejected++;
      }
      await route.fulfill({status:answer.status, headers:answer.headers, body:Buffer.from(answer.body || "", "base64")});
    });
    const response = await page.goto(job.target, {waitUntil:"load",timeout:12000});
    if (!response || blocked) return {reason:blocked ? "request_blocked" : stage};
    await page.evaluate(() => document.fonts.ready.then(() => undefined));
    const checks = [];
    const record = (name, ok, detail) => checks.push({
      name, viewport:view.name, status:ok ? "passed" : "failed", detail,
    });
    stage = "observation_unavailable";
    const textOK = !job.expect_text || await visible(page, job.expect_text, 2000);
    let interaction;
    if (job.interaction) {
      stage = "interaction_blocked";
      interaction = await interact(page, job.interaction);
    }
    stage = "observation_unavailable";
    const {geometry, accessibility} = await observe(page);
    const present = await page.locator("body").evaluate(body =>
      Boolean(body.innerText.trim()) || Boolean(body.querySelector("img,canvas,video,svg")));
    const overflow = Math.max(0, geometry.scrollWidth - view.width);
    stage = "capture_unavailable";
    const screenshot = await page.screenshot({
      type:"jpeg", quality:78, scale:"css", animations:"disabled", timeout:4000,
      mask:[page.locator("input,textarea,[contenteditable=true]")],
    });
    if (blocked || outstanding || page.url() !== job.target) return {reason:"request_blocked"};
    record("page", response.ok() && present, `HTTP ${response.status()} · ${present ? "Text or media found" : "No text or media found"}`);
    record("console", errors + exceptions === 0, probe.count(errors, "console error") + ", " + probe.count(exceptions, "uncaught exception"));
    const codes = Array.from(statuses).slice(0,6).join(", ");
    record("network", rejected === 0, `${probe.count(network, "request")}, ${rejected} failed${codes ? " (HTTP " + codes + ")" : ""}`);
    record("accessibility", !accessibility.violations.length, probe.accessibilityDetail(accessibility));
    record("layout", overflow <= 1 && geometry.clientWidth <= view.width + 1,
      `${view.width}×${view.height} viewport, ${geometry.scrollWidth}×${geometry.scrollHeight} document, ${overflow}px horizontal overflow`);
    if (job.expect_text) record("expect_text", textOK, textOK ? "The expected text was visible." : "The expected text wasn’t visible within 2 seconds.");
    if (interaction) record("interaction", ...interaction);
    return {checks, image:screenshot.toString("base64")};
  } catch {
    return {reason:blocked ? "request_blocked" : stage};
  } finally {
    await context.close();
  }
}

// Verify the inherited syscall filter before observing any page. A working
// loopback socket would defeat this boundary. No datagram is ever sent.
function socketDenied() {
  return new Promise(resolve => {
    const socket = require("node:dgram").createSocket("udp4");
    socket.once("error", error => resolve(error.code === "EPERM"));
    socket.bind(0, "127.0.0.1", () => {
      socket.close();
      resolve(false);
    });
  });
}

async function run(job) {
  let browser;
  try {
    if (!await socketDenied()) return {reason:"browser_unavailable"};
    // launch resolves after the browser handshake. The outer command owns
    // the job deadline, including cold startup, and kills the whole sandbox.
    browser = await chromium.launch({executablePath:"/browser/chrome-headless-shell", headless:true, timeout:0, args:[
      "--disable-background-networking", "--disable-quic", "--disable-webgl",
      "--disable-gpu", "--renderer-process-limit=3", "--js-flags=--max-old-space-size=128",
    ]});
    const result = {browser:"Chromium " + browser.version(), checks:[], images:{}};
    // Use separate anonymous contexts in the same browser. Preserve the
    // requested viewport order regardless of which completes first.
    const observations = await Promise.all(job.views.map(view => checkViewport(browser, job, view)));
    for (const [index, observed] of observations.entries()) {
      if (observed.reason) return {reason:observed.reason};
      result.checks.push(...observed.checks);
      result.images[job.views[index].name] = observed.image;
    }
    return result;
  } catch {
    return {reason:"browser_unavailable"};
  } finally {
    await browser?.close().catch(() => {});
  }
}
