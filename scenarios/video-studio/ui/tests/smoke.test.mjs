import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const uiDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

test("built UI bundle exists and mounts the app root", () => {
  const indexPath = path.join(uiDir, "dist", "index.html");
  assert.ok(
    fs.existsSync(indexPath),
    "run `pnpm run build` before UI smoke test",
  );
  const html = fs.readFileSync(indexPath, "utf8");
  assert.match(html, /id="app"/);
  assert.match(html, /<title>Video Studio/);
});

test("UI server refuses to start without lifecycle ports", () => {
  const serverSource = fs.readFileSync(path.join(uiDir, "server.js"), "utf8");
  assert.match(serverSource, /UI_PORT is not set/);
  assert.match(serverSource, /API_PORT is not set/);
  assert.match(serverSource, /\/api\/v1\//);
  assert.match(serverSource, /\/kits\//);
});

test("built UI bundle includes the review desk controls, evidence and inputs panel", () => {
  const read = (name) =>
    fs.readFileSync(path.join(uiDir, "dist", name + ".js"), "utf8");
  const app = read("main");
  for (const panel of [
    "Feedback",
    "Inputs",
    "Results",
    "Layers",
    "Storyboard",
    "Covers",
    "Export",
  ])
    assert.ok(app.includes(panel));
  assert.match(read("feedback"), /video-markup/);
  assert.match(read("review"), /Save feedback/);
  assert.match(read("workspace"), /revision/);
});
