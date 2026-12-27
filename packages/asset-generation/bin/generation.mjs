#!/usr/bin/env node
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(packageRoot, "../..");
const stylesDir = path.join(packageRoot, "styles");
const interactiveStylesPath = path.join(stylesDir, "interactive.json");
const routesPath = path.join(packageRoot, "routes.json");
const bookTypesPath = path.join(packageRoot, "book-types.json");
const bookInteriorsTemplatesDir = path.join(repoRoot, "packages/book-interiors/templates");
const catalogDir = path.join(packageRoot, "catalog");
const aestheticsDir = path.join(repoRoot, "templates/design/aesthetics");
const args = process.argv.slice(2);
const json = args.includes("--json");

function fail(message) {
  console.error(message);
  process.exit(2);
}

function readJson(filePath) {
  try {
    return JSON.parse(fs.readFileSync(filePath, "utf8"));
  } catch (error) {
    fail(`${path.relative(repoRoot, filePath)}: ${error.message}`);
  }
}

function sha256(value) {
  return crypto.createHash("sha256").update(value).digest("hex");
}

function loadStyles() {
  const styles = [];
  for (const file of fs.readdirSync(stylesDir).filter((name) => name.endsWith(".json") && name !== "interactive.json").sort()) {
    const filePath = path.join(stylesDir, file);
    const document = readJson(filePath);
    if (document.schema_version !== 1 || !Array.isArray(document.styles)) fail(`${file}: expected schema_version 1 and styles[]`);
    for (const style of document.styles) {
      if (style.role !== document.role) fail(`${file}: style ${style.id} role ${style.role} does not match file role ${document.role}`);
      styles.push({ ...style, _file: file });
    }
  }
  return styles.sort((a, b) => `${a.role}/${a.id}`.localeCompare(`${b.role}/${b.id}`));
}

function loadInteractiveStyles() {
  if (!fs.existsSync(interactiveStylesPath)) return [];
  const document = readJson(interactiveStylesPath);
  if (document.schema_version !== 1 || !Array.isArray(document.styles)) fail("styles/interactive.json: expected schema_version 1 and styles[]");
  return document.styles.map((style) => ({ ...style, _file: "interactive.json" }));
}

function validateInteractiveStyle(style, bookTypes) {
  const errors = [];
  const label = `interactive/${style.id || "?"}`;
  if (!/^[a-z][a-z0-9-]*$/.test(style.id || "")) errors.push(`${label}: invalid id`);
  if (style.role !== "interactive") errors.push(`${label}: role must be interactive`);
  for (const field of ["name", "summary"]) if (typeof style[field] !== "string" || !style[field].trim()) errors.push(`${label}: ${field} required`);
  if (!["staged", "chapters"].includes(style.layout)) errors.push(`${label}: layout must be staged or chapters`);
  if (!Array.isArray(style.book_types) || !style.book_types.length) errors.push(`${label}: book_types required`);
  for (const entry of style.book_types || []) {
    if (!bookTypes.known.has(entry) && !bookTypes.families.has(entry)) errors.push(`${label}: unknown book type ${entry}`);
  }
  for (const key of ["paper", "ink", "accent", "accent_soft", "serif", "sans", "mono"]) {
    if (typeof style.theme?.[key] !== "string" || !style.theme[key].trim()) errors.push(`${label}: theme.${key} required`);
  }
  for (const key of ["trim_width_in", "trim_height_in", "margin_pt", "body_font_pt", "display_font_pt"]) {
    if (!(Number(style.print?.[key]) > 0)) errors.push(`${label}: print.${key} must be a positive number`);
  }
  if (!Array.isArray(style.components) || !style.components.length) errors.push(`${label}: components required`);
  if (!Array.isArray(style.quality_checks) || !style.quality_checks.length) errors.push(`${label}: quality_checks required`);
  if (!Array.isArray(style.evidence) || !style.evidence.length) errors.push(`${label}: evidence required`);
  return errors;
}

function aestheticRecords() {
  const known = new Map();
  if (!fs.existsSync(aestheticsDir)) fail(`missing project aesthetics directory: ${aestheticsDir}`);
  for (const file of fs.readdirSync(aestheticsDir).filter((name) => name.endsWith(".json")).sort()) {
    const filePath = path.join(aestheticsDir, file);
    const raw = fs.readFileSync(filePath, "utf8");
    let document;
    try {
      document = JSON.parse(raw);
    } catch (error) {
      fail(`${file}: ${error.message}`);
    }
    const fileId = document.id || path.basename(file, ".json");
    const records = new Set((document.records || []).map((row) => row.id).filter(Boolean));
    known.set(fileId, { sha256: sha256(raw), records });
  }
  return known;
}


function bookTypeRegistry() {
  let knownTemplates;
  try {
    knownTemplates = fs.readdirSync(bookInteriorsTemplatesDir).filter((name) => name.endsWith(".json")).map((name) => name.slice(0, -5)).sort();
  } catch (error) {
    fail(`cannot read book-interiors templates: ${error.message}`);
  }
  if (!knownTemplates.length) fail("book-interiors templates directory is empty");
  const known = new Set(knownTemplates);
  const document = readJson(bookTypesPath);
  if (document.schema_version !== 1 || !document.families || typeof document.families !== "object") fail("book-types.json: expected schema_version 1 and families");
  const families = new Map();
  for (const [family, members] of Object.entries(document.families)) {
    if (!/^[a-z][a-z0-9-]*$/.test(family)) fail(`book-types.json: invalid family id ${family}`);
    if (!Array.isArray(members) || !members.length) fail(`book-types.json: family ${family} needs members`);
    for (const member of members) if (!known.has(member)) fail(`book-types.json: family ${family} references unknown template ${member}`);
    families.set(family, members);
  }
  return { known, families };
}

