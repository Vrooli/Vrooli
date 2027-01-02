#!/usr/bin/env node
// Data-driven 3D asset route, style, batch and transfer-target registry.
// Source records live beside this file; generated catalogs live in catalog/.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import crypto from "node:crypto";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const FILES = {
  routes: join(ROOT, "routes.json"),
  targets: join(ROOT, "targets.json"),
  styles: join(ROOT, "styles.json"),
  presets: join(ROOT, "presets.json"),
};
const CATALOG = join(ROOT, "catalog");
const KEBAB = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
const CI = {
  yes: true,
  restricted: false,
  no: false,
};
const INPUTS = new Set(["image", "text", "program", "mesh"]);
const TARGET_KINDS = new Set(["engine-native", "web", "code", "game-world", "interchange"]);
const STATUSES = new Set(["available", "supported", "planned", "retired"]);

function readJson(path) {
  return JSON.parse(readFileSync(path, "utf8"));
}
function load() {
  return {
    routes: readJson(FILES.routes),
    targets: readJson(FILES.targets),
    styles: readJson(FILES.styles),
    presets: readJson(FILES.presets),
  };
}

function addError(errors, where, message) {
  errors.push(`${where}: ${message}`);
}

function validateRoutes(errors, routes) {
  if (routes.schema_version !== 1) addError(errors, "routes.json", "schema_version must be 1");
  const list = routes.routes ?? [];
  if (!Array.isArray(list) || list.length < 2) addError(errors, "routes.json", "at least 2 routes required");
  const ids = new Set();
  const pr = new Map();
  for (const r of list) {
    const label = r.id ?? "?";
    if (!KEBAB.test(label ?? "")) addError(errors, `route ${label}`, "id must be kebab-case");
    if (ids.has(label)) addError(errors, `route ${label}`, "duplicate id");
    ids.add(label);
    for (const key of ["name", "owner", "default_when", "why"]) {
      if (typeof r[key] !== "string" || r[key].trim().length < (key === "name" || key === "owner" ? 1 : 10)) {
        addError(errors, `route ${label}`, `${key} must be a descriptive string`);
      }
    }
    if (!INPUTS.has(r.input)) addError(errors, `route ${label}`, `unknown input ${r.input}`);
    if (!Number.isFinite(r.default_priority)) addError(errors, `route ${label}`, "default_priority must be numeric");
    if (!Array.isArray(r.produces) || !r.produces.length) addError(errors, `route ${label}`, "produces must be non-empty");
    if (!Array.isArray(r.provenance) || !r.provenance.length) addError(errors, `route ${label}`, "provenance must be non-empty");
    if (!Array.isArray(r.quality_gates) || !r.quality_gates.length) addError(errors, `route ${label}`, "quality_gates must be non-empty");
    if (!r.license || typeof r.license !== "object") {
      addError(errors, `route ${label}`, "license object required");
    } else {
      if (!(r.license.commercial_use in CI)) addError(errors, `route ${label}`, "license.commercial_use must be yes|restricted|no");
      if (!r.license.model_weights || !r.license.notes) addError(errors, `route ${label}`, "license.model_weights and notes required");
      if (r.license.commercial_use !== "yes" && !/non-commercial|restricted/i.test(r.license.notes)) {
        addError(errors, `route ${label}`, "restricted license must state the commercial restriction in notes");
      }
    }
    if (!r.requires || !Array.isArray(r.requires.tools) || !r.requires.verify_command) {
      addError(errors, `route ${label}`, "requires.tools and requires.verify_command required");
    }
    if (!r.invocation || !r.invocation.backend || !r.invocation.tool || !r.invocation.command) {
      addError(errors, `route ${label}`, "invocation.backend/tool/command required");
    }
    if (!STATUSES.has(r.status ?? "available")) addError(errors, `route ${label}`, `unknown status ${r.status}`);
    pr.set(label, r);
  }
  for (const [id, r] of pr) {
    if (r.fallback_route != null && !pr.has(r.fallback_route)) {
      addError(errors, `route ${id}`, `fallback_route ${r.fallback_route} does not exist`);
    }
    if (r.fallback_route === id) addError(errors, `route ${id}`, "fallback_route cannot point to itself");
  }
  for (const [input, list] of Object.entries(routes.defaults ?? {})) {
    if (!INPUTS.has(input)) addError(errors, "routes.defaults", `unknown input ${input}`);
    for (const id of list ?? []) {
      if (!pr.has(id)) addError(errors, "routes.defaults", `${input} references unknown route ${id}`);
      // An explicitly declared fallback may consume the primary route's
      // output (for example, an authored program following text-to-code).
      else if (pr.get(id).input !== input && !list.slice(0, list.indexOf(id)).some(primary =>
        pr.get(primary)?.input === input && pr.get(primary)?.fallback_route === id
      )) addError(errors, "routes.defaults", `${input} default route ${id} has input ${pr.get(id).input}`);
    }
  }
  for (const r of pr.values()) {
    if (r.input === "image" || r.input === "text" || r.input === "program" || r.input === "mesh") {
      if (!(routes.defaults?.[r.input] ?? []).includes(r.id)) {
        addError(errors, `route ${r.id}`, `not listed in defaults.${r.input}`);
      }
    }
  }
}

