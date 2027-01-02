#!/usr/bin/env node
// The live demos on the public pages are the products' own components, compiled from their source.
//
//   node scripts/product-pieces.mjs            what has changed in each product since its demos were built (exit 1 if any)
//   node scripts/product-pieces.mjs --write [aquila vega worlds]   rebuild them
//
// Sources: ui/pieces. Output: ui/public/pieces/NAME-HASH, which is immutable, plus
// night/pieces.json (which folder is live) and ui/pieces/sources.json (what it was built from).
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const scenario = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repository = path.resolve(scenario, "../..");
const entries = path.join(scenario, "ui/pieces"), published = path.join(scenario, "ui/public/pieces");
const manifestFile = path.join(scenario, "ui/src/surfaces/public-landing/night/pieces.json"), sourcesFile = path.join(entries, "sources.json");
const builder = path.join(repository, "scenarios/web-studio/tools/product-pieces/build.mjs");

const PRODUCTS = {
  aquila: ["web-console", "--keep", "MarkdownPreview|CsvPreview|DiffPreview|TextRenderers", "--plugins", "./scripts/vite-plugin-strings-codegen.mjs,@vrooli/file-viewer/vite#fileViewer"],
  vega: ["system-monitor"],
  worlds: ["prompt-manager", "--at-src", "1"],
};

const json = (file, fallback) => existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : fallback;
const digest = body => createHash("sha256").update(body).digest("hex").slice(0, 16);
const files = folder => readdirSync(folder, { recursive: true, withFileTypes: true }).filter(entry => entry.isFile()).map(entry => path.relative(folder, path.join(entry.parentPath, entry.name))).sort();

/** The files that differ from the ones each product's demos were built from. */
function changes(sources) {
  return Object.keys(PRODUCTS).map(product => ({
    product,
    changed: sources[product] ? Object.entries(sources[product]).filter(([file, hash]) => { const at = path.join(repository, file); return !existsSync(at) || digest(readFileSync(at)) !== hash; }).map(([file]) => file) : ["never built"],
  }));
}

function build(product, folder) {
  const [name, ...options] = PRODUCTS[product];
  return new Promise((resolve, reject) => {
    const run = spawn(process.execPath, [builder, "--scenario", name, "--entry", path.join(entries, `${product}.tsx`), "--out", path.join(folder, product), "--sources", path.join(folder, `${product}.json`), ...options], { stdio: ["ignore", "pipe", "pipe"] });
    let said = "";
    for (const stream of [run.stdout, run.stderr]) stream.on("data", chunk => { said += String(chunk); });
    run.on("error", reject);
    run.on("close", code => { if (code === 0) resolve(); else reject(new Error(`${product}: ${said.slice(-1500)}`)); });
  });
}

/** Leaves out assets no script or stylesheet mentions. */
function shipped(folder) {
  const all = files(folder), code = all.filter(file => !file.includes("/")).map(file => readFileSync(path.join(folder, file), "utf8")).join("\n");
  return all.filter(file => !file.includes("/") || code.includes(path.basename(file)) || code.includes(path.basename(file, ".js")));
}

if (process.argv.includes("--write")) {
  const wanted = process.argv.slice(2).filter(word => word in PRODUCTS), names = wanted.length ? wanted : Object.keys(PRODUCTS);
  const work = mkdtempSync(path.join(tmpdir(), "product-pieces-"));
  try {
    await Promise.all(names.map(product => build(product, work)));
    const manifest = json(manifestFile, { products: {} }), sources = json(sourcesFile, {});
    for (const product of names) {
      const from = path.join(work, product), list = shipped(from);
      const folder = `${product}-${digest(list.map(file => file + digest(readFileSync(path.join(from, file)))).join())}`;
      mkdirSync(published, { recursive: true });
      for (const old of readdirSync(published)) if (old.startsWith(`${product}-`) && old !== folder) rmSync(path.join(published, old), { recursive: true });
      for (const file of list) cpSync(path.join(from, file), path.join(published, folder, file));
      manifest.products[product] = { folder };
      sources[product] = json(path.join(work, `${product}.json`), {});
      console.log(`${product}: ${folder}, ${(list.reduce((sum, file) => sum + readFileSync(path.join(from, file)).length, 0) / 1e6).toFixed(1)} MB from ${Object.keys(sources[product]).length} source files`);
    }
    manifest.products = Object.fromEntries(Object.keys(PRODUCTS).filter(product => manifest.products[product]).map(product => [product, manifest.products[product]]));
    writeFileSync(manifestFile, `${JSON.stringify(manifest, null, 2)}\n`);
    writeFileSync(sourcesFile, `${JSON.stringify(sources, null, 1)}\n`);
  } finally { rmSync(work, { recursive: true, force: true }); }
} else {
  const report = changes(json(sourcesFile, {}));
  const missing = Object.entries(json(manifestFile, { products: {} }).products).filter(([, { folder }]) => !existsSync(path.join(published, folder))).map(([product]) => product);
  for (const { product, changed } of report) console.log(changed.length ? `${product}: ${changed.length} source file${changed.length === 1 ? "" : "s"} changed\n  ${changed.slice(0, 12).join("\n  ")}` : `${product}: up to date`);
  for (const product of missing) console.log(`${product}: the published folder is missing`);
  if (missing.length || report.some(({ changed }) => changed.length)) { console.log("Rebuild with: node scripts/product-pieces.mjs --write"); process.exitCode = 1; }
}