function expandBookType(id, registry) {
  const expanded = new Set([id]);
  if (registry.families.has(id)) for (const member of registry.families.get(id)) expanded.add(member);
  return expanded;
}

function styleMatchesBookType(style, bookType, registry) {
  if (!bookType) return true;
  const requested = expandBookType(bookType, registry);
  const knownRequest = registry.known.has(bookType) || registry.families.has(bookType);
  if (!knownRequest) fail(`unknown book type ${bookType}; known templates: ${[...registry.known].sort().join(", ")}; families: ${[...registry.families.keys()].sort().join(", ")}`);
  for (const entry of style.book_types || []) {
    for (const candidate of expandBookType(entry, registry)) if (requested.has(candidate)) return true;
  }
  return false;
}

function validateStyle(style, aesthetics, routeIds, bookTypes) {
  const errors = [];
  const label = `${style.role}/${style.id || "?"}`;
  if (!/^[a-z][a-z0-9-]*$/.test(style.id || "")) errors.push(`${label}: invalid id`);
  for (const field of ["name", "summary"]) if (typeof style[field] !== "string" || !style[field].trim()) errors.push(`${label}: ${field} required`);
  if (!["cover", "illustration"].includes(style.role)) errors.push(`${label}: invalid role`);
  if (!["raster", "vector", "either"].includes(style.medium)) errors.push(`${label}: invalid medium`);
  if (!Array.isArray(style.aesthetic_refs) || !style.aesthetic_refs.length) errors.push(`${label}: aesthetic_refs required`);
  for (const ref of style.aesthetic_refs || []) {
    const [fileId, recordId] = ref.split("#");
    const record = aesthetics.get(fileId);
    if (!record) errors.push(`${label}: unknown project aesthetic file ${fileId}`);
    else if (!recordId || !record.records.has(recordId)) errors.push(`${label}: unknown anonymous aesthetic record ${ref}`);
  }
  if (!Array.isArray(style.recommended_routes) || !style.recommended_routes.length) errors.push(`${label}: recommended_routes required`);
  for (const route of style.recommended_routes || []) if (!routeIds.has(route)) errors.push(`${label}: unknown route ${route}`);
  if (!style.image_tool_preset) errors.push(`${label}: image_tool_preset required`);
  if (style.book_types !== undefined) {
    if (!Array.isArray(style.book_types) || !style.book_types.length) errors.push(`${label}: book_types must be a non-empty array when present`);
    for (const entry of style.book_types || []) {
      if (!bookTypes.known.has(entry) && !bookTypes.families.has(entry)) errors.push(`${label}: unknown book type ${entry} (not a book-interiors template or book-types family)`);
    }
  }
  if (!style.prompt || typeof style.prompt.template !== "string" || typeof style.prompt.negative !== "string") errors.push(`${label}: prompt.template and prompt.negative required`);
  const axes = style.form?.axes;
  if (!axes || typeof axes !== "object" || !Object.keys(axes).length) errors.push(`${label}: form.axes required`);
  const axisNames = new Set(Object.keys(axes || {}));
  for (const [axis, spec] of Object.entries(axes || {})) {
    if (!spec || !Array.isArray(spec.options) || !spec.options.length) errors.push(`${label}: axis ${axis} needs options`);
    const ids = new Set();
    for (const option of spec.options || []) {
      if (typeof option.id !== "string" || !option.id || typeof option.prompt !== "string" || !option.prompt) errors.push(`${label}: axis ${axis} has invalid option`);
      if (ids.has(option.id)) errors.push(`${label}: axis ${axis} duplicate option ${option.id}`);
      ids.add(option.id);
    }
    if (!ids.has(spec.default)) errors.push(`${label}: axis ${axis} default ${spec.default} is not an option`);
  }
  const template = style.prompt?.template || "";
  if (!template.includes("{subject}")) errors.push(`${label}: prompt template must include {subject}`);
  for (const match of template.matchAll(/\{([a-z][a-z0-9_]*)\}/g)) {
    const token = match[1];
    if (token !== "subject" && !axisNames.has(token)) errors.push(`${label}: prompt placeholder {${token}} has no form axis or is unsupported`);
  }
  if (!Array.isArray(style.evidence) || !style.evidence.length) errors.push(`${label}: evidence required`);
  if (!Array.isArray(style.quality_checks) || !style.quality_checks.length) errors.push(`${label}: quality_checks required`);
  if (style.typography !== undefined) {
    if (!style.typography || typeof style.typography !== "object" || Array.isArray(style.typography)) errors.push(`${label}: typography must be an object`);
    else {
      if (style.typography.title_layout !== undefined && !["overlay", "plinth", "band"].includes(style.typography.title_layout)) errors.push(`${label}: typography.title_layout invalid`);
      if (style.typography.title_zone !== undefined && !["auto", "top", "middle", "bottom"].includes(style.typography.title_zone)) errors.push(`${label}: typography.title_zone invalid`);
      if (style.typography.title_scale !== undefined && !(Number(style.typography.title_scale) > 0)) errors.push(`${label}: typography.title_scale must be positive`);
    }
  }
  if (style.image_effects !== undefined) {
    if (!Array.isArray(style.image_effects) || style.image_effects.some((item) => typeof item !== "string" || !item.trim())) errors.push(`${label}: image_effects must be an array of non-empty strings`);
  }
  return errors.map((message) => `${style._file || style.role}: ${message}`);
}

