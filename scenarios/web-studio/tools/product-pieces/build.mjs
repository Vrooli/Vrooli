#!/usr/bin/env node
// Compile a scenario's own React components into a file any page can mount.
//
//   node build.mjs --scenario system-monitor --entry vega.tsx --out dist [--name vega]
//
// --sources FILE also writes the repository files the build read, with their hashes, so a page
// can tell when the product has changed since its pieces were built.
//
// --keep REGEX keeps on-demand modules whose import path matches (all others from packages are left out).
//
// The entry exports a map of pieces: `export default { dial: DialPiece }`. It imports the
// scenario's components through `@app/…` (the scenario's ui/src) and passes them sample data.
// Output: NAME.js, NAME.css, NAME.fonts.css and their assets. See README.md.
import { createHash } from "node:crypto";
import { createRequire } from "node:module";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { splitFonts, scopeSelectors } from "./scope-css.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "../../../..");
const arg = (name, fallback) => { const i = process.argv.indexOf("--" + name); return i < 0 ? fallback : process.argv[i + 1]; };
const scenario = arg("scenario"), entry = arg("entry") && path.resolve(arg("entry")), out = path.resolve(arg("out", "dist")), sources = path.resolve(arg("sources", "sources.json"));
if (!scenario || !entry || !existsSync(entry)) { console.error("usage: build.mjs --scenario NAME --entry FILE.tsx [--out DIR] [--name NAME]"); process.exit(2); }
const name = arg("name", path.basename(entry).replace(/\.\w+$/, ""));
const ui = path.join(root, "scenarios", scenario, "ui");
const need = createRequire(path.join(ui, "package.json"));
const load = async id => import(pathToFileURL(need.resolve(id)).href);
process.chdir(ui); // Tailwind and PostCSS read their config from here.
const vite = await import(pathToFileURL(path.join(ui, "node_modules/vite/dist/node/index.js")).href);
const react = (await load("@vitejs/plugin-react")).default;

const runtime = path.join(here, "runtime.tsx");
const outside = file => file && !file.startsWith(ui) && (file.startsWith(path.dirname(entry)) || file.startsWith(here));
const binaries = new Map();