function validateTargets(errors, targets) {
  if (targets.schema_version !== 1) addError(errors, "targets.json", "schema_version must be 1");
  const list = targets.targets ?? [];
  if (!Array.isArray(list) || list.length < 4) addError(errors, "targets.json", "at least 4 targets required");
  const ids = new Set();
  for (const t of list) {
    const label = t.id ?? "?";
    if (!KEBAB.test(label)) addError(errors, `target ${label}`, "id must be kebab-case");
    if (ids.has(label)) addError(errors, `target ${label}`, "duplicate id");
    ids.add(label);
    if (!t.name || !t.description || t.description.length < 10) addError(errors, `target ${label}`, "name and descriptive description required");
    if (!TARGET_KINDS.has(t.kind)) addError(errors, `target ${label}`, `unknown kind ${t.kind}`);
    for (const key of ["inputs", "outputs", "capabilities", "verification"]) {
      if (!Array.isArray(t[key]) || !t[key].length) addError(errors, `target ${label}`, `${key} must be non-empty`);
    }
    if (!Array.isArray(t.limits)) addError(errors, `target ${label}`, "limits must be an array (use [] when exact)");
    if (!t.requires || !Array.isArray(t.requires.tools) || !t.requires.verify_command) addError(errors, `target ${label}`, "requires.tools and verify_command required");
    if (!STATUSES.has(t.status)) addError(errors, `target ${label}`, `unknown status ${t.status}`);
    if (label === "minecraft") {
      const palette = t.options?.block_palette;
      if (!Array.isArray(palette) || palette.length < 8) addError(errors, `target ${label}`, "minecraft block_palette needs >= 8 blocks");
      for (const entry of palette ?? []) {
        if (!entry.id || !/^[a-z0-9_]+:[a-z0-9_]+$/.test(entry.id)) addError(errors, `target ${label}`, `invalid block id ${entry.id}`);
        if (!/^#[0-9a-fA-F]{6}$/.test(entry.hex ?? "")) addError(errors, `target ${label}`, `invalid block hex for ${entry.id}`);
      }
    }
  }
  for (const required of ["blender", "threejs", "cpp", "minecraft", "roblox"]) {
    if (!ids.has(required)) addError(errors, "targets.json", `required cross-technology target ${required} missing`);
  }
}

function validateStyles(errors, styles) {
  if (styles.schema_version !== 1) addError(errors, "styles.json", "schema_version must be 1");
  if (!styles.negative_prompt || styles.negative_prompt.length < 10) addError(errors, "styles.json", "negative_prompt required");
  const axes = styles.axes ?? {};
  for (const axis of ["viewpoint", "lighting", "material_finish", "ground"]) {
    if (!axes[axis] || Object.keys(axes[axis]).length < 2) addError(errors, "styles.json", `axis ${axis} needs >= 2 options`);
  }
  const list = styles.styles ?? [];
  if (!Array.isArray(list) || list.length < 2) addError(errors, "styles.json", "at least 2 styles required");
  const ids = new Set();
  for (const s of list) {
    const label = s.id ?? "?";
    if (!KEBAB.test(label)) addError(errors, `style ${label}`, "id must be kebab-case");
    if (ids.has(label)) addError(errors, `style ${label}`, "duplicate id");
    ids.add(label);
    if (!s.name || !s.description || !Array.isArray(s.suits) || !s.suits.length) addError(errors, `style ${label}`, "name/description/suits required");
    if (!["parts", "flat"].includes(s.form)) addError(errors, `style ${label}`, "form must be parts|flat");
    if (typeof s.joints !== "boolean") addError(errors, `style ${label}`, "joints must be boolean");
    if (!(s.default_largest_dimension_mm > 0)) addError(errors, `style ${label}`, "default_largest_dimension_mm must be positive");
    for (const [axis, choices] of Object.entries(s.axes ?? {})) {
      if (!axes[axis]) addError(errors, `style ${label}`, `unknown axis ${axis}`);
      if (!Array.isArray(choices) || !choices.length) addError(errors, `style ${label}`, `axes.${axis} must be non-empty`);
      for (const choice of choices ?? []) {
        if (!(axes[axis] ?? {})[choice]) addError(errors, `style ${label}`, `unknown ${axis} option ${choice}`);
      }
    }
    for (const axis of ["viewpoint", "lighting", "material_finish", "ground"]) {
      if (!(s.axes?.[axis]?.length)) addError(errors, `style ${label}`, `must declare at least one ${axis} option`);
    }
    if (!s.prompt_template?.includes("{brief}")) addError(errors, `style ${label}`, "prompt_template must include {brief}");
    for (const axis of ["viewpoint", "lighting", "material_finish", "ground"]) {
      if (!s.prompt_template?.includes(`{${axis}}`)) addError(errors, `style ${label}`, `prompt_template must include {${axis}}`);
    }
  }
}

function validatePresets(errors, presets, styles) {
  if (presets.schema_version !== 1) addError(errors, "presets.json", "schema_version must be 1");
  const styleIds = new Set((styles.styles ?? []).map((s) => s.id));
  const batchIds = new Set();
  const assetIds = new Set();
  if (!Array.isArray(presets.batches) || !presets.batches.length) addError(errors, "presets.json", "batches required");
  for (const batch of presets.batches ?? []) {
    const blabel = batch.id ?? "?";
    if (!KEBAB.test(blabel)) addError(errors, `batch ${blabel}`, "id must be kebab-case");
    if (batchIds.has(blabel)) addError(errors, `batch ${blabel}`, "duplicate batch id");
    batchIds.add(blabel);
    if (!batch.title || !batch.description) addError(errors, `batch ${blabel}`, "title and description required");
    if (batch.default_style && !styleIds.has(batch.default_style)) addError(errors, `batch ${blabel}`, `unknown default_style ${batch.default_style}`);
    if (!Array.isArray(batch.assets) || !batch.assets.length) addError(errors, `batch ${blabel}`, "assets required");
    for (const asset of batch.assets ?? []) {
      const alabel = asset.id ?? "?";
      if (!KEBAB.test(alabel)) addError(errors, `asset ${blabel}/${alabel}`, "id must be kebab-case");
      if (assetIds.has(alabel)) addError(errors, `asset ${blabel}/${alabel}`, "duplicate asset id across batches");
      assetIds.add(alabel);
      if (!asset.title || !asset.brief || asset.brief.length < 10) addError(errors, `asset ${blabel}/${alabel}`, "title and brief required");
      if (asset.style && !styleIds.has(asset.style)) addError(errors, `asset ${blabel}/${alabel}`, `unknown style ${asset.style}`);
      if (asset.largest_dimension_mm != null && !(asset.largest_dimension_mm > 0)) addError(errors, `asset ${blabel}/${alabel}`, "largest_dimension_mm must be positive");
    }
  }
}

function validateAll(doc) {
  const errors = [];
  validateRoutes(errors, doc.routes);
  validateTargets(errors, doc.targets);
  validateStyles(errors, doc.styles);
  validatePresets(errors, doc.presets, doc.styles);
  return errors;
}

function styleCard(stylesDoc, opts) {
  const seed = Number.isInteger(opts.seed) ? opts.seed : 1;
  const pool = (stylesDoc.styles ?? []).filter((s) => !opts.suit || (s.suits ?? []).includes(opts.suit));
  const candidates = opts.style
    ? (stylesDoc.styles ?? []).filter((s) => s.id === opts.style)
    : (pool.length ? pool : stylesDoc.styles ?? []);
  if (!candidates.length) throw new Error(opts.style ? `unknown style ${opts.style}` : `no style matches suit ${opts.suit}`);
  // Deterministic seeded choice; simple string hash keeps output stable across Node versions.
  const choose = (arr, salt) => {
    const digest = crypto.createHash("sha256").update(`${seed}|${salt}`).digest();
    return arr[digest.readUInt32BE(0) % arr.length];
  };
  const style = opts.style ? candidates[0] : choose(candidates, "style");
  const resolved = {};
  for (const axis of ["viewpoint", "lighting", "material_finish", "ground"]) {
    const options = style.axes?.[axis] ?? Object.keys(stylesDoc.axes?.[axis] ?? {});
    resolved[axis] = choose(options, `${style.id}|${axis}`);
  }
  const brief = (opts.brief ?? "").trim();
  if (!brief) throw new Error("brief is required");
  const prompt = style.prompt_template
    .replaceAll("{brief}", brief)
    .replaceAll("{viewpoint}", stylesDoc.axes.viewpoint[resolved.viewpoint])
    .replaceAll("{lighting}", stylesDoc.axes.lighting[resolved.lighting])
    .replaceAll("{material_finish}", stylesDoc.axes.material_finish[resolved.material_finish])
    .replaceAll("{ground}", stylesDoc.axes.ground[resolved.ground]);
  const largest = Number(opts.largestDimensionMm ?? style.default_largest_dimension_mm);
  const styleKey = [style.id, resolved.viewpoint, resolved.lighting, resolved.material_finish, resolved.ground].join("|");
  return {
    schema: "vrooli.asset-3d.style-card/v1",
    style: { id: style.id, name: style.name, description: style.description },
    seed,
    style_key: styleKey,
    form: opts.form ?? style.form,
    joints: opts.joints == null ? style.joints : Boolean(opts.joints),
    largest_dimension_mm: largest,
    axes: Object.fromEntries(Object.entries(resolved).map(([axis, id]) => [axis, { id, text: stylesDoc.axes[axis][id] }])),
    prompt,
    negative_prompt: stylesDoc.negative_prompt,
    source: "packages/asset-3d/styles.json",
  };
}

function routeSelection(doc, opts) {
  const policy = opts.licensePolicy ?? "local";
  const allowed = (r) => policy !== "commercial" || CI[r.license.commercial_use];
  const list = doc.routes.routes ?? [];
  if (opts.route) {
    const route = list.find((r) => r.id === opts.route);
    if (!route) throw new Error(`unknown route ${opts.route}`);
    if (!allowed(route)) throw new Error(`route ${route.id} is not allowed under --license-policy commercial (${route.license.model_weights})`);
    if (opts.input && route.input !== opts.input) throw new Error(`route ${route.id} takes ${route.input}, not ${opts.input}`);
    return { selected: route, candidates: [route], license_policy: policy };
  }
  const input = opts.input ?? "image";
  const ids = doc.routes.defaults?.[input] ?? [];
  const candidates = ids.map((id) => list.find((r) => r.id === id)).filter(Boolean).filter(allowed);
  if (!candidates.length) throw new Error(`no route available for input ${input} under license policy ${policy}`);
  return { selected: candidates[0], candidates, license_policy: policy };
}

function renderIndex(doc) {
  const lines = [
    "# Generated 3D asset registry",
    "",
    "Generated by `node packages/asset-3d/bin/registry.mjs generate`. Do not edit by hand.",
    "",
    "## Routes",
    "",
    "| Route | Input | License | Commercial | Fallback | Why |",
    "|---|---|---|---|---|---|",
    ...doc.routes.routes.map((r) => `| \`${r.id}\` | ${r.input} | ${r.license.model_weights} | ${r.license.commercial_use} | ${r.fallback_route ?? "—"} | ${r.why.replaceAll("|", "\\|")} |`),
    "",
    "## Transfer targets",
    "",
    "| Target | Kind | Outputs | Limits |",
    "|---|---|---|---|",
    ...doc.targets.targets.map((t) => `| \`${t.id}\` | ${t.kind} | ${t.outputs.join(", ")} | ${(t.limits.join(" ")).replaceAll("|", "\\|") || "—"} |`),
    "",
    "## Source-image styles",
    "",
    "| Style | Suits | Form | Prompt frame |",
    "|---|---|---|---|",
    ...doc.styles.styles.map((s) => `| \`${s.id}\` | ${s.suits.join(", ")} | ${s.form} | ${s.description.replaceAll("|", "\\|")} |`),
    "",
    "## Starter batches",
    "",
    "| Batch | Assets | Description |",
    "|---|---|---|",
    ...doc.presets.batches.map((b) => `| \`${b.id}\` | ${b.assets.length} | ${b.description.replaceAll("|", "\\|")} |`),
    "",
  ];
  return lines.join("\n");
}

function generateCatalog(doc, write = true) {
  const files = {
    "routes.json": JSON.stringify({ generated_from: "routes.json", ...doc.routes }, null, 2) + "\n",
    "targets.json": JSON.stringify({ generated_from: "targets.json", ...doc.targets }, null, 2) + "\n",
    "styles.json": JSON.stringify({ generated_from: "styles.json", ...doc.styles }, null, 2) + "\n",
    "presets.json": JSON.stringify({ generated_from: "presets.json", ...doc.presets }, null, 2) + "\n",
    "INDEX.md": renderIndex(doc),
  };
  const drift = [];
  for (const [name, content] of Object.entries(files)) {
    const path = join(CATALOG, name);
    if (!existsSync(path) || readFileSync(path, "utf8") !== content) {
      drift.push(name);
      if (write) {
        mkdirSync(CATALOG, { recursive: true });
        writeFileSync(path, content);
      }
    }
  }
  return drift;
}

function printJson(value) {
  process.stdout.write(JSON.stringify(value, null, 2) + "\n");
}

function parseArgs(args) {
  const out = { _: [] };
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (a.startsWith("--")) {
      const key = a.slice(2);
      const next = args[i + 1];
      if (next == null || next.startsWith("--")) out[key] = true;
      else {
        out[key] = next;
        i++;
      }
    } else out._.push(a);
  }
  return out;
}

