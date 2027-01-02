import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const cli = path.join(packageRoot, "bin/generation.mjs");
const run = (args) => execFileSync(process.execPath, [cli, ...args], { cwd: packageRoot, encoding: "utf8" });

test("catalog validates and is fresh", () => {
  run(["validate"]);
  run(["generate", "--check"]);
  const styles = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/styles.json"), "utf8"));
  const sourceStyles = ["cover", "illustration"].flatMap((role) =>
    JSON.parse(fs.readFileSync(path.join(packageRoot, `styles/${role}.json`), "utf8")).styles);
  assert.equal(styles.count, sourceStyles.length);
  assert.equal(styles.styles.length, sourceStyles.length);
  for (const role of ["cover", "illustration"]) {
    assert.equal(styles.styles.filter((row) => row.role === role).length, sourceStyles.filter((row) => row.role === role).length);
  }
});

test("routes expose image, programmatic, live-type and prose options with justifications", () => {
  const routes = JSON.parse(run(["routes", "list", "--json"]));
  const ids = new Set(routes.map((route) => route.id));
  for (const id of ["image-tools-ai", "programmatic-vector", "live-type-composition", "deterministic-ops", "prose-studio", "existing-asset"]) assert.ok(ids.has(id), id);
  for (const route of routes) {
    assert.ok(route.why && route.why.length > 20, route.id);
    assert.ok(route.default_when && route.default_when.length > 10, route.id);
  }
  const cover = JSON.parse(run(["routes", "choose", "--role", "book-cover"]));
  assert.equal(cover.variants, 3);
  assert.ok(cover.always.includes("live-type-composition"));
  const prose = JSON.parse(run(["routes", "choose", "--role", "book-prose"]));
  assert.ok(prose.prefer.includes("prose-studio"));
});

test("cover compose defaults to three distinct styles and deterministic seeded forms", () => {
  const first = JSON.parse(run(["compose", "--role", "cover", "--title", "A Place Out of the Rain", "--subject", "a child making room for a small moth", "--book-type", "picture-book", "--seed", "7", "--json"]));
  const second = JSON.parse(run(["compose", "--role", "cover", "--title", "A Place Out of the Rain", "--subject", "a child making room for a small moth", "--book-type", "picture-book", "--seed", "7", "--json"]));
  assert.equal(first.variants.length, 3);
  assert.equal(new Set(first.variants.map((row) => row.style_id)).size, 3);
  assert.deepEqual(first, second);
  for (const variant of first.variants) {
    assert.ok(variant.prompt.length > 80);
    assert.ok(variant.prompt.includes("no lettering"));
    assert.ok(["image-tools-ai", "programmatic-vector"].includes(variant.route.id));
    assert.ok(variant.post_routes.includes("live-type-composition"));
    assert.ok(variant.output.width_px % 16 === 0);
    assert.ok(Math.max(variant.output.width_px, variant.output.height_px) <= 1536);
  }
  const differentSeed = JSON.parse(run(["compose", "--role", "cover", "--title", "A Place Out of the Rain", "--subject", "a child making room for a small moth", "--book-type", "picture-book", "--seed", "8", "--json"]));
  assert.notDeepEqual(first.variants.map((v) => v.style_id), differentSeed.variants.map((v) => v.style_id));
});

test("form axes can be pinned while other axes randomize, and vector styles choose programmatic route", () => {
  const result = JSON.parse(run(["compose", "--role", "cover", "--style", "botanical-herbarium-cover", "--title", "Field Notes", "--subject", "a quiet woodland", "--seed", "3", "--set", "palette=cool-apothecary", "--keep-defaults", "--json"]));
  assert.equal(result.variants.length, 1);
  const variant = result.variants[0];
  assert.equal(variant.form.palette.option, "cool-apothecary");
  assert.equal(variant.form.palette.source, "set");
  assert.equal(variant.form.composition.source, "default");
  assert.equal(variant.route.id, "image-tools-ai");
  assert.ok(variant.image_tools.command.includes("book-art-cover"));

  const vector = JSON.parse(run(["compose", "--role", "cover", "--style", "swiss-editorial-cover", "--title", "Grid", "--subject", "a city", "--seed", "3", "--json"]));
  assert.equal(vector.variants[0].route.id, "programmatic-vector");
  const fallback = JSON.parse(run(["compose", "--role", "cover", "--style", "botanical-herbarium-cover", "--title", "Field Notes", "--subject", "a quiet woodland", "--available", "programmatic-vector,live-type-composition,deterministic-ops", "--json"]));
  assert.equal(fallback.variants[0].route.id, "programmatic-vector");
});

