// Used only by the opt-in Linux first-boot and capacity qualification.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import path from "node:path";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { once } from "node:events";
import { createScenarioServer } from "@vrooli/api-base/server";
const { origin: api, build, runtime, token } = JSON.parse(readFileSync(0, "utf8"));
assert.match(api, /^http:\/\/127\.0\.0\.1:\d+$/);
assert.equal(token, "capacity-pilot-test-session");
assert.ok(path.isAbsolute(build) && path.isAbsolute(runtime));
const { chromium } = createRequire(import.meta.url)(
  path.join(runtime, "playwright"),
);
const browser = await chromium.launch({
  headless: true,
  executablePath: path.join(
    runtime,
    "chrome-headless-shell-linux64",
    "chrome-headless-shell",
  ),
});
const ui = createServer();
try {
  ui.listen(0, "127.0.0.1");
  await once(ui, "listening");
  const uiPort = ui.address().port;
  const origin = "http://127.0.0.1:" + uiPort;
  ui.on(
    "request",
    createScenarioServer({
      uiPort,
      apiPort: Number(new URL(api).port),
      apiHost: "127.0.0.1",
      serviceName: "scenario-to-cloud",
      distDir: build,
      setupBeforeProxy(app) {
        app.get("/api/v1/preflight/capacity", (req, res, next) => {
          if (req.query.instance_id !== "43") return next();
          res.redirect(307, "/forbidden-forward");
        });
      },
    }),
  );
  for (const width of [390, 1366]) {
    const page = await browser.newPage({
      viewport: { width, height: 860 },
      serviceWorkers: "block",
    });
    page.setDefaultTimeout(6500);
    const errors = [];
    let requests = 0;
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", async (route) => {
      const req = route.request(),
        url = new URL(req.url());
      if (url.origin !== origin || req.method() !== "GET") {
        errors.push("unexpected request");
        return route.abort();
      }
      if (url.pathname === "/api/v1/preflight/capacity") {
        assert.equal(
          url.search,
          "?offer_id=website-verification&instance_id=" + (requests === 2 ? "43" : "42"),
        );
        assert.ok(!req.headers().authorization);
        requests++;
        assert.equal(
          req.headers()["x-vrooli-local-session"],
          requests === 1 ? undefined : token,
        );
        assert.ok(!req.headers().cookie);
        return route.continue();
      }
      if (url.pathname === "/forbidden-forward") {
        errors.push("followed a redirect with a local session");
        return route.abort();
      }
      assert.ok(!req.headers()["x-vrooli-local-session"]);
      if (url.pathname.endsWith("/health"))
        return route.fulfill({
          json: { status: "healthy", service: "scenario-to-cloud" },
        });
      return route.continue();
    });
    await page.goto(origin, { waitUntil: "networkidle" });
    assert.equal(requests, 0);
    const panel = page.getByRole("region", {
      name: "Website verification host",
    });
    const id = panel.getByLabel("Compute Manager instance ID");
    await id.fill("42");
    await id.press("Enter");
    await panel.getByText("Desktop session required").waitFor();
    // Synthetic desktop preload only. Both HTTP hops and the normal
    // same-origin browser request remain untouched.
    await page.evaluate((value) => {
      window.desktop = { auth: { getLocalSessionToken: async () => value } };
    }, token);
    await id.press("Enter");
    await panel.getByText("Ready for deployment review").waitFor();
    const times = await panel
      .locator("time")
      .evaluateAll((items) => items.map((el) => Date.parse(el.dateTime)));
    assert.equal(times.length, 2);
    assert.equal(times[1] - times[0], 120000);
    assert.equal(requests, 2);
    await id.fill("43");
    await id.press("Enter");
    await panel.getByText("Review unavailable").waitFor();
    assert.equal(requests, 3);
    assert.equal(new URL(page.url()).search, "");
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth),
      width,
    );
    const saved = await page.evaluate(() => [
      ...Object.values(localStorage),
      ...Object.values(sessionStorage),
    ]);
    assert.equal(
      saved.some((value) => value.includes(token)),
      false,
    );
    assert.deepEqual(errors, []);
    await page.close();
  }
  console.log("two authorized dashboard reads via the same-origin UI proxy");
} finally {
  ui.close();
  ui.closeAllConnections();
  await browser.close();
}
