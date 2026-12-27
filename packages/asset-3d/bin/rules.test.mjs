import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { readFileSync, writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";

const HERE = dirname(fileURLToPath(import.meta.url));
const REGISTRY = join(HERE, "registry.mjs");
const run = (...args) => execFileSync(process.execPath, [REGISTRY, ...args], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });

test("registry validates every route, target, style and batch and generated catalog is fresh", () => {
  const validated = run("validate");
  assert.match(validated, /routes, \d+ targets, \d+ styles, \d+ starter assets valid/);
  assert.match(run("generate", "--check"), /catalog up to date/);
});

test("routes cover image, text, program and mesh with honest commercial licenses and valid fallbacks", () => {
  const doc = JSON.parse(readFileSync(join(HERE, "..", "routes.json"), "utf8"));
  const byInput = Object.fromEntries(doc.routes.map((r) => [r.input, r]));
  for (const input of ["image", "text", "program", "mesh"]) {
    assert.ok(byInput[input], `missing route for ${input}`);
    assert.ok(doc.defaults[input].length > 0, `missing default for ${input}`);
  }
  const dust = doc.routes.find((r) => r.id === "dust-image-to-code");
  assert.equal(dust.license.model_weights, "CC-BY-NC-4.0");
  assert.equal(dust.license.commercial_use, "restricted");
  assert.match(dust.license.notes, /non-commercial/i);
  const tripo = doc.routes.find((r) => r.id === "triposr-image-to-mesh");
  assert.equal(tripo.license.commercial_use, "yes");
});

test("licence policy excludes restricted routes only when commercial is requested", () => {
  const local = JSON.parse(run("choose-route", "--input", "image"));
  assert.equal(local.selected.id, "dust-image-to-code");
  assert.deepEqual(local.candidates.map((r) => r.id), ["dust-image-to-code", "triposr-image-to-mesh"]);

  const commercial = JSON.parse(run("choose-route", "--input", "image", "--license-policy", "commercial"));
  assert.equal(commercial.selected.id, "triposr-image-to-mesh");
  assert.ok(commercial.candidates.every((r) => r.license.commercial_use === "yes"));

  const textCommercial = JSON.parse(run("choose-route", "--input", "text", "--license-policy", "commercial"));
  assert.equal(textCommercial.selected.id, "blender-procedural");

  let failed = false;
  try {
    run("choose-route", "--input", "image", "--route", "dust-image-to-code", "--license-policy", "commercial");
  } catch (error) {
    failed = /not allowed under --license-policy commercial/.test(String(error.stderr));
  }
  assert.ok(failed, "restricted route must be refused for commercial output");
});

test("seeded style compose is deterministic, varied and produces a complete prompt", () => {
  const dir = mkdtempSync(join(tmpdir(), "asset3d-style-"));
  const briefFile = join(dir, "brief.txt");
  writeFileSync(briefFile, "A round ceramic teapot\n\nTeapot\n\nA round body with a long curved spout and looped handle.");
  const a = JSON.parse(run("compose", "--brief-file", briefFile, "--style", "ceramic-studio-hero", "--seed", "7"));
  const b = JSON.parse(run("compose", "--brief-file", briefFile, "--style", "ceramic-studio-hero", "--seed", "7"));
  assert.deepEqual(a, b);
  assert.equal(a.style.id, "ceramic-studio-hero");
  assert.match(a.prompt, /round ceramic teapot/);
  assert.match(a.prompt, /no text or labels/i);
  assert.match(a.negative_prompt, /multiple objects/);
  assert.equal(a.largest_dimension_mm, 220);
  assert.equal(Object.keys(a.axes).length, 4);

  const cards = new Set();
  for (let seed = 1; seed <= 24; seed++) {
    const c = JSON.parse(run("compose", "--brief-file", briefFile, "--style", "ceramic-studio-hero", "--seed", String(seed)));
    cards.add(c.style_key);
  }
  assert.ok(cards.size >= 4, `seeded compose should vary style keys, got ${cards.size}`);
});

test("suit selection picks a compatible style and custom briefs work", () => {
  const card = JSON.parse(run("compose", "--brief", "A small precision bracket for an explainer", "--suit", "cad", "--seed", "3"));
  const cadStyles = new Set(["cad-drawing-sheet", "industrial-hard-surface"]);
  assert.ok(cadStyles.has(card.style.id), `expected a cad-compatible style, got ${card.style.id}`);
  const flat = JSON.parse(run("compose", "--brief", "A small precision bracket for an explainer", "--style", "cad-drawing-sheet", "--seed", "3"));
  assert.equal(flat.style.id, "cad-drawing-sheet");
  assert.equal(flat.form, "flat");
  assert.equal(flat.largest_dimension_mm, 160);
});

test("cross-technology targets cover blender, threejs, cpp, minecraft and roblox with honest limits", () => {
  const targets = JSON.parse(run("targets-for", "--ids", "blender,threejs,cpp,minecraft,roblox"));
  const ids = targets.map((t) => t.id);
  assert.deepEqual(ids, ["blender", "threejs", "cpp", "minecraft", "roblox"]);
  for (const t of targets) {
    assert.ok(t.outputs.length > 0);
    assert.ok(t.verification.length > 0);
    assert.ok(t.requires.verify_command.length > 0);
    assert.equal(t.status, "available");
  }
  const minecraft = targets.find((t) => t.id === "minecraft");
  assert.ok(minecraft.options.block_palette.length >= 20);
  assert.ok(targets.find((t) => t.id === "cpp").limits.join(" ").includes("decimated"));
});

test("starter batches have unique assets and valid style references", () => {
  const presets = JSON.parse(readFileSync(join(HERE, "..", "presets.json"), "utf8"));
  const styles = JSON.parse(readFileSync(join(HERE, "..", "styles.json"), "utf8"));
  const styleIds = new Set(styles.styles.map((s) => s.id));
  const ids = new Set();
  for (const batch of presets.batches) {
    for (const asset of batch.assets) {
      assert.ok(!ids.has(asset.id), `duplicate asset id ${asset.id}`);
      ids.add(asset.id);
      if (asset.style) assert.ok(styleIds.has(asset.style), `asset ${asset.id} references unknown style`);
      if (batch.default_style) assert.ok(styleIds.has(batch.default_style));
      assert.ok(asset.brief.split("\n").length >= 1);
    }
  }
  assert.ok(ids.size >= 12, `expected a useful starter catalog, got ${ids.size}`);
});