test("interactive web-book route and styles are data-driven and cover both layouts", () => {
  const routes = JSON.parse(run(["routes", "list", "--json"]));
  const ids = new Set(routes.map((route) => route.id));
  for (const id of ["interactive-web-book", "browser-print-pdf"]) assert.ok(ids.has(id), id);
  const choose = JSON.parse(run(["routes", "choose", "--role", "book-interactive"]));
  assert.ok(choose.prefer.includes("interactive-web-book"));
  assert.ok(choose.always.includes("browser-print-pdf"));
  assert.equal(choose.variants, 2);
  const styles = JSON.parse(run(["interactive", "list", "--json"]));
  assert.ok(styles.length >= 3);
  assert.ok(styles.some((style) => style.layout === "staged"));
  assert.ok(styles.some((style) => style.layout === "chapters"));
  for (const style of styles) {
    assert.ok(style.components.length > 0, style.id);
    assert.ok(style.quality_checks.length > 0, style.id);
    assert.ok(style.theme.paper && style.theme.accent, style.id);
    assert.ok(style.print.trim_width_in > 0, style.id);
    assert.equal(JSON.parse(run(["interactive", "get", style.id])).id, style.id);
  }
  assert.match(run(["interactive", "list"]), /cafe-roleplay-lesson/);
});

test("references generate deterministically for both roles", () => {
  const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "asset-generation-"));
  try {
    for (const role of ["cover", "illustration"]) {
      const out = path.join(scratch, role);
      run(["references", "generate", "--role", role, "--out", out]);
      assert.ok(fs.existsSync(path.join(out, "index.md")));
      const files = fs.readdirSync(path.join(out, "styles"));
      const source = JSON.parse(fs.readFileSync(path.join(packageRoot, `styles/${role}.json`), "utf8"));
      assert.equal(files.length, source.styles.length);
      run(["references", "generate", "--role", role, "--out", out, "--check"]);
    }
  } finally {
    fs.rmSync(scratch, { recursive: true, force: true });
  }
});

test("illustration spread prompts forbid book mockups and carry the placed spread box", () => {
  const result = JSON.parse(run(["compose", "--role", "illustration", "--style", "gouache-picturebook-illustration", "--title", "A Place Out of the Rain", "--subject", "a moth resting under a broad leaf", "--placement", "spread", "--trim-width-in", "8.5", "--trim-height-in", "8.5", "--seed", "11", "--json"]));
  const variant = result.variants[0];
  assert.equal(variant.output.placement, "spread");
  assert.match(variant.prompt, /full-bleed illustration/);
  assert.match(variant.prompt, /do not draw an open book/);
  assert.match(variant.negative, /open book/);
  assert.deepEqual(variant.output.print_box_in, { width: 17, height: 8.5 });
  assert.deepEqual([variant.output.width_px, variant.output.height_px], [1536, 768]);
});

test("every book-interiors template resolves compose directions, including family aliases", () => {
  const templates = fs.readdirSync(path.join(packageRoot, "../book-interiors/templates"))
    .filter((name) => name.endsWith(".json"))
    .map((name) => name.slice(0, -5))
    .sort();
  assert.equal(templates.length, 13);
  for (const template of templates) {
    const coverage = JSON.parse(run(["compose", "--role", "cover", "--title", "Probe", "--subject", "a clear test subject", "--book-type", template, "--count", "3", "--seed", "5", "--json"]));
    assert.equal(coverage.variants.length, 3, `cover styles for ${template}`);
    assert.equal(new Set(coverage.variants.map((row) => row.style_id)).size, 3, `distinct cover styles for ${template}`);
    for (const variant of coverage.variants) {
      assert.ok(variant.prompt.includes("no lettering"), template);
      assert.ok(variant.post_routes.includes("live-type-composition") || variant.route.id === "programmatic-vector", template);
    }
    const illustration = JSON.parse(run(["compose", "--role", "illustration", "--title", "Probe", "--subject", "a clear test subject", "--book-type", template, "--count", "1", "--seed", "5", "--json"]));
    assert.equal(illustration.variants.length, 1, `illustration styles for ${template}`);
  }
  const workbook = JSON.parse(run(["compose", "--role", "cover", "--style", "modern-workbook-cover", "--title", "Say It Clearly at Work", "--subject", "an adult workplace English workbook", "--book-type", "exercise-workbook", "--count", "1", "--seed", "9", "--json"]));
  assert.equal(workbook.variants[0].style_id, "modern-workbook-cover");
});
test("cover prompts are artwork-only and never ask the model to design cover typography", () => {
  const result = JSON.parse(run(["compose", "--role", "cover", "--title", "Clear Notes", "--subject", "a tidy desk with a yellow envelope and a clock", "--book-type", "exercise-workbook", "--count", "3", "--seed", "5", "--json"]));
  for (const variant of result.variants) {
    assert.match(variant.prompt, /^Standalone illustration artwork only/);
    assert.match(variant.prompt, /never a poster, mockup or typographic layout/);
    assert.match(variant.prompt, /Wordless illustration of a tidy desk/);
    assert.match(variant.prompt, /no lettering/i);
  }
  const coverStyles = JSON.parse(fs.readFileSync(path.join(packageRoot, "styles/cover.json"), "utf8")).styles;
  for (const style of coverStyles) {
    assert.doesNotMatch(style.prompt.template, /book cover art|book jacket|typographic field|title field/i, style.id);
  }
});