function loadRoutes() {
  const document = readJson(routesPath);
  if (document.schema_version !== 1 || !Array.isArray(document.routes)) fail("routes.json: schema_version 1 and routes[] required");
  return document;
}

function collect() {
  const styles = loadStyles();
  const interactiveStyles = loadInteractiveStyles();
  const routines = loadRoutes();
  const aesthetics = aestheticRecords();
  const bookTypes = bookTypeRegistry();
  const routeIds = new Set(routines.routes.map((route) => route.id));
  const errors = [];
  const seen = new Set();
  for (const style of styles) {
    if (seen.has(`${style.role}/${style.id}`)) errors.push(`duplicate style id ${style.role}/${style.id}`);
    seen.add(`${style.role}/${style.id}`);
    errors.push(...validateStyle(style, aesthetics, routeIds, bookTypes));
  }
  for (const style of interactiveStyles) {
    if (seen.has(`interactive/${style.id}`)) errors.push(`duplicate style id interactive/${style.id}`);
    seen.add(`interactive/${style.id}`);
    errors.push(...validateInteractiveStyle(style, bookTypes));
  }
  for (const [role, defaults] of Object.entries(routines.defaults || {})) {
    for (const route of [...(defaults.prefer || []), ...(defaults.always || [])]) {
      if (!routeIds.has(route)) errors.push(`defaults.${role}: unknown route ${route}`);
    }
  }
  if (errors.length) fail(`asset-generation validation failed:\n- ${errors.join("\n- ")}`);
  const sourceDigest = sha256([
    ...styles.map((style) => `${style._file}:${sha256(JSON.stringify(style))}`),
    ...interactiveStyles.map((style) => `interactive:${style.id}:${sha256(JSON.stringify(style))}`),
    `routes:${sha256(JSON.stringify(routines))}`,
    `book-types:${sha256(JSON.stringify({ known: [...bookTypes.known].sort(), families: Object.fromEntries([...bookTypes.families.entries()].sort()) }))}`,
  ].join("\n"));
  return { styles, interactiveStyles, routines, aesthetics, bookTypes, sourceDigest };
}

function commandsList() {
  return ["validate", "generate [--check]", "routes list|get|choose", "styles list|get", "interactive list|get", "compose", "references generate --out <dir> --role <cover|illustration> [--check]"];
}

function interactiveStyleView(style) {
  return {
    id: style.id,
    role: style.role,
    name: style.name,
    summary: style.summary,
    layout: style.layout,
    book_types: style.book_types,
    theme: style.theme,
    print: style.print,
    components: style.components,
    quality_checks: style.quality_checks,
    evidence: style.evidence,
  };
}

function styleView(style) {
  return {
    id: style.id,
    role: style.role,
    name: style.name,
    summary: style.summary,
    medium: style.medium,
    aesthetic_refs: style.aesthetic_refs,
    book_types: style.book_types,
    recommended_routes: style.recommended_routes,
    image_tool_preset: style.image_tool_preset,
    typography: style.typography,
    image_effects: style.image_effects || [],
    form_axes: Object.fromEntries(Object.entries(style.form.axes).map(([key, spec]) => [key, { default: spec.default, randomize: spec.randomize !== false, options: spec.options.map((option) => option.id) }])),
    quality_checks: style.quality_checks,
    evidence: style.evidence,
  };
}

function indexMarkdown(styles, interactiveStyles, routines) {
  const lines = ["# Asset generation catalog", "", "Generated by `packages/asset-generation/bin/generation.mjs generate`. Do not hand-edit.", ""];
  lines.push("## Routes and justified defaults", "", "| Route | Produces | Owner | Default when | Why |", "|---|---|---|---|---|");
  for (const route of routines.routes) {
    lines.push(`| \`${route.id}\` | ${route.produces.join(", ")} | ${route.owner} | ${route.default_when} | ${route.why} |`);
  }
  lines.push("", "## Role defaults", "");
  for (const [role, defaults] of Object.entries(routines.defaults)) {
    lines.push(`- **${role}** — prefer ${defaults.prefer.map((s) => `\`${s}\``).join(", ")}; always ${defaults.always.map((s) => `\`${s}\``).join(", ") || "none"}; variants ${defaults.variants}. ${defaults.why}`);
  }
  for (const role of ["cover", "illustration"]) {
    lines.push("", `## ${role[0].toUpperCase() + role.slice(1)} styles`, "", "| Style | Medium | Summary | Routes |", "|---|---|---|---|");
    for (const style of styles.filter((row) => row.role === role)) {
      lines.push(`| \`${style.id}\` — ${style.name} | ${style.medium} | ${style.summary} | ${style.recommended_routes.map((route) => `\`${route}\``).join(", ")} |`);
    }
  }
  lines.push("", "## Interactive / web book styles", "", "| Style | Layout | Book types | Summary |", "|---|---|---|---|");
  for (const style of interactiveStyles) {
    lines.push(`| \`${style.id}\` — ${style.name} | ${style.layout} | ${style.book_types.join(", ")} | ${style.summary} |`);
  }
  lines.push("", "## Guarantees", "", "- Every style references existing `templates/design/aesthetics` records.", "- Every form axis has a valid default and explicit options; `--set` pins an axis and the rest randomize deterministically from the seed.", "- Live type is always a separate route; generated art never contains lettering.", "- Interactive styles are delivery/experience data read by Book Studio; they keep web and print from the same lesson source.", "");
  return lines.join("\n");
}