function main() {
  const [cmd, ...rest] = process.argv.slice(2);
  const argv = parseArgs(rest);
  const doc = load();
  if (cmd === "validate") {
    const errors = validateAll(doc);
    if (errors.length) {
      for (const e of errors) console.error("ERROR:", e);
      process.exit(1);
    }
    console.log(`ok: ${doc.routes.routes.length} routes, ${doc.targets.targets.length} targets, ${doc.styles.styles.length} styles, ${doc.presets.batches.reduce((n, b) => n + b.assets.length, 0)} starter assets valid`);
    return;
  }
  if (cmd === "generate") {
    const errors = validateAll(doc);
    if (errors.length) {
      for (const e of errors) console.error("ERROR:", e);
      process.exit(1);
    }
    const check = Boolean(argv.check);
    const drift = generateCatalog(doc, !check);
    if (check && drift.length) {
      console.error("generated catalog drift:", drift.join(", "));
      process.exit(1);
    }
    console.log(check ? "catalog up to date" : `generated catalog (${drift.length} updated)`);
    return;
  }
  if (cmd === "compose") {
    const brief = argv["brief-file"] ? readFileSync(argv["brief-file"], "utf8") : argv.brief;
    const card = styleCard(doc.styles, {
      brief,
      style: argv.style,
      suit: argv.suit,
      seed: argv.seed != null ? Number(argv.seed) : 1,
      largestDimensionMm: argv["largest-dimension-mm"] != null ? Number(argv["largest-dimension-mm"]) : undefined,
      form: argv.form,
      joints: argv.joints === true ? true : argv.joints === false ? false : undefined,
    });
    printJson(card);
    return;
  }
  if (cmd === "choose-route") {
    const sel = routeSelection(doc, {
      input: argv.input,
      route: argv.route,
      licensePolicy: argv["license-policy"],
    });
    printJson(sel);
    return;
  }
  if (cmd === "list-targets" || cmd === "list-routes" || cmd === "list-styles" || cmd === "list-batches") {
    if (cmd === "list-targets") {
      for (const t of doc.targets.targets) console.log(`${t.id}\t${t.kind}\t${t.status}\t${t.name}`);
    } else if (cmd === "list-routes") {
      for (const r of doc.routes.routes) console.log(`${r.id}\t${r.input}\t${r.license.commercial_use}\t${r.name}`);
    } else if (cmd === "list-styles") {
      for (const s of doc.styles.styles) console.log(`${s.id}\t${s.suits.join(",")}\t${s.name}`);
    } else {
      for (const b of doc.presets.batches) console.log(`${b.id}\t${b.assets.length}\t${b.title}`);
    }
    return;
  }
  if (cmd === "show") {
    const id = argv._[0];
    const all = [
      ...doc.routes.routes.map((x) => ["route", x]),
      ...doc.targets.targets.map((x) => ["target", x]),
      ...doc.styles.styles.map((x) => ["style", x]),
      ...doc.presets.batches.map((x) => ["batch", x]),
      ...doc.presets.batches.flatMap((b) => b.assets.map((a) => ["asset", { ...a, batch: b.id }])),
    ];
    const hits = all.filter(([, x]) => x.id === id);
    if (!hits.length) {
      console.error(`unknown id ${id}`);
      process.exit(1);
    }
    printJson(Object.fromEntries(hits.map(([kind, value]) => [kind, value])));
    return;
  }
  if (cmd === "targets-for") {
    const ids = String(argv.ids ?? "").split(",").map((s) => s.trim()).filter(Boolean);
    const records = ids.map((id) => {
      const t = doc.targets.targets.find((x) => x.id === id);
      if (!t) throw new Error(`unknown target ${id}`);
      return t;
    });
    printJson(records);
    return;
  }
  console.error("usage: registry.mjs validate | generate [--check] | compose ... | choose-route ... | list-targets | list-routes | list-styles | list-batches | show <id> | targets-for --ids a,b");
  process.exit(2);
}

try {
  main();
} catch (error) {
  console.error(`Error: ${error.message}`);
  process.exit(1);
}
