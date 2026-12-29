#!/usr/bin/env node
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { assertConsumerParityProof, expectedViewport } from "./consumer-parity-contract.mjs";

const toolDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(toolDir, "../../..");
const plannerUI = path.join(repoRoot, "scenarios/personal-planner/ui");
const evidencePath = process.env.PARITY_EVIDENCE_PATH
  ?? path.join(os.homedir(), ".vrooli/research/topics/experience-engineering/work/EX15/evidence/personal-planner-button-parity-20261208.json");
const previewBase = process.env.RCL_PREVIEW_BASE ?? "http://127.0.0.1:17193";
const plannerBase = process.env.PERSONAL_PLANNER_BASE ?? "http://127.0.0.1:20003";
const expectedComponent = "react-component-library:Button@2.2.17";
const sourceFiles = [
  "scenarios/react-component-library/library/components/Button/versions/2.2.17/Button.tsx",
  "scenarios/react-component-library/library/components/Button/versions/2.2.17/story.json",
  "scenarios/react-component-library/api/handlers/preview/static.go",
  "scenarios/react-component-library/api/handlers/preview/static_styles.go",
  "scenarios/personal-planner/ui/src/design-tokens.css",
  "scenarios/personal-planner/ui/src/styles.css",
  "scenarios/personal-planner/ui/src/main.tsx",
  "scenarios/personal-planner/ui/src/theme/ThemeProvider.tsx",
  "scenarios/personal-planner/ui/src/pages/DashboardPage.tsx",
  "packages/react-component-library/dist/exports/BaseStyles/1.js",
  "scenarios/react-component-library/library/foundations/BaseStyles/versions/1.3.3/BaseStyles.ts",
];
const tokenNames = [
  "--color-background", "--color-surface", "--color-surface-muted", "--color-surface-raised",
  "--color-foreground", "--color-muted-foreground", "--color-border", "--color-primary",
  "--color-primary-foreground", "--color-accent", "--color-danger", "--color-warning", "--color-focus",
];
const styleNames = ["backgroundColor", "color", "borderColor", "borderRadius", "fontSize", "fontFamily", "fontWeight", "minHeight", "paddingBlockStart", "paddingInlineStart"];

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

function fileHash(relativePath) {
  return sha256(fs.readFileSync(path.join(repoRoot, relativePath)));
}

function browserPackage() {
  const require = createRequire(import.meta.url);
  try {
    return require("playwright");
  } catch {
    const store = path.join(repoRoot, "node_modules/.pnpm");
    const candidates = fs.readdirSync(store).filter((entry) => /^playwright@[^/]+$/.test(entry)).sort().reverse();
    for (const entry of candidates) {
      const target = path.join(store, entry, "node_modules/playwright");
      if (fs.existsSync(target)) return require(target);
    }
    throw new Error("Playwright was not found; install the repository browser tooling before capture");
  }
}

function consumerCssBundles() {
  const assetsDir = path.join(plannerUI, "dist/assets");
  const paths = fs.readdirSync(assetsDir).filter((name) => name.endsWith(".css")).sort();
  assert.ok(paths.length > 0, "Personal Planner has no built CSS assets; run make -C scenarios/personal-planner build");
  return paths.map((name) => {
    const absolute = path.join(assetsDir, name);
    return { path: path.relative(repoRoot, absolute), sha256: sha256(fs.readFileSync(absolute)) };
  });
}

async function trackResources(page) {
  const pending = new Set();
  const resources = [];
  page.on("response", (response) => {
    const promise = (async () => {
      const contentType = response.headers()["content-type"] ?? "";
      if (!/(javascript|ecmascript|css|text\/html)/i.test(contentType)) return;
      try {
        const body = await response.body();
        resources.push({ url: response.url(), status: response.status(), contentType, sha256: sha256(body) });
      } catch {
        // Aborted/streamed responses are represented by the interaction record or omitted.
      }
    })().finally(() => pending.delete(promise));
    pending.add(promise);
  });
  return {
    resources,
    async settle() { await Promise.allSettled([...pending]); },
  };
}