// A page that shows one message does not need the PDF, diagram and spreadsheet engines behind it.
// Code a package loads on demand is left out; what the scenario itself loads on demand stays.
const left = new Set(), keep = arg("keep") && new RegExp(arg("keep"));
const read = new Set();
const plugins = [
  {
    name: "list-sources",
    generateBundle() {
      for (const id of this.getModuleIds()) {
        const file = id.split("?")[0];
        if (path.isAbsolute(file) && file.startsWith(root + path.sep) && !file.includes("/node_modules/") && existsSync(file)) read.add(file);
      }
    },
  },
  {
    name: "leave-out-on-demand-engines", enforce: "pre",
    async resolveDynamicImport(specifier, importer) {
      if (importer.startsWith(path.join(ui, "src")) || outside(importer) || typeof specifier !== "string" || keep?.test(specifier)) return null;
      left.add(specifier);
      return "\0left-out";
    },
    resolveId: id => id === "\0left-out" ? id : null,
    load: id => id === "\0left-out" ? "export const leftOut = true;" : null,
  },
  {
    // Entries live outside the scenario. Their package imports must still mean the scenario's copies.
    name: "resolve-as-scenario", enforce: "pre",
    async resolveId(id, importer, options) {
      if (id === "virtual:piece-entry") return "\0piece-entry.tsx";
      if (importer?.startsWith("\0piece-entry") || !outside(importer?.split("?")[0]) || /^[./\0]|^@app\//.test(id) || path.isAbsolute(id)) return null;
      return this.resolve(id, path.join(ui, "src/main.tsx"), { ...options, skipSelf: true });
    },
    load(id) {
      if (id !== "\0piece-entry.tsx") return null;
      return `import pieces from ${JSON.stringify(entry)}; import { register } from ${JSON.stringify(runtime)}; register(${JSON.stringify(name)}, pieces);`;
    },
  },
  {
    // Review pages may not use the network. Ship binary files as scripts and answer fetch from them.
    name: "binaries-as-scripts", enforce: "pre",
    async load(id) {
      if (!/\.(wasm|riv)\?url$/.test(id)) return null;
      const file = id.replace(/\?url$/, ""), key = path.basename(file);
      binaries.set(key, readFileSync(file).toString("base64"));
      return `export default ${JSON.stringify("piece-binary:" + key)}`;
    },
  },
  {
    // `/public/logo.svg` is a server path. A piece carries the file itself.
    name: "inline-public-files", enforce: "pre",
    transform(code, id) {
      if (!id.startsWith(path.join(ui, "src")) || !code.includes('"/')) return null;
      const next = code.replace(/"(\/[\w./-]+\.(svg|png|webp))"/g, (whole, url, type) => {
        const file = path.join(ui, "public", url);
        return existsSync(file) ? JSON.stringify(`data:image/${type === "svg" ? "svg+xml" : type};base64,${readFileSync(file).toString("base64")}`) : whole;
      });
      return next === code ? null : { code: next, map: null };
    },
  },
  {
    // A sandboxed page has no origin, so the shared API helper would build unusable addresses.
    name: "give-requests-an-address", enforce: "pre",
    transform: (code, id) => /\/api-base\//.test(id) && /\bwin\??\.location\b/.test(code) ? { code: code.replace(/\bwin\??\.location\b/g, "__pieceLocation"), map: null } : null,
  },
  react(),
];
// Reuse only the scenario's build plugins that its components cannot compile without.
for (const extra of (arg("plugins", "") || "").split(",").filter(Boolean)) {
  const [spec, exported = "default"] = extra.split("#");
  const file = spec.startsWith("./") ? path.join(ui, spec) : need.resolve(spec);
  plugins.push((await import(pathToFileURL(file).href))[exported]());
}

const aliases = [{ find: /^@app\//, replacement: path.join(ui, "src") + "/" }];
if (arg("at-src") !== undefined) aliases.push({ find: /^@\//, replacement: path.join(ui, "src") + "/" });
if (existsSync(path.join(ui, "scripts/proto-resolve.mjs"))) aliases.push({ find: "@vrooli/proto-types", replacement: path.join(root, "packages/proto/gen/typescript") });

const fail = error => { console.error(`Could not build ${name}: ${String(error.message).slice(0, 700)}`); process.exit(1); };
// Classes used only by the entry must exist in the stylesheet too.
const tailwindConfig = ["tailwind.config.ts", "tailwind.config.js", "tailwind.config.cjs"].map(f => path.join(ui, f)).find(existsSync);
let css;
if (tailwindConfig) {
  const { config } = await vite.loadConfigFromFile({ command: "build", mode: "production" }, tailwindConfig, ui);
  const files = Array.isArray(config.content) ? config.content : config.content?.files ?? [];
  const content = [...files, path.join(path.dirname(entry), "*.tsx")];
  const tailwind = (await load("tailwindcss")).default;
  css = { postcss: { plugins: [tailwind({ ...config, content: Array.isArray(config.content) ? content : { ...config.content, files: content } })] } };
}
const result = await vite.build({
  configFile: false, css, root: ui, base: "./", publicDir: false, logLevel: "warn", plugins,
  resolve: { alias: aliases, dedupe: ["react", "react-dom", "react-router-dom", "lucide-react", "@bufbuild/protobuf"] },
  esbuild: { supported: { "top-level-await": true } },
  // The sandbox has no storage and no network. Pieces get stand-ins that never leave the page.
  define: { "window.location.origin": "__pieceLocation.origin", "process.env.NODE_ENV": '"production"', "process.env": "{}", localStorage: "__pieceStore", sessionStorage: "__pieceStore", "window.localStorage": "__pieceStore", "window.sessionStorage": "__pieceStore", fetch: "__pieceFetch", "window.fetch": "__pieceFetch", "globalThis.fetch": "__pieceFetch" },
  build: {
    write: false, cssCodeSplit: false, assetsInlineLimit: 2048, target: "es2022", chunkSizeWarningLimit: 9999, modulePreload: false,
    rollupOptions: { input: "virtual:piece-entry", output: { format: "iife", inlineDynamicImports: true, entryFileNames: name + ".js", assetFileNames: name + "-assets/[name]-[hash][extname]" } },
  },
}).catch(fail);
mkdirSync(path.join(out, name + "-assets"), { recursive: true });
const sizes = [];
const save = (file, body) => { const target = path.join(out, file); mkdirSync(path.dirname(target), { recursive: true }); writeFileSync(target, body); sizes.push(`${file} ${Math.round(Buffer.byteLength(body) / 1024)} KB`); };
let sheet = "";
for (const item of (Array.isArray(result) ? result : [result]).flatMap(r => r.output)) {
  if (item.type === "chunk") save(item.fileName, readFileSync(path.join(here, "sandbox.js"), "utf8") + item.code);
  else if (item.fileName.endsWith(".css")) sheet += String(item.source).replaceAll(name + "-assets/", "./" + name + "-assets/").replaceAll("././", "./").replace(/url\((["']?)\.?\/?([\w.-]+-[\w-]+\.(?:woff2|webp|png|svg))/g, `url($1./${name}-assets/$2`);
  else save(item.fileName, item.source);
}
const { fonts, rest } = splitFonts(sheet);
save(name + ".css", scopeSelectors(rest));
save(name + ".fonts.css", fonts);
for (const [key, data] of binaries) save(`${name}-assets/${key}.js`, `(window.__pieceBinaries??={})[${JSON.stringify(key)}]=${JSON.stringify(data)}`);
if (arg("sources")) {
  const hash = file => createHash("sha256").update(readFileSync(file)).digest("hex").slice(0, 16);
  writeFileSync(sources, JSON.stringify(Object.fromEntries([...read].sort().map(file => [path.relative(root, file), hash(file)])), null, 1) + "\n");
}
console.log(sizes.join("\n"));
if (left.size) console.log(`left out: ${[...left].map(s => path.basename(s)).join(", ").slice(0, 400)}`);