function catalogArtifacts() {
  const data = collect();
  const routes = { ...data.routines, digest: data.sourceDigest };
  const styles = {
    schema_version: 1,
    generated_by: "packages/asset-generation/bin/generation.mjs",
    digest: data.sourceDigest,
    count: data.styles.length,
    styles: data.styles.map(styleView),
  };
  const interactive = {
    schema_version: 1,
    generated_by: "packages/asset-generation/bin/generation.mjs",
    digest: data.sourceDigest,
    count: data.interactiveStyles.length,
    styles: data.interactiveStyles.map(interactiveStyleView),
  };
  return {
    data,
    files: {
      "styles.json": `${JSON.stringify(styles, null, 2)}\n`,
      "interactive.json": `${JSON.stringify(interactive, null, 2)}\n`,
      "routes.json": `${JSON.stringify(routes, null, 2)}\n`,
      "INDEX.md": indexMarkdown(data.styles, data.interactiveStyles, data.routines),
    },
  };
}

function writeChecked(filePath, content, check) {
  if (check) {
    if (!fs.existsSync(filePath)) fail(`missing generated file: ${filePath}`);
    if (fs.readFileSync(filePath, "utf8") !== content) fail(`generated drift: ${filePath} — run generate`);
    return;
  }
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, content);
}

function commandGenerate(check) {
  const { data, files } = catalogArtifacts();
  for (const [name, content] of Object.entries(files)) writeChecked(path.join(catalogDir, name), content, check);
  if (!check) console.log(`generated ${Object.keys(files).length} catalog files for ${data.styles.length} styles and ${data.routines.routes.length} routes (digest ${data.sourceDigest})`);
}

function valueOf(flag) {
  const index = args.indexOf(flag);
  return index >= 0 ? args[index + 1] : undefined;
}

function valuesOf(flag) {
  const output = [];
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === flag && args[i + 1] !== undefined && !args[i + 1].startsWith("--")) output.push(args[i + 1]);
  }
  return output;
}

function commandRoutes() {
  const { routines } = collect();
  const sub = args[1];
  if (sub === "list") {
    if (json) return console.log(JSON.stringify(routines.routes, null, 2));
    for (const route of routines.routes) console.log(`${route.id}\t${route.name}\t${route.default_when}`);
    return;
  }
  if (sub === "get") {
    const id = args[2];
    const route = routines.routes.find((row) => row.id === id);
    if (!route) fail(`unknown route: ${id}`);
    console.log(json ? JSON.stringify(route, null, 2) : JSON.stringify(route, null, 2));
    return;
  }
  if (sub === "choose") {
    const role = valueOf("--role") || args[2];
    if (!role || !routines.defaults[role]) fail(`unknown default role: ${role}. Known: ${Object.keys(routines.defaults).join(", ")}`);
    const output = { role, ...routines.defaults[role], routes: routines.routes.filter((route) => routines.defaults[role].prefer.includes(route.id) || routines.defaults[role].always.includes(route.id)) };
    console.log(JSON.stringify(output, null, 2));
    return;
  }
  fail(`usage: generation.mjs routes ${commandsList().find((c) => c.startsWith("routes"))}`);
}

function commandStyles() {
  const { styles } = collect();
  const sub = args[1];
  if (sub === "list") {
    const role = valueOf("--role");
    const medium = valueOf("--medium");
    const selected = styles.filter((style) => (!role || style.role === role) && (!medium || style.medium === medium || style.medium === "either"));
    if (json) return console.log(JSON.stringify(selected.map(styleView), null, 2));
    for (const style of selected) console.log(`${style.role}\t${style.id}\t${style.medium}\t${style.name}`);
    return;
  }
  if (sub === "get") {
    const id = args[2];
    const style = styles.find((row) => row.id === id);
    if (!style) fail(`unknown style: ${id}`);
    console.log(JSON.stringify(style, null, 2));
    return;
  }
  fail("usage: generation.mjs styles list [--role cover|illustration] [--medium raster|vector|either] [--json] | styles get <id>");
}

function commandInteractive() {
  const { interactiveStyles } = collect();
  const sub = args[1];
  if (sub === "list") {
    const layout = valueOf("--layout");
    const selected = interactiveStyles.filter((style) => !layout || style.layout === layout);
    if (json) return console.log(JSON.stringify(selected.map(interactiveStyleView), null, 2));
    for (const style of selected) console.log(`${style.id}\t${style.layout}\t${style.name}\t${style.book_types.join(",")}`);
    return;
  }
  if (sub === "get") {
    const id = args[2];
    const style = interactiveStyles.find((row) => row.id === id);
    if (!style) fail(`unknown interactive style: ${id}`);
    console.log(JSON.stringify(interactiveStyleView(style), null, 2));
    return;
  }
  fail("usage: generation.mjs interactive list [--layout staged|chapters] [--json] | interactive get <id>");
}

