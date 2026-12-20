import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const uiDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

test("built UI bundle exists and mounts the app root", () => {
  const indexPath = path.join(uiDir, "dist", "index.html");
  assert.ok(fs.existsSync(indexPath), "run `pnpm run build` before UI smoke test");
  const html = fs.readFileSync(indexPath, "utf8");
  assert.match(html, /id="root"/);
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
  const assetsDir = path.join(uiDir, "dist", "assets");
  const bundle = fs.readdirSync(assetsDir).filter((name) => name.endsWith(".js")).map((name) => fs.readFileSync(path.join(assetsDir, name), "utf8")).join("\n");
  assert.match(bundle, /What went into this version/);
  assert.match(bundle, /Mark in/);
  assert.match(bundle, /Verdict/);
  assert.match(bundle, /video-markup/);
  assert.match(bundle, /Attached to this feedback|attached to this feedback/);
  assert.match(bundle, /Send feedback/);
});