async function captureSide(browser, { scheme, device, context, adapted = false }) {
  const viewport = expectedViewport(device);
  const page = await browser.newPage({ viewport });
  const pageErrors = [];
  const mutationRequests = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));
  page.on("request", (request) => {
    if (context === "planner" && request.method() !== "GET" && request.method() !== "HEAD") mutationRequests.push(request.url());
  });
  const resourceTracker = await trackResources(page);
  const theme = scheme === "day" ? "light" : "dark";
  const url = context === "preview"
    ? `${previewBase}/preview/react-component-library:Button/harness.html?story=variant-secondary&version=2.2.17&consumer=personal-planner&kit=none&theme=${theme}${adapted ? "&context=personal-planner-task-actions" : ""}`
    : `${plannerBase}/?appearance=${scheme}`;
  const response = await page.goto(url, { waitUntil: "networkidle", timeout: 45000 });
  assert.equal(response?.status(), 200, `${context} served route returned ${response?.status()}`);

  const button = page.locator('[data-rcl-button][data-control-variant="secondary"]');
  await button.first().waitFor({ state: "visible", timeout: 15000 });
  assert.equal(await button.count(), 1, `${context} should expose exactly one secondary Button in this case`);
  const buttonInfo = await button.evaluate((element, names) => {
    const style = getComputedStyle(element);
    const rect = element.getBoundingClientRect();
    const computed = Object.fromEntries(names.map((name) => [name, style[name]]));
    return {
      label: element.innerText.trim(),
      variant: element.getAttribute("data-control-variant"),
      shape: element.getAttribute("data-control-shape"),
      className: element.className,
      consumerContext: element.closest(".task-actions")?.getAttribute("data-consumer-context") ?? (element.closest(".task-actions") ? "personal-planner-task-actions" : null),
      layoutClass: element.closest(".mobile-next-step-bar, .next-card")?.classList.contains("mobile-next-step-bar") ? "mobile-next-step-bar" : element.closest(".next-card") ? "next-card" : null,
      computed,
      box: { x: rect.x, y: rect.y, width: rect.width, height: rect.height },
    };
  }, styleNames);
  const tokens = await page.evaluate((names) => Object.fromEntries(names.map((name) => [name, getComputedStyle(document.documentElement).getPropertyValue(name).trim()])), tokenNames);

  await button.evaluate((element) => {
    window.__consumerParityClicks = 0;
    element.addEventListener("click", () => { window.__consumerParityClicks += 1; });
    element.focus();
  });
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  const keyboardFocus = await button.evaluate((element) => ({
    focused: document.activeElement === element && element.matches(":focus-visible"),
    outline: getComputedStyle(element).outline,
  }));
  const requestCountBeforeActivation = mutationRequests.length;
  await page.keyboard.press("Enter");
  if (context === "planner") await page.getByRole("dialog").waitFor({ state: "visible", timeout: 10000 });
  const dialogOpened = context === "planner" ? (await page.getByRole("dialog").count()) > 0 : false;
  const mutationRequestsDuringActivation = mutationRequests.slice(requestCountBeforeActivation);
  const interaction = await button.evaluate((element) => ({
    keyboardFocused: true,
    keyboardActivated: window.__consumerParityClicks > 0,
    clickCount: window.__consumerParityClicks,
    disabledAfterActivation: element.disabled,
    dialogOpened: false,
  }));
  interaction.mutationRequests = mutationRequestsDuringActivation.length;
  if (context === "planner") {
    interaction.dialogOpened = dialogOpened;
  }
  interaction.keyboardFocused = keyboardFocus.focused;
  buttonInfo.focusOutline = keyboardFocus.outline;
  buttonInfo.tokens = tokens;
  await resourceTracker.settle();
  const result = {
    route: context === "preview"
      ? { url, consumer: "personal-planner", kit: "none", theme, context: adapted ? "personal-planner-task-actions" : "base", status: response.status() }
      : { url, appearance: scheme, status: response.status() },
    button: buttonInfo,
    interaction,
    pageErrors,
    mutationRequestsDuringActivation,
    resources: resourceTracker.resources,
  };
  await page.close();
  return result;
}