function hashSeed(text) {
  let h = 2166136261 >>> 0;
  for (let i = 0; i < text.length; i += 1) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function rng(seed) {
  let a = (Number(seed) || 1) >>> 0;
  return function next() {
    a += 0x6d2b79f5;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function pick(list, next) {
  return list[Math.min(list.length - 1, Math.floor(next() * list.length))];
}

function quoteArg(value) {
  return /^[A-Za-z0-9_./:=@+-]+$/.test(value) ? value : JSON.stringify(value);
}

function parseSetFlags() {
  const sets = {};
  for (const item of valuesOf("--set")) {
    const index = item.indexOf("=");
    if (index <= 0) fail(`--set expects axis=option, got ${item}`);
    const axis = item.slice(0, index);
    const value = item.slice(index + 1);
    if (sets[axis]) fail(`duplicate --set for axis ${axis}`);
    sets[axis] = value;
  }
  return sets;
}

function resolveRoute(style, routines, requested, available) {
  const routeById = new Map(routines.routes.map((route) => [route.id, route]));
  const postIds = new Set(["live-type-composition", "deterministic-ops"]);
  const isAvailable = (id) => available.has(id);
  if (requested) {
    const route = routeById.get(requested);
    if (!route) fail(`unknown route: ${requested}`);
    if (!isAvailable(requested)) fail(`route ${requested} is not available on this host/request; available: ${[...available].sort().join(", ")}`);
    const postRoutes = style.recommended_routes.filter((id) => postIds.has(id) && isAvailable(id));
    return { route, postRoutes, why: route.why };
  }
  for (const candidateId of style.recommended_routes) {
    if (postIds.has(candidateId)) continue;
    if (!isAvailable(candidateId)) continue;
    const route = routeById.get(candidateId);
    if (!route) continue;
    if (style.medium === "vector" && candidateId === "image-tools-ai" && style.recommended_routes.includes("programmatic-vector") && isAvailable("programmatic-vector")) continue;
    const postRoutes = style.recommended_routes.filter((id) => postIds.has(id) && isAvailable(id));
    return { route, postRoutes, why: route.why };
  }
  for (const route of routines.routes) {
    if (!isAvailable(route.id) || postIds.has(route.id)) continue;
    const postRoutes = style.recommended_routes.filter((id) => postIds.has(id) && isAvailable(id));
    return { route, postRoutes, why: `${route.why} (fallback because the style's preferred routes were unavailable)` };
  }
  fail(`no available art route for style ${style.id}`);
}

function resolveForm(style, sets, randomAxes, keepDefaults, objectSeed) {
  const axes = style.form.axes;
  for (const axis of Object.keys(sets)) if (!axes[axis]) fail(`unknown form axis ${axis} for style ${style.id}; axes: ${Object.keys(axes).join(", ")}`);
  const next = rng(objectSeed);
  const resolved = {};
  for (const [axis, spec] of Object.entries(axes)) {
    const optionById = new Map(spec.options.map((option) => [option.id, option]));
    let option;
    let source;
    if (sets[axis]) {
      option = optionById.get(sets[axis]);
      if (!option) fail(`axis ${axis}=${sets[axis]} is not an option (${[...optionById.keys()].join(", ")})`);
      source = "set";
    } else if (randomAxes.has(axis) || (!keepDefaults && spec.randomize !== false)) {
      option = pick(spec.options, next);
      source = "random";
    } else {
      option = optionById.get(spec.default);
      source = "default";
    }
    resolved[axis] = { option: option.id, prompt: option.prompt, source };
  }
  return resolved;
}

function outputGeometry({ role, style, placement, trimWidth, trimHeight }) {
  if (role === "cover") {
    const width = Number(valueOf("--width-px")) || Number(valueOf("--height-px")) && 0;
    const height = Number(valueOf("--height-px")) || 0;
    if (width && height) return quantizeBox(width, height);
    const ratio = (trimWidth || 6) / (trimHeight || 9);
    const longEdge = 1536;
    if (ratio >= 1) return quantizeBox(longEdge, Math.round(longEdge / ratio));
    return quantizeBox(Math.round(longEdge * ratio), longEdge);
  }
  const requestedWidth = Number(valueOf("--width-px"));
  const requestedHeight = Number(valueOf("--height-px"));
  if (requestedWidth && requestedHeight) return quantizeBox(requestedWidth, requestedHeight);
  if (placement === "spread") return quantizeBox(1536, 768);
  if (placement === "spot" || placement === "ornament") return quantizeBox(1024, 1024);
  const ratio = (trimWidth || 6) / (trimHeight || 9);
  return ratio >= 1 ? quantizeBox(1024, Math.round(1024 / ratio)) : quantizeBox(Math.round(1536 * ratio), 1536);
}

function quantizeBox(width, height) {
  const maxEdge = 1536;
  const quantum = 16;
  let w = Math.max(quantum, Math.round(width / quantum) * quantum);
  let h = Math.max(quantum, Math.round(height / quantum) * quantum);
  if (Math.max(w, h) > maxEdge) {
    const scale = maxEdge / Math.max(w, h);
    w = Math.max(quantum, Math.round((w * scale) / quantum) * quantum);
    h = Math.max(quantum, Math.round((h * scale) / quantum) * quantum);
  }
  return { width_px: w, height_px: h };
}

function buildPrompt(style, role, subject, resolved, placement = "page") {
  let prompt;
  if (role === "cover") {
    // For the art layer, start with the visual subject and drop the genre
    // lead-in ("book cover art for a novel about ...") because raster models
    // often turn those words into hallucinated cover typography.
    const template = style.prompt.template;
    const marker = "{subject}.";
    const index = template.indexOf(marker);
    const tail = index >= 0 ? template.slice(index + marker.length).trim() : template;
    prompt = `Wordless illustration of ${subject}. ${tail}`;
  } else {
    prompt = style.prompt.template.replaceAll("{subject}", subject);
  }
  for (const [axis, value] of Object.entries(resolved)) prompt = prompt.replaceAll(`{${axis}}`, value.prompt);
  if (role === "cover" && style.prompt.cover_instructions) prompt += ` ${style.prompt.cover_instructions}`;
  if (role === "cover") {
    prompt = prompt
      .replace(/\bcalm title field\b/gi, "calm open area")
      .replace(/\btitle field\b/gi, "calm open area")
      .replace(/\btitle space\b/gi, "calm open space")
      .replace(/\btitle band\b/gi, "calm band")
      .replace(/\btitle\b/gi, "calm area")
      .replace(/\bcover\b/gi, "artwork")
      .replace(/\bposter\b/gi, "print")
      .replace(/\s{2,}/g, " ")
      .trim();
    prompt = "Standalone illustration artwork only: one visual scene, never a poster, mockup or typographic layout. Do not draw any writing, lettering, signage, labels, banners or letter-like marks anywhere. " + prompt;
  }
  prompt += " Render no lettering, words, numbers, logos, signatures or watermarks; any title or author text is set separately as live type.";
  if (role === "illustration" && placement === "spread") {
    prompt += " Compose one continuous edge-to-edge full-bleed illustration filling the entire wide frame; do not draw an open book, facing pages, page mockup, split panels, gutter, margins, frame, or white border.";
  } else if (role === "illustration") {
    prompt += " Compose one continuous edge-to-edge illustration; do not draw a book mockup, page border, or extra panels.";
  }
  prompt = prompt.replace(/\s+/g, " ").trim();
  const placementNegative = role === "illustration" ? ", open book, page mockup, facing pages, split panel, gutter, white border, frame" : "";
  const negative = `${style.prompt.negative}${role === "cover" ? ", words, letters, title text, author name, typography" : ", text, labels"}${placementNegative}`;
  return { prompt, negative };
}

function compose(options) {
  const { styles, routines, bookTypes } = collect();
  const role = options.role;
  if (!["cover", "illustration"].includes(role)) fail("compose requires --role cover|illustration");
  const subject = options.subject || options.title || "an original book scene";
  const bookType = options.bookType;
  const title = options.title || "";
  const seed = Number(options.seed || 1);
  const available = new Set((options.available || "image-tools-ai,programmatic-vector,live-type-composition,deterministic-ops,existing-asset,prose-studio").split(",").map((item) => item.trim()).filter(Boolean));
  let candidates = styles.filter((style) => style.role === role);
  if (bookType) candidates = candidates.filter((style) => !style.book_types || styleMatchesBookType(style, bookType, bookTypes));
  const requestedStyles = (options.styles || []).filter(Boolean);
  if (requestedStyles.length) {
    const missing = requestedStyles.filter((id) => !candidates.some((style) => style.id === id));
    if (missing.length) fail(`unknown or inapplicable styles for role ${role}${bookType ? ` / ${bookType}` : ""}: ${missing.join(", ")}`);
    candidates = requestedStyles.map((id) => candidates.find((style) => style.id === id));
  }
  if (options.excludeStyles?.length) candidates = candidates.filter((style) => !options.excludeStyles.includes(style.id));
  if (options.aesthetic) candidates = candidates.filter((style) => style.aesthetic_refs.some((ref) => ref.includes(options.aesthetic)));
  if (options.medium) candidates = candidates.filter((style) => style.medium === options.medium || style.medium === "either");
  if (!candidates.length) fail(`no styles match role=${role}${bookType ? ` book_type=${bookType}` : ""}`);
  const defaults = routines.defaults[`book-${role}`] || routines.defaults[role] || { variants: role === "cover" ? 3 : 1, why: "" };
  const count = Number(options.count || defaults.variants);
  if (!Number.isInteger(count) || count < 1 || count > 12) fail("--count must be an integer 1..12");
  const selected = [];
  const pool = [...candidates];
  const selRng = rng(hashSeed(`${seed}:${role}:${title}:${subject}`));
  const maxDistinct = Math.min(candidates.length, options.allowRepeats ? count : candidates.length);
  while (selected.length < count && selected.length < maxDistinct) {
    if (!pool.length) {
      if (options.styles?.length) break;
      fail(`cannot select ${count} distinct styles from ${candidates.length}; lower --count or pass --allow-repeats`);
    }
    const index = Math.floor(selRng() * pool.length) % pool.length;
    const [style] = pool.splice(index, 1);
    if (selected.some((row) => row.id === style.id)) continue;
    selected.push(style);
  }
  if (selected.length < count && options.allowRepeats) {
    while (selected.length < count) selected.push(candidates[selected.length % candidates.length]);
  }
  const trimWidth = Number(options.trimWidthIn || 6);
  const trimHeight = Number(options.trimHeightIn || 9);
  const placement = options.placement || (role === "cover" ? "cover" : "page");
  const sets = options.sets || {};
  const randomAxes = new Set(options.randomAxes || []);
  const variants = selected.map((style, index) => {
    const variantSeed = (hashSeed(`${seed}:${index}:${style.id}`) % 2147483000) + 1;
    const resolved = resolveForm(style, sets, randomAxes, options.keepDefaults, variantSeed);
    const { prompt, negative } = buildPrompt(style, role, subject, resolved, placement);
    const { route, postRoutes, why } = resolveRoute(style, routines, options.route, available);
    const box = outputGeometry({ role, style, placement, trimWidth, trimHeight });
    const printWidthIn = role === "cover" ? trimWidth : placement === "spread" ? trimWidth * 2 : trimWidth;
    const printHeightIn = role === "cover" ? trimHeight : trimHeight;
    const preset = style.image_tool_preset;
    const verb = preset.replaceAll("_", "-");
    const imageTools = route.id === "image-tools-ai" ? {
      preset_id: preset,
      command: ["image-tools", "ai", verb, "--prompt", prompt, "--negative", negative, "--width", String(box.width_px), "--height", String(box.height_px), "--seed", String(variantSeed), "--width-in", String(printWidthIn), "--height-in", String(printHeightIn), "--wait", "--out", `out/${style.id}-v${index + 1}.png`],
      shell_preview: ["image-tools", "ai", verb, "--prompt", quoteArg(prompt), "--negative", quoteArg(negative), "--width", box.width_px, "--height", box.height_px, "--seed", variantSeed, "--width-in", printWidthIn, "--height-in", printHeightIn, "--wait", "--out", `out/${style.id}-v${index + 1}.png`].join(" "),
      model_selection: "auto (resolved by image-tools models select text_to_image)",
    } : null;
    return {
      variant: index + 1,
      role,
      title,
      subject,
      style_id: style.id,
      style_name: style.name,
      summary: style.summary,
      medium: style.medium,
      aesthetic_refs: style.aesthetic_refs,
      form: resolved,
      form_axis_sources: Object.fromEntries(Object.entries(resolved).map(([axis, value]) => [axis, value.source])),
      prompt,
      negative,
      route: {
        id: route.id,
        name: route.name,
        why,
        owner: route.owner,
        model_policy: route.model_policy || null,
        fallback_route: route.fallback_route || null,
      },
      post_routes: postRoutes,
      image_tools: imageTools,
      output: {
        width_px: box.width_px,
        height_px: box.height_px,
        dpi: 300,
        print_box_in: { width: printWidthIn, height: printHeightIn },
        placement,
        live_type: role === "cover" ? "compose separately with book-studio live-type-composition using packages/design-fonts" : "typeset text in the book layout, never inside the illustration",
      },
      provenance: {
        style_source: "packages/asset-generation/styles",
        prompt_sha256: sha256(prompt),
        negative_sha256: sha256(negative),
        seed: variantSeed,
        aesthetic_refs: style.aesthetic_refs,
        retain: ["prompt", "negative", "model", "seed", "width_px", "height_px", "output_sha256", "rights"],
      },
      checks: style.quality_checks,
      evidence: style.evidence,
      defaults_why: defaults.why,
    };
  });
  return {
    schema_version: 1,
    role,
    title,
    subject,
    book_type: bookType || null,
    seed,
    count,
    variants,
  };
}

function commandCompose() {
  const options = {
    role: valueOf("--role"),
    title: valueOf("--title") || "",
    subject: valueOf("--subject") || "",
    bookType: valueOf("--book-type"),
    count: valueOf("--count"),
    seed: valueOf("--seed"),
    styles: valuesOf("--style").flatMap((value) => value.split(",")).map((v) => v.trim()).filter(Boolean),
    excludeStyles: valuesOf("--exclude-style").flatMap((value) => value.split(",")).map((v) => v.trim()).filter(Boolean),
    aesthetic: valueOf("--aesthetic"),
    medium: valueOf("--medium"),
    route: valueOf("--route"),
    available: valueOf("--available"),
    placement: valueOf("--placement"),
    trimWidthIn: valueOf("--trim-width-in"),
    trimHeightIn: valueOf("--trim-height-in"),
    sets: parseSetFlags(),
    randomAxes: valuesOf("--random").flatMap((value) => value.split(",")).map((v) => v.trim()).filter(Boolean),
    keepDefaults: args.includes("--keep-defaults"),
    allowRepeats: args.includes("--allow-repeats"),
  };
  const result = compose(options);
  if (json) return console.log(JSON.stringify(result, null, 2));
  for (const variant of result.variants) {
    console.log(`\nVariant ${variant.variant}: ${variant.style_name} (${variant.style_id})`);
    console.log(`route: ${variant.route.id} — ${variant.route.why}`);
    console.log(`form: ${Object.entries(variant.form).map(([axis, value]) => `${axis}=${value.option}(${value.source})`).join(", ")}`);
    console.log(`prompt: ${variant.prompt}`);
    console.log(`negative: ${variant.negative}`);
    if (variant.image_tools) console.log(`command: ${variant.image_tools.shell_preview}`);
  }
}

function renderStyleReference(style, routines) {
  const lines = [];
  lines.push(`# ${style.name} (\`${style.id}\`)`);
  lines.push("");
  lines.push(`${style.summary}`);
  lines.push("");
  lines.push(`Role: \`${style.role}\` · medium: \`${style.medium}\` · book types: ${style.book_types?.length ? style.book_types.map((t) => `\`${t}\``).join(", ") : "any"} · image-tools preset: \`${style.image_tool_preset}\``);
  lines.push("");
  lines.push("## Project aesthetic references");
  for (const ref of style.aesthetic_refs) lines.push(`- \`${ref}\` (from \`templates/design/aesthetics\`)`);
  lines.push("");
  lines.push("## Prompt template");
  lines.push("");
  lines.push("```text");
  lines.push(style.prompt.template);
  lines.push("```");
  if (style.prompt.cover_instructions) {
    lines.push("");
    lines.push(`Cover instruction: ${style.prompt.cover_instructions}`);
  }
  lines.push("");
  lines.push(`Negative: ${style.prompt.negative}`);
  if (style.typography) {
    lines.push("");
    lines.push("## Cover typography and finishing");
    lines.push("");
    lines.push("```json");
    lines.push(JSON.stringify({ typography: style.typography, image_effects: style.image_effects || [] }, null, 2));
    lines.push("```");
  }
  lines.push("");
  lines.push("## Configurable form (fix with `--set`, leave the rest to seeded RNG)");
  lines.push("");
  for (const [axis, spec] of Object.entries(style.form.axes)) {
    lines.push(`- **${axis}** (default \`${spec.default}\`, randomize \`${spec.randomize !== false}\`): ${spec.options.map((option) => `\`${option.id}\` = ${option.prompt}`).join(" | ")}`);
  }
  lines.push("");
  lines.push("## Routes");
  lines.push("");
  for (const routeId of style.recommended_routes) {
    const route = routines.routes.find((row) => row.id === routeId);
    lines.push(`- \`${routeId}\` — ${route?.default_when || routeId}`);
  }
  lines.push("");
  lines.push("## Quality checks");
  for (const check of style.quality_checks) lines.push(`- ${check}`);
  lines.push("");
  lines.push("## Evidence / references");
  for (const item of style.evidence) lines.push(`- ${item}`);
  lines.push("");
  lines.push("## Compose this style");
  lines.push("");
  lines.push("```bash");
  lines.push(`node packages/asset-generation/bin/generation.mjs compose --role ${style.role} --style ${style.id} --title "<title>" --subject "<subject>" --seed 1 --json`);
  lines.push("```");
  lines.push("");
  return lines.join("\n");
}