async function main() {
  const { chromium } = browserPackage();
  const browser = await chromium.launch({
    headless: true,
    ...(process.env.CHROME_EXECUTABLE ? { executablePath: process.env.CHROME_EXECUTABLE } : {}),
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
  });
  const sourceHashes = Object.fromEntries(sourceFiles.map((file) => [file, fileHash(file)]));
  const [rclHealthResponse, plannerHealthResponse] = await Promise.all([
    fetch(`${previewBase}/health`),
    fetch("http://127.0.0.1:17604/health"),
  ]);
  assert.equal(rclHealthResponse.status, 200, "RCL API health route must serve the preview build identity");
  assert.equal(plannerHealthResponse.status, 200, "Personal Planner API health route must serve the consumer build identity");
  const [rclHealth, plannerHealth] = await Promise.all([rclHealthResponse.json(), plannerHealthResponse.json()]);
  const proof = {
    schema: "rcl-consumer-token-parity/v1",
    generatedAt: new Date().toISOString(),
    consumer: "personal-planner",
    component: expectedComponent,
    variant: "secondary",
    consumerContext: {
      id: "personal-planner-task-actions",
      selector: ".task-actions button",
      className: "quiet-action",
      ownerOverrides: [
        { selector: ".task-actions button", declarations: ["min-height: 3.2rem", "border-radius: 10px", "font: inherit", "font-family: Georgia, serif", "font-size: 1.1rem"] },
        { selector: ".primary-action, .quiet-action", declarations: ["min-block-size: 44px", "padding: .65rem 1rem", "border-radius: .65rem"] },
      ],
      source: "scenarios/personal-planner/ui/src/styles.css",
    },
    interactionScope: {
      claim: "style-and-token-parity-with-separate-interaction-observations",
      fullInteractionParity: false,
      rclPreview: "The Button story verifies keyboard focus and native activation only; it does not include Personal Planner's business callback or dialog behavior.",
      personalPlannerConsumer: "The real task action verifies keyboard focus and activation by opening its existing dialog without sending a mutation request.",
    },
    browser: { name: "Chromium", version: browser.version(), executable: process.env.CHROME_EXECUTABLE ?? "Playwright default" },
    servedBuilds: {
      reactComponentLibrary: { healthUrl: `${previewBase}/health`, identity: rclHealth.build_identity },
      personalPlanner: { healthUrl: "http://127.0.0.1:17604/health", identity: plannerHealth.build_identity },
    },
    sourceHashes,
    consumerCssBundles: consumerCssBundles(),
    tokenNames,
    cases: [],
  };
  try {
    for (const scheme of ["day", "night"]) {
      for (const device of ["phone", "tablet", "desktop"]) {
        const previewBase = await captureSide(browser, { scheme, device, context: "preview" });
        const preview = await captureSide(browser, { scheme, device, context: "preview", adapted: true });
        const planner = await captureSide(browser, { scheme, device, context: "planner" });
        proof.cases.push({ scheme, device, viewport: expectedViewport(device), previewBase, preview, planner });
      }
    }
  } finally {
    await browser.close();
  }
  fs.mkdirSync(path.dirname(evidencePath), { recursive: true });
  fs.writeFileSync(evidencePath, `${JSON.stringify(proof, null, 2)}\n`);
  assertConsumerParityProof(proof);
  process.stdout.write(`${evidencePath}\n`);
}

main().catch((error) => {
  process.stderr.write(`${error.stack ?? error}\n`);
  process.exitCode = 1;
});