function referenceFiles(role) {
  const { styles, routines } = collect();
  const selected = styles.filter((style) => style.role === role);
  if (!selected.length) fail(`no styles for role ${role}`);
  const defaults = routines.defaults[`book-${role}`] || {};
  const out = new Map();
  const indexLines = [];
  indexLines.push(`# ${role === "cover" ? "Book cover" : "Book interior illustration"} styles`);
  indexLines.push("");
  indexLines.push("Generated from `packages/asset-generation`. Query live data with `node packages/asset-generation/bin/generation.mjs styles list --role " + role + "`.");
  indexLines.push("");
  indexLines.push(`Default: generate ${defaults.variants ?? 1} ${role === "cover" ? "cover variants using distinct styles" : "candidate(s) with one drawing hand"} per default. ${defaults.why || ""}`);
  indexLines.push("");
  indexLines.push("| Style | Medium | Summary |");
  indexLines.push("|---|---|---|");
  for (const style of selected) indexLines.push(`| [\`${style.id}\`](styles/${style.id}.md) — ${style.name} | ${style.medium} | ${style.summary} |`);
  indexLines.push("");
  indexLines.push("## Defaults and routes");
  indexLines.push("");
  indexLines.push("```bash");
  indexLines.push("node packages/asset-generation/bin/generation.mjs routes choose --role " + `book-${role}`);
  indexLines.push("node packages/asset-generation/bin/generation.mjs compose --role " + role + ` --title "<title>" --subject "<subject>" --book-type <type> --seed 1 --json`);
  indexLines.push("```");
  indexLines.push("");
  out.set("index.md", indexLines.join("\n"));
  for (const style of selected) out.set(`styles/${style.id}.md`, renderStyleReference(style, routines));
  return out;
}

function commandReferences() {
  const outIndex = args.indexOf("--out");
  const role = valueOf("--role");
  const check = args.includes("--check");
  if (outIndex < 0 || !args[outIndex + 1] || !role) fail("usage: generation.mjs references generate --out <dir> --role <cover|illustration> [--check]");
  const outDir = path.resolve(args[outIndex + 1]);
  for (const [name, content] of referenceFiles(role)) writeChecked(path.join(outDir, name), content, check);
  if (!check) console.log(`generated ${role} references in ${outDir}`);
}

try {
  const command = args[0];
  if (command === "validate") {
    const { styles, interactiveStyles, routines } = collect();
    console.log(`valid: ${styles.length} styles, ${interactiveStyles.length} interactive styles, ${routines.routes.length} routes`);
  } else if (command === "generate") commandGenerate(args.includes("--check"));
  else if (command === "routes") commandRoutes();
  else if (command === "styles") commandStyles();
  else if (command === "interactive") commandInteractive();
  else if (command === "compose") commandCompose();
  else if (command === "references" && args[1] === "generate") commandReferences();
  else fail(`usage: generation.mjs ${commandsList().join(" | ")}`);
} catch (error) {
  fail(error.stack || String(error));
}
