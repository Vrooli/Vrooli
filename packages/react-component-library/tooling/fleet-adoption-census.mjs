#!/usr/bin/env node
/**
 * Reproducible, source-only RCL depth and local-copy census for React scenario UIs.
 *
 * A package.json declaration is recorded but never treated as adoption. Adoption
 * requires a versioned RCL import whose imported binding is used in source.
 * Runtime rendering, conditional paths, and visual quality need separate evidence.
 */
import { createHash } from "node:crypto";
import { readFile, readdir, stat, writeFile } from "node:fs/promises";
import { dirname, extname, isAbsolute, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { checkFleetSourceInvariants } from "./fleet-source-invariants.mjs";

const TOOL_DIR = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(TOOL_DIR, "../../..");
const SCENARIOS = join(ROOT, "scenarios");
const RCL_PACKAGE = "@vrooli/react-component-library";
const RCL_PREFIX = `${RCL_PACKAGE}/`;
const NON_SOURCE = /(?:\.test|\.spec|\.stories|\.story)\.[^.]+$/;
const SOURCE_EXT = new Set([".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"]);
const NON_PRODUCTION_DIRS = new Set(["test-utils", "__tests__"]);
const SCAFFOLD_ASSETS = new Set(["AppShell", "useLocale", "HealthCard"]);
const TIER_A_NAMES = new Set("Button Card Modal Dialog ConfirmDialog Select Tabs Tab TabBar Toast Badge Pill StatusBadge EmptyState Spinner Skeleton ErrorBoundary Tooltip Popover Switch Toggle Checkbox Input Textarea Slider Table Avatar Alert Banner Sidebar Drawer Header Layout AppShell Shell Panel Section Menu CodeBlock FilterBar Toolbar TextField Tag Chip".toLowerCase().split(" "));
const TIER_B_NAMES = ["modal", "dialog", "tab", "toast", "panel", "drawer", "sheet", "sidebar", "header", "layout", "toolbar", "menu"];
const RAW_CONTROLS = ["button", "input", "select", "textarea", "table", "form", "dialog"];
const TOKEN_FILE = /(?:^|\/)(?:[^/]*tokens?[^/]*\.css|token-map\.json)$/i;
const LAYOUT_NAME = /(?:shell|layout|sidebar|header|topbar|nav|drawer|toolbar|frame)/i;
const CSS_LAYOUT = /\b(?:display\s*:\s*(?:flex|grid)|grid-template[^:]*:|flex-direction\s*:|justify-content\s*:|align-items\s*:|gap\s*:|position\s*:\s*(?:fixed|sticky))/gi;
const PALETTE_TOKEN = /(?:^|:)(?:bg|text|border|ring|from|to|via|fill|stroke|divide|outline|shadow|decoration|accent|caret|placeholder)-(?:white|black|(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-(?:\d{2,3}|\[))/;
const LAYOUT_TOKEN = /^(?:flex|grid|gap(?:-|$)|items-|justify-|content-|self-|place-|space-[xy]-|col-|row-|order-|basis-|grow\b|shrink\b|p[trblxy]?[-\d]|m[trblxy]?[-\d]|w-|h-|min-|max-|size-|absolute\b|relative\b|fixed\b|sticky\b|inset-|top-|left-|right-|bottom-|z-|overflow-|block\b|hidden\b|aspect-|container\b)/;
const TAILWIND_UTILITY = /^(?:p|m|w|h|flex|grid|gap|items|justify|content|self|place|space|col|row|order|basis|grow|shrink|min|max|size|absolute|relative|fixed|sticky|inset|top|left|right|bottom|z|overflow|block|hidden|aspect|container|bg|text|font|border|rounded|shadow|ring|from|to|via|fill|stroke|divide|outline|decoration|accent|caret|placeholder|leading|tracking|opacity|cursor|transition|duration|ease|animate|whitespace|break|select|pointer|sr|not-sr|transform|translate|scale|rotate|origin|appearance|visible|invisible|static|inline|float|clear|list|align|decoration|underline|no-underline|uppercase|lowercase|capitalize|normal-case|antialiased|subpixel-antialiased|prose|truncate|overflow-wrap)(?:-|$)/;
const KIT_NAMES = new Set(["button", "input", "card", "textarea", "dialog"]);

async function filesUnder(dir) {
  let entries;
  try { entries = await readdir(dir, { withFileTypes: true }); }
  catch (error) { if (error.code === "ENOENT") return []; throw error; }
  const files = [];
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === "dist" || entry.name === ".git") continue;
    if (entry.isDirectory() && NON_PRODUCTION_DIRS.has(entry.name)) continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...await filesUnder(path));
    else if (SOURCE_EXT.has(entry.name.slice(entry.name.lastIndexOf("."))) && !NON_SOURCE.test(entry.name)) files.push(path);
  }
  return files;
}

async function readJson(path) {
  try { return JSON.parse(await readFile(path, "utf8")); }
  catch (error) { if (error.code === "ENOENT") return null; throw error; }
}

function lineCount(source) { return (source.match(/\n/g) ?? []).length + (source.length && !source.endsWith("\n") ? 1 : 0); }
function isTestFile(path) { return /(?:\.test|\.spec|\.stories|\.story)\.[^.]+$/i.test(path) || path.split(/[\\/]/).some((part) => ["__tests__", "tests", "test", "test-utils", "e2e", "__mocks__", "testing"].includes(part)); }
function classTokens(sourceFile) {
  const strings = [];
  const visit = (node) => {
    if (ts.isStringLiteralLike(node) || ts.isNoSubstitutionTemplateLiteral(node)) strings.push(node.text.split(/\s+/).filter(Boolean));
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return strings.filter((tokens) => tokens.length && tokens.filter((token) => TAILWIND_UTILITY.test(token.replace(/^(?:[\w-]+:)+/, ""))).length / tokens.length >= 0.8).flat();
}
function emptyMetrics() {
  return { codeLines: 0, cssLines: 0, testLines: 0, rawControls: Object.fromEntries(RAW_CONTROLS.map((name) => [name, 0])), inlineStyles: 0, hex: 0, paletteTokens: 0, layoutTokens: 0, cssLayoutDeclarations: 0, tierAFiles: 0, tierALines: 0, tierBFiles: 0, tierBLines: 0, scaffoldFiles: 0, scaffoldLines: 0, scaffoldIdenticalExcess: 0, layoutFiles: 0, layoutLines: 0, dialogFrameFiles: 0, dialogFrameLines: 0 };
}
function emptyRawControls() { return Object.fromEntries(RAW_CONTROLS.map((name) => [name, 0])); }
function rawControlsInMarkup(markup) {
  const counts = emptyRawControls();
  // HTML comments and script/style text are not markup elements. This scanner
  // intentionally reads start tags only; it tolerates quoted `>` in attrs.
  let offset = 0;
  while (offset < markup.length) {
    const start = markup.indexOf("<", offset);
    if (start < 0) break;
    if (markup.startsWith("<!--", start)) {
      const end = markup.indexOf("-->", start + 4);
      offset = end < 0 ? markup.length : end + 3;
      continue;
    }
    const end = (() => {
      let quote = "";
      for (let index = start + 1; index < markup.length; index++) {
        const char = markup[index];
        if (quote) { if (char === quote) quote = ""; }
        else if (char === "\"" || char === "'") quote = char;
        else if (char === ">") return index;
      }
      return -1;
    })();
    if (end < 0) break;
    const tag = markup.slice(start + 1, end).match(/^\s*([A-Za-z][\w:-]*)\b/);
    if (tag && !markup.slice(start + 1, end).trimStart().startsWith("/")) {
      const name = tag[1].toLowerCase();
      if (Object.hasOwn(counts, name)) counts[name]++;
      if (["script", "style"].includes(name)) {
        const close = new RegExp(`<\\/\\s*${name}\\s*>`, "i").exec(markup.slice(end + 1));
        offset = close ? end + 1 + close.index + close[0].length : markup.length;
        continue;
      }
    }
    offset = end + 1;
  }
  return counts;
}
function rawControlsInSource(file, source) {
  const counts = emptyRawControls();
  const extension = extname(file).toLowerCase();
  if (extension === ".html") return rawControlsInMarkup(source);
  const scriptKind = extension === ".tsx" || extension === ".jsx" ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const parsed = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, scriptKind);
  const sinks = [];
  const initializers = new Map();
  const visit = (node) => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      if (ts.isIdentifier(node.tagName) && Object.hasOwn(counts, node.tagName.text)) counts[node.tagName.text]++;
    }
    if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.EqualsToken && ts.isPropertyAccessExpression(node.left) && node.left.name.text === "innerHTML") {
      sinks.push(node.right);
    }
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && ["bindPopup", "insertAdjacentHTML"].includes(node.expression.name.text)) {
      const htmlArgument = node.expression.name.text === "insertAdjacentHTML" ? node.arguments.at(-1) : node.arguments[0];
      if (htmlArgument) sinks.push(htmlArgument);
    }
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && node.expression.expression.getText(parsed) === "document" && node.expression.name.text === "write") {
      sinks.push(...node.arguments);
    }
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.initializer) initializers.set(node.name.text, node.initializer);
    if (ts.isFunctionDeclaration(node) && node.name) addCallable(node.name.text, node);
    if (ts.isMethodDeclaration(node) && node.name && ts.isIdentifier(node.name)) addCallable(node.name.text, node);
    if (ts.isPropertyAssignment(node) && ts.isIdentifier(node.name) && node.initializer) initializers.set(node.name.text, node.initializer);
    ts.forEachChild(node, visit);
  };
  const addCallable = (name, node) => initializers.set(`call:${name}`, node);
  visit(parsed);
  const seen = new Set();
  const rendered = (node) => {
    if (!node) return;
    if (ts.isTemplateExpression(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      const key = `template:${node.pos}`;
      if (!seen.has(key)) {
        seen.add(key);
        const pieces = ts.isTemplateExpression(node) ? [node.head.text, ...node.templateSpans.map((span) => span.literal.text)] : [node.text];
        for (const piece of pieces) {
          const found = rawControlsInMarkup(piece);
          for (const name of RAW_CONTROLS) counts[name] += found[name];
        }
      }
      if (ts.isTemplateExpression(node)) for (const span of node.templateSpans) rendered(span.expression);
      return;
    }
    if (ts.isIdentifier(node)) {
      const key = `identifier:${node.text}`;
      if (!seen.has(key)) { seen.add(key); rendered(initializers.get(node.text)); }
    }
    if (ts.isCallExpression(node)) {
      const name = ts.isIdentifier(node.expression) ? node.expression.text : ts.isPropertyAccessExpression(node.expression) ? node.expression.name.text : "";
      const key = `call:${name}`;
      if (name && !seen.has(key)) { seen.add(key); rendered(initializers.get(key)); }
    }
    ts.forEachChild(node, rendered);
  };
  for (const sink of sinks) rendered(sink);
  return counts;
}
function emptyAdoptionMetrics() {
  return { rawButtons: 0, rawInputs: 0, rawSelects: 0, rawTextareas: 0, rawDialogs: 0, rgbHsl: 0, dialogRoles: 0, ariaModals: 0, portals: 0, clickOutside: 0, viewportHeights: 0 };
}
async function metricFilesUnder(dir) {
  let entries;
  try { entries = await readdir(dir, { withFileTypes: true }); }
  catch (error) { if (error.code === "ENOENT") return []; throw error; }
  const files = [];
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === "dist" || entry.name === ".git") continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...await metricFilesUnder(path));
    else if (/\.(?:ts|tsx|js|jsx|mjs|html|css|scss)$/i.test(entry.name)) files.push(path);
  }
  return files;
}
async function uiMetrics(uiDir) {
  const metrics = emptyMetrics();
  const adoption = emptyAdoptionMetrics();
  const scaffold = [];
  const styleProps = [];
  const metricFiles = (await metricFilesUnder(join(uiDir, "src"))).sort();
  const fingerprint = createHash("sha256");
  for (const file of metricFiles) {
    const source = await readFile(file, "utf8");
    const path = relative(join(uiDir, "src"), file).split("\\").join("/");
    fingerprint.update(path).update("\0").update(source).update("\0");
    const lines = lineCount(source);
    const test = isTestFile(path);
    scaffold.push({ path, lines, hash: createHash("sha256").update(source).digest("hex"), test });
    if (/\.html$/i.test(path)) {
      if (!test && !/(?:\.generated|\.gen)\.[^.]+$/i.test(path) && !path.split("/").some((part) => ["generated", "gen"].includes(part))) {
        const found = rawControlsInMarkup(source);
        for (const control of RAW_CONTROLS) metrics.rawControls[control] += found[control];
      }
      continue;
    }
    if (/\.(?:css|scss)$/i.test(path)) {
      if (!TOKEN_FILE.test(path)) {
        metrics.cssLines += lines;
        metrics.cssLayoutDeclarations += [...source.matchAll(CSS_LAYOUT)].length;
        metrics.hex += [...source.matchAll(/#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})\b/gi)].length;
        adoption.rgbHsl += [...source.matchAll(/\b(?:rgba?|hsla?)\s*\(/gi)].length;
      }
      adoption.viewportHeights += [...source.matchAll(/\b100(?:d|s)?vh\b/gi)].length;
      continue;
    }
    if (/\.(?:generated|gen)\.[^.]+$/i.test(path) || path.split("/").some((part) => ["generated", "gen"].includes(part))) continue;
    if (test) metrics.testLines += lines;
    else {
      metrics.codeLines += lines;
      const foundRawControls = rawControlsInSource(file, source);
      for (const control of RAW_CONTROLS) metrics.rawControls[control] += foundRawControls[control];
      if (!TOKEN_FILE.test(path)) metrics.hex += [...source.matchAll(/#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})\b/gi)].length;
      const stem = file.slice(file.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "").toLowerCase();
      if (file.toLowerCase().endsWith(".tsx") && (TIER_A_NAMES.has(stem) || stem.startsWith("markdown"))) { metrics.tierAFiles++; metrics.tierALines += lines; }
      else if (file.toLowerCase().endsWith(".tsx") && TIER_B_NAMES.some((family) => stem.endsWith(family))) { metrics.tierBFiles++; metrics.tierBLines += lines; }
      if (LAYOUT_NAME.test(stem)) { metrics.layoutFiles++; metrics.layoutLines += lines; }
      if (/modal|dialog|drawer|sheet/i.test(stem) && /role\s*=\s*["']dialog|aria-modal|fixed\s+inset-0|createPortal/.test(source)) { metrics.dialogFrameFiles++; metrics.dialogFrameLines += lines; }
      const parsed = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, /\.(?:tsx|jsx|js|mjs|cjs)$/i.test(path) ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
      const rawCounts = { button: "rawButtons", input: "rawInputs", select: "rawSelects", textarea: "rawTextareas", dialog: "rawDialogs" };
      let fileStyleProps = 0;
      let fileStyleObjects = 0;
      const visit = (node) => {
        if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
          const name = node.tagName;
          if (ts.isIdentifier(name) && rawCounts[name.text]) adoption[rawCounts[name.text]]++;
          for (const attribute of node.attributes.properties) {
            if (!ts.isJsxAttribute(attribute)) continue;
            if (ts.isIdentifier(attribute.name) && attribute.name.text === "style") {
              fileStyleProps++;
              if (attribute.initializer && ts.isJsxExpression(attribute.initializer) && attribute.initializer.expression && ts.isObjectLiteralExpression(attribute.initializer.expression)) fileStyleObjects++;
            }
            if (attribute.name.getText(parsed) === "role" && attribute.initializer && ts.isStringLiteral(attribute.initializer) && attribute.initializer.text.toLowerCase() === "dialog") adoption.dialogRoles++;
            if (attribute.name.getText(parsed) === "aria-modal") adoption.ariaModals++;
          }
        }
        if (ts.isCallExpression(node) && (ts.isIdentifier(node.expression) ? node.expression.text : ts.isPropertyAccessExpression(node.expression) ? node.expression.name.text : "") === "createPortal") adoption.portals++;
        ts.forEachChild(node, visit);
      };
      visit(parsed);
      if (fileStyleProps) {
        metrics.inlineStyles += fileStyleProps;
        styleProps.push({ path, count: fileStyleProps, objectCount: fileStyleObjects });
      }
      adoption.rgbHsl += TOKEN_FILE.test(path) ? 0 : [...source.matchAll(/\b(?:rgba?|hsla?)\s*\(/gi)].length;
      adoption.clickOutside += [...source.matchAll(/(?:\b\w+\.target\s*===?\s*\w+\.currentTarget|!\s*\w+(?:\.current)?\.contains\s*\(\s*\w+\.target(?:\s+as\s+\w+)?)/g)].length;
      adoption.viewportHeights += [...source.matchAll(/\b100(?:d|s)?vh\b/gi)].length;
      const tokens = classTokens(parsed);
      metrics.paletteTokens += tokens.filter((token) => PALETTE_TOKEN.test(token)).length;
      metrics.layoutTokens += tokens.filter((token) => LAYOUT_TOKEN.test(token)).length;
    }
  }
  for (const file of (await metricFilesUnder(join(uiDir, "tests"))).sort()) {
    const source = await readFile(file, "utf8");
    fingerprint.update(relative(uiDir, file)).update("\0").update(source).update("\0");
    metrics.testLines += lineCount(source);
  }
  return { metrics, adoption, scaffold, styleProps, fingerprint: fingerprint.digest("hex") };
}

async function discoverScenarioUIs(scenariosRoot = SCENARIOS) {
  const entries = await readdir(scenariosRoot, { withFileTypes: true });
  const uis = [];
  for (const entry of entries) {
    // Hidden directories under scenarios are temporary worktrees and staging
    // copies, not members of the scenario fleet. They can contain complete UI
    // packages, so package.json alone is not sufficient to identify a target.
    if (!entry.isDirectory() || entry.name.startsWith(".")) continue;
    const uiDir = join(scenariosRoot, entry.name, "ui");
    const packageJson = await readJson(join(uiDir, "package.json"));
    if (!packageJson) continue;
    const declared = { ...(packageJson.dependencies ?? {}), ...(packageJson.devDependencies ?? {}) };
    uis.push({ scenario: entry.name, uiDir, packageJson, react: Boolean(declared.react && declared["react-dom"]) });
  }
  return uis;
}

const SOURCE_EXTENSIONS = [".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"];

// Parse each import declaration independently, so bindings cannot bleed across
// an earlier package import or across braces in another declaration.
function importsIn(source) {
  const imports = [];
  const sourceFile = typeof source === "string"
    ? ts.createSourceFile("rcl-import-scan.tsx", source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
    : source;
  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement)) continue;
    const specifier = isStringModule(statement.moduleSpecifier);
    if (!specifier?.startsWith(RCL_PREFIX) || statement.importClause?.isTypeOnly) continue;
    const subpath = specifier.startsWith(RCL_PREFIX) ? specifier.slice(RCL_PREFIX.length) : "index";
    const asset = subpath.split("/")[0] || "index";
    const bindings = importedBindings(statement.importClause).map((binding) => binding.local);
    imports.push({ specifier, asset, bindings: [...new Set(bindings)] });
  }
  return imports;
}

function importedBindings(importClause) {
  const bindings = [];
  if (!importClause || importClause.isTypeOnly) return bindings;
  if (importClause.name) bindings.push({ local: importClause.name.text, imported: "default", kind: "default" });
  if (importClause.namedBindings && ts.isNamedImports(importClause.namedBindings)) {
    for (const element of importClause.namedBindings.elements) {
      if (element.isTypeOnly) continue;
      bindings.push({ local: element.name.text, imported: element.propertyName?.text ?? element.name.text, kind: "named" });
    }
  } else if (importClause.namedBindings && ts.isNamespaceImport(importClause.namedBindings)) {
    bindings.push({ local: importClause.namedBindings.name.text, imported: "*", kind: "namespace" });
  }
  return bindings;
}

function referenceCounts(sourceFile, bindings) {
  const counts = new Map(bindings.map((binding) => [binding.local, 0]));
  const visit = (node) => {
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) return;
    if (ts.isIdentifier(node) && counts.has(node.text)) counts.set(node.text, counts.get(node.text) + 1);
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return counts;
}

function isStringModule(node) {
  return node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) ? node.text : null;
}

function rclSpecifiers(sourceFile) {
  const specifiers = [];
  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement) && !ts.isExportDeclaration(statement)) continue;
    const specifier = isStringModule(statement.moduleSpecifier);
    if (specifier === RCL_PACKAGE || specifier?.startsWith(RCL_PREFIX)) specifiers.push(specifier);
  }
  const visit = (node) => {
    if (ts.isCallExpression(node) && (node.expression.kind === ts.SyntaxKind.ImportKeyword || ts.isIdentifier(node.expression) && node.expression.text === "require")) {
      const specifier = isStringModule(node.arguments[0]);
      if (specifier === RCL_PACKAGE || specifier?.startsWith(RCL_PREFIX)) specifiers.push(specifier);
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return specifiers;
}

function moduleRequests(sourceFile) {
  const requests = [];
  for (const statement of sourceFile.statements) {
    if (ts.isImportDeclaration(statement)) {
      const specifier = isStringModule(statement.moduleSpecifier);
      if (!specifier) continue;
      if (statement.importClause?.isTypeOnly) continue;
      const bindings = importedBindings(statement.importClause);
      if (statement.importClause && bindings.length === 0) continue;
      const counts = referenceCounts(sourceFile, bindings);
      requests.push({
        specifier,
        bindings: bindings.map((binding) => ({ ...binding, usageCount: counts.get(binding.local) ?? 0 })),
        syntax: "import",
        sideEffect: !statement.importClause,
      });
    } else if (ts.isExportDeclaration(statement)) {
      const specifier = isStringModule(statement.moduleSpecifier);
      if (!specifier || statement.isTypeOnly) continue;
      const bindings = statement.exportClause && ts.isNamedExports(statement.exportClause)
        ? statement.exportClause.elements.filter((element) => !element.isTypeOnly).map((element) => ({
          local: element.name.text,
          imported: element.propertyName?.text ?? element.name.text,
          kind: "re-export",
          usageCount: 1,
        }))
        : [{ local: "*", imported: "*", kind: "re-export", usageCount: 1 }];
      requests.push({ specifier, bindings, syntax: "re-export", sideEffect: false });
    }
  }
  const visit = (node) => {
    if (ts.isCallExpression(node)) {
      const specifier = isStringModule(node.arguments[0]);
      if (specifier && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
        requests.push({ specifier, bindings: [{ local: null, imported: null, kind: "dynamic", usageCount: null }], syntax: "dynamic-import", sideEffect: false });
      } else if (specifier && ts.isIdentifier(node.expression) && node.expression.text === "require") {
        requests.push({ specifier, bindings: [{ local: null, imported: null, kind: "require", usageCount: null }], syntax: "require", sideEffect: false });
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return requests;
}

async function pathAliases(uiDir) {
  const configPath = join(uiDir, "tsconfig.json");
  const loaded = ts.readConfigFile(configPath, ts.sys.readFile);
  if (loaded.error || !loaded.config) return { baseUrl: uiDir, paths: {} };
  const parsed = ts.parseJsonConfigFileContent(loaded.config, ts.sys, uiDir, undefined, configPath);
  return { baseUrl: parsed.options.baseUrl ?? uiDir, paths: parsed.options.paths ?? {} };
}

function aliasPaths(specifier, aliases) {
  const matches = [];
  for (const [pattern, targets] of Object.entries(aliases.paths)) {
    const star = pattern.indexOf("*");
    if (star === -1 ? pattern !== specifier : !specifier.startsWith(pattern.slice(0, star)) || !specifier.endsWith(pattern.slice(star + 1))) continue;
    const captured = star === -1 ? "" : specifier.slice(pattern.slice(0, star).length, specifier.length - pattern.slice(star + 1).length);
    for (const target of targets) matches.push(resolve(aliases.baseUrl, target.replace("*", captured)));
  }
  if (specifier.startsWith("@/")) matches.push(resolve(aliases.baseUrl, "src", specifier.slice(2)));
  return matches;
}

function candidatePaths(basePath) {
  if (extname(basePath)) return [basePath];
  return [basePath, ...SOURCE_EXTENSIONS.map((extension) => `${basePath}${extension}`), ...SOURCE_EXTENSIONS.map((extension) => join(basePath, `index${extension}`))];
}

async function resolveLocalModule(specifier, importer, uiDir, aliases, knownSourceFiles) {
  if (!specifier.startsWith(".") && !isAbsolute(specifier)) {
    const aliased = aliasPaths(specifier, aliases);
    if (!aliased.length) return null;
    for (const candidate of aliased.flatMap(candidatePaths)) if (knownSourceFiles.has(resolve(candidate))) return resolve(candidate);
    return null;
  }
  const basePath = isAbsolute(specifier) ? specifier : resolve(dirname(importer), specifier);
  for (const candidate of candidatePaths(basePath)) if (knownSourceFiles.has(resolve(candidate))) return resolve(candidate);
  return null;
}

function importVersion(specifier, latest) {
  const subpath = specifier.startsWith(RCL_PREFIX) ? specifier.slice(RCL_PREFIX.length).split("/") : [];
  const version = subpath[1];
  if (!version) return { requested: null, latest, state: "unversioned" };
  if (/^\d+$/.test(version)) return { requested: version, latest, state: String(latest).split(".")[0] === version ? "major-alias" : "stale-major" };
  return { requested: version, latest, state: version === latest ? "current-exact" : "stale-exact" };
}

async function analyzeUI(scenario, uiDir, packageJson, componentAssets, root = ROOT, allAssets = componentAssets) {
  const srcFiles = (await filesUnder(join(uiDir, "src"))).sort();
  const metricsResult = await uiMetrics(uiDir);
  const { metrics, scaffold, styleProps, fingerprint } = metricsResult;
  const imported = [];
  const localCopies = [];
  const localComponentSources = [];
  const resolvedSourceFiles = new Set(srcFiles.map((file) => resolve(file)));
  const aliases = await pathAliases(uiDir);
  const importerRequests = new Map();
  let unsupportedVersionImports = 0;
  const sourceHasher = createHash("sha256");
  for (const file of srcFiles) {
    const source = await readFile(file, "utf8");
    sourceHasher.update(relative(ROOT, file));
    sourceHasher.update("\0");
    sourceHasher.update(source);
    sourceHasher.update("\0");
    const sourceFile = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, file.endsWith(".tsx") || file.endsWith(".jsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const imports = importsIn(sourceFile);
    for (const specifier of rclSpecifiers(sourceFile)) {
      const asset = specifier.startsWith(RCL_PREFIX) ? specifier.slice(RCL_PREFIX.length).split("/")[0] : "";
      if (!allAssets.has(asset)) { unsupportedVersionImports++; continue; }
      const state = importVersion(specifier, allAssets.get(asset)).state;
      if (state !== "current-exact" && state !== "major-alias") unsupportedVersionImports++;
    }
    for (const entry of imports) {
      const usageCounts = referenceCounts(sourceFile, entry.bindings.map((local) => ({ local })));
      const liveBindings = entry.bindings.filter((binding) => (usageCounts.get(binding) ?? 0) > 0);
      if (liveBindings.length) imported.push({
        ...entry,
        bindings: liveBindings,
        file: relative(ROOT, file),
        version: allAssets.has(entry.asset)
          ? importVersion(entry.specifier, allAssets.get(entry.asset))
          : { requested: null, latest: null, state: "unclassified" },
      });
    }
    const sourceParts = relative(join(uiDir, "src"), file).split("/");
    const basename = file.slice(file.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "").toLowerCase();
    if (sourceParts[0] === "components") {
      localComponentSources.push({ file: relative(ROOT, file), kind: basename, sha256: createHash("sha256").update(source).digest("hex") });
    }
    const inComponentsUi = sourceParts.some((part, index) => part === "components" && sourceParts[index + 1] === "ui");
    if (inComponentsUi && KIT_NAMES.has(basename)) {
      const hash = createHash("sha256").update(source).digest("hex");
      localCopies.push({ file: relative(root, file), kind: basename, sha256: hash, absoluteFile: resolve(file) });
    }
    for (const request of moduleRequests(sourceFile)) {
      const importedFile = await resolveLocalModule(request.specifier, file, uiDir, aliases, resolvedSourceFiles);
      if (!importedFile) continue;
      const liveBindings = request.bindings.filter((binding) => binding.usageCount === null || binding.usageCount > 0 || binding.kind === "re-export");
      const entry = {
        file: relative(root, file),
        specifier: request.specifier,
        syntax: request.syntax,
        status: liveBindings.length || request.sideEffect ? "live" : "dead",
        symbols: request.sideEffect ? [{ imported: "(side effect)", local: null, kind: "side-effect", usageCount: 1 }] : request.bindings.map(({ imported, local, kind, usageCount }) => ({ imported, local, kind, usageCount })),
      };
      const requests = importerRequests.get(importedFile) ?? [];
      requests.push(entry);
      importerRequests.set(importedFile, requests);
    }
  }
  for (const copy of localCopies) {
    const byImporter = new Map();
    for (const request of importerRequests.get(copy.absoluteFile) ?? []) {
      const importer = byImporter.get(request.file) ?? { file: request.file, status: "dead", symbols: [], imports: [] };
      importer.imports.push({ specifier: request.specifier, syntax: request.syntax, status: request.status, symbols: request.symbols });
      importer.symbols.push(...request.symbols);
      if (request.status === "live") importer.status = "live";
      byImporter.set(request.file, importer);
    }
    copy.importers = [...byImporter.values()].map((importer) => ({
      ...importer,
      symbols: importer.symbols.sort((a, b) => `${a.local ?? ""}:${a.imported ?? ""}`.localeCompare(`${b.local ?? ""}:${b.imported ?? ""}`)),
      imports: importer.imports.sort((a, b) => a.specifier.localeCompare(b.specifier) || a.syntax.localeCompare(b.syntax)),
    })).sort((a, b) => a.file.localeCompare(b.file));
    copy.referenceStatus = copy.importers.some((entry) => entry.status === "live") ? "referenced" : "unreferenced";
    copy.orphan = copy.referenceStatus === "unreferenced";
    copy.importerCount = copy.importers.length;
    copy.liveImporterCount = copy.importers.filter((entry) => entry.status === "live").length;
    delete copy.absoluteFile;
  }
  const assets = [...new Set(imported.map((entry) => entry.asset))].sort();
  const components = assets.filter((asset) => componentAssets.has(asset));
  const componentNames = new Set([...componentAssets.keys()].map((name) => name.toLowerCase()));
  const unclassified = assets.filter((asset) => !componentAssets.has(asset));
  const declared = { ...(packageJson.dependencies ?? {}), ...(packageJson.devDependencies ?? {}) };
  const rclDeclared = Boolean(declared["@vrooli/react-component-library"]);
  sourceHasher.update(JSON.stringify(packageJson));
  sourceHasher.update(fingerprint);
  return {
    scenario,
    ownership: scenario === "react-component-library" ? "library-owned" : (declared.react && declared["react-dom"] ? "consumer" : "vanilla"),
    package: relative(root, join(uiDir, "package.json")),
    sourceFingerprint: sourceHasher.digest("hex"),
    rclDeclared,
    rclDeclaration: declared["@vrooli/react-component-library"] ?? null,
    sourceFiles: srcFiles.length,
    metrics,
    styleProps: styleProps.map((file) => ({ path: relative(root, join(uiDir, "src", file.path)).split("\\").join("/"), count: file.count, objectCount: file.objectCount })),
    adoptionMetrics: {
      ...metricsResult.adoption,
      localNameCollisions: localComponentSources.filter((file) => componentNames.has(file.kind)).length,
      unsupportedVersionImports,
    },
    scaffoldCandidates: scaffold,
    directImportCount: imported.length,
    distinctAssets: assets.length,
    distinctComponents: components.length,
    depth: {
      distinctComponents: components.length,
      importsPer1000CodeLines: metrics.codeLines ? Math.round((imported.filter((entry) => componentAssets.has(entry.asset)).length / metrics.codeLines) * 100000) / 100 : 0,
      rawControlRatio: metrics.codeLines ? Math.round((Object.values(metrics.rawControls).reduce((sum, count) => sum + count, 0) / metrics.codeLines) * 10000) / 10000 : 0,
    },
    assets,
    componentAssets: components,
    unclassifiedAssets: unclassified,
    adoptionDepth: components.length ? (components.length <= 3 ? "shallow" : "broad") : assets.length ? "scaffold-only" : "none",
    localComponentSourceFiles: localComponentSources.length,
    localKitCopies: localCopies,
    localComponentSources,
    imports: imported,
  };
}

function applyScaffoldMetrics(uis) {
  const byPath = new Map();
  for (const ui of uis) for (const file of ui.scaffoldCandidates) {
    const rows = byPath.get(file.path) ?? [];
    rows.push({ scenario: ui.scenario, ...file });
    byPath.set(file.path, rows);
  }
  const commonPaths = new Set([...byPath].filter(([, rows]) => rows.length >= 8).map(([path]) => path));
  const excess = new Map();
  for (const path of commonPaths) {
    const byHash = new Map();
    for (const row of byPath.get(path)) {
      const rows = byHash.get(row.hash) ?? [];
      rows.push(row);
      byHash.set(row.hash, rows);
    }
    for (const rows of byHash.values()) if (rows.length > 1) {
      for (const row of rows.sort((a, b) => a.scenario.localeCompare(b.scenario)).slice(1)) excess.set(row.scenario, (excess.get(row.scenario) ?? 0) + row.lines);
    }
  }
  for (const ui of uis) {
    const clones = ui.scaffoldCandidates.filter((file) => commonPaths.has(file.path));
    ui.metrics.scaffoldFiles = clones.length;
    ui.metrics.scaffoldLines = clones.reduce((total, file) => total + file.lines, 0);
    ui.metrics.scaffoldIdenticalExcess = excess.get(ui.scenario) ?? 0;
    delete ui.scaffoldCandidates;
  }
}

async function census() {
  const componentAssets = new Map();
  const allAssets = new Map();
  const manifestHashes = [];
  const libraryRoot = join(SCENARIOS, "react-component-library/library");
  for (const kind of ["components", "hooks", "primitives", "foundations", "services"]) {
    const assetRoot = join(libraryRoot, kind);
    for (const assetDir of await readdir(assetRoot, { withFileTypes: true })) {
      if (!assetDir.isDirectory()) continue;
      const manifest = await readJson(join(assetRoot, assetDir.name, "component.json"));
      if (!manifest?.assetKind) continue;
      allAssets.set(assetDir.name, manifest.latest ?? null);
      manifestHashes.push(`${kind}/${assetDir.name}:${createHash("sha256").update(JSON.stringify(manifest)).digest("hex")}`);
      if (manifest.assetKind === "component") componentAssets.set(assetDir.name, manifest.latest ?? null);
    }
  }
  const uis = [];
  for (const entry of await discoverScenarioUIs()) {
    uis.push(await analyzeUI(entry.scenario, entry.uiDir, entry.packageJson, componentAssets, ROOT, allAssets));
  }
  applyScaffoldMetrics(uis);
  const adoptionDepth = Object.fromEntries(["broad", "shallow", "scaffold-only", "none"].map((state) => [state, uis.filter((ui) => ui.adoptionDepth === state).length]));
  const countBy = (field) => Object.fromEntries([...new Set(uis.flatMap((ui) => ui[field]))].sort().map((asset) => [asset, uis.filter((ui) => ui[field].includes(asset)).length]));
  const depthBands = Object.fromEntries([["zero", 0, 0], ["1-3", 1, 3], ["4-10", 4, 10], ["11-25", 11, 25], ["26+", 26, Infinity]].map(([name, min, max]) => [name, uis.filter((ui) => ui.depth.distinctComponents >= min && ui.depth.distinctComponents <= max).length]));
  const componentImportVersionStates = Object.fromEntries(
    ["current-exact", "major-alias", "stale-exact", "stale-major", "unversioned", "unclassified"].map((state) => [
      state,
      uis.reduce(
        (total, ui) => total + ui.imports.filter((entry) => ui.componentAssets.includes(entry.asset) && entry.version.state === state).length,
        0,
      ),
    ]),
  );
  const adoptionRuleRegistry = await readJson(join(TOOL_DIR, "fleet-adoption-rules.json"));
  const adoptionLint = evaluateAdoptionRules(uis, adoptionRuleRegistry);
  const sourceInvariantRegistry = await readJson(join(TOOL_DIR, "fleet-source-invariants.json"));
  const sourceInvariants = await checkFleetSourceInvariants(SCENARIOS, sourceInvariantRegistry);
  const consumers = uis.filter((ui) => ui.ownership === "consumer");
  const average = (select) => Math.round(consumers.reduce((total, ui) => total + select(ui), 0) / Math.max(consumers.length, 1) * 10000) / 10000;
  const localCopyGroups = new Map();
  for (const ui of uis) for (const copy of ui.localKitCopies) {
    const key = `${copy.kind}:${copy.sha256}`;
    const files = localCopyGroups.get(key) ?? [];
    files.push({ scenario: ui.scenario, file: copy.file });
    localCopyGroups.set(key, files);
  }
  const groups = [...localCopyGroups].map(([key, files]) => {
    const [kind, sha256] = key.split(":");
    return { kind, sha256, files: files.length, uis: [...new Set(files.map((item) => item.scenario))].length, paths: files };
  }).sort((a, b) => b.files - a.files || a.kind.localeCompare(b.kind));
  const repeatedComponents = new Map();
  for (const ui of uis) for (const file of ui.localComponentSources) {
    const key = `${file.kind}:${file.sha256}`;
    const instances = repeatedComponents.get(key) ?? [];
    instances.push({ scenario: ui.scenario, file: file.file });
    repeatedComponents.set(key, instances);
  }
  const componentCopyGroups = [...repeatedComponents].map(([key, files]) => {
    const [kind, sha256] = key.split(":");
    return { kind, sha256, files: files.length, uis: [...new Set(files.map((item) => item.scenario))].length, paths: files };
  }).filter((group) => group.uis > 1).sort((a, b) => b.files - a.files || a.kind.localeCompare(b.kind));
  const kitFiles = uis.flatMap((ui) => ui.localKitCopies.map((copy) => ({ scenario: ui.scenario, ...copy })));
  const componentFiles = uis.flatMap((ui) => ui.localComponentSources);
  return {
    schema: "rcl-fleet-adoption-census/v2",
    measuredAt: new Date().toISOString(),
    evidenceLimit: "Source-only import and file census. A live import does not establish that a route renders it; runtime, build-output identity, and visual quality are not evaluated.",
    scope: { uis: uis.length, reactUIs: uis.filter((ui) => ui.ownership !== "vanilla").length, vanillaUIs: uis.filter((ui) => ui.ownership === "vanilla").length, libraryOwned: uis.filter((ui) => ui.ownership === "library-owned").length, definition: "scenario UI package exists; RCL imports are adoption evidence only for React UIs" },
    sourceFingerprint: createHash("sha256").update(uis.map((ui) => `${ui.scenario}:${ui.sourceFingerprint}`).sort().join("\n")).update(manifestHashes.sort().join("\n")).digest("hex"),
    totals: {
      rclDeclared: uis.filter((ui) => ui.rclDeclared).length,
      withLiveRclImport: uis.filter((ui) => ui.directImportCount > 0).length,
      adoptionDepth,
      ownershipGroups: Object.fromEntries(["consumer", "library-owned", "vanilla"].map((group) => [group, uis.filter((ui) => ui.ownership === group).length])),
      averageConsumerDepth: {
        distinctComponents: average((ui) => ui.depth.distinctComponents),
        importsPer1000CodeLines: average((ui) => ui.depth.importsPer1000CodeLines),
        rawControlRatio: average((ui) => ui.depth.rawControlRatio),
      },
      rclDirectImports: uis.reduce((total, ui) => total + ui.directImportCount, 0),
      directComponentAssets: uis.reduce((total, ui) => total + ui.componentAssets.length, 0),
      componentDepthBands: depthBands,
      importVersionStates: Object.fromEntries(["current-exact", "major-alias", "stale-exact", "stale-major", "unversioned", "unclassified"].map((state) => [state, uis.reduce((total, ui) => total + ui.imports.filter((entry) => entry.version.state === state).length, 0)])),
      componentImportVersionStates,
      componentImports: Object.values(componentImportVersionStates).reduce((total, count) => total + count, 0),
      uniqueAssetUse: countBy("assets"),
      uniqueComponentUse: countBy("componentAssets"),
      localComponentSourceFiles: componentFiles.length,
      metrics: {
        ...Object.fromEntries(Object.keys(emptyMetrics()).filter((metric) => metric !== "rawControls").map((metric) => [metric, uis.reduce((total, ui) => total + (typeof ui.metrics[metric] === "number" ? ui.metrics[metric] : 0), 0)])),
        inlineStyleObjects: uis.reduce((total, ui) => total + ui.styleProps.reduce((count, file) => count + file.objectCount, 0), 0),
      },
      rawControls: Object.fromEntries(RAW_CONTROLS.map((name) => [name, uis.reduce((total, ui) => total + ui.metrics.rawControls[name], 0)])),
      localComponentSourceUIs: new Set(componentFiles.map((item) => item.file.split("/ui/src/")[0])).size,
      exactRepeatedComponentGroups: componentCopyGroups.length,
      exactRepeatedComponentFiles: componentCopyGroups.reduce((total, group) => total + group.files, 0),
      exactComponentCopiesBeyondFirst: componentCopyGroups.reduce((total, group) => total + group.files - 1, 0),
      scaffoldAssetOnly: uis.filter((ui) => ui.adoptionDepth === "scaffold-only").length,
      localKitFiles: kitFiles.length,
      localKitUIs: new Set(kitFiles.map((item) => item.scenario)).size,
      localKitFilesWithLiveImporters: kitFiles.filter((item) => item.referenceStatus === "referenced").length,
      unreferencedLocalKitFiles: kitFiles.filter((item) => item.referenceStatus === "unreferenced").length,
      localKitProductionImporterRecords: kitFiles.reduce((total, item) => total + item.importerCount, 0),
      byteIdenticalLocalCopyGroups: groups.filter((group) => group.files > 1).length,
    },
    adoptionLint,
    sourceInvariants,
    kitDefinition: "Source files beneath a components/ui directory named button, input, card, textarea, or dialog; tests/stories are excluded. Each row includes source SHA-256, production source import requests resolved to that exact file, imported symbols and textual usage counts where available, and referenced/unreferenced status. Type-only imports are excluded; dynamic imports and require calls have unknown symbol counts. A zero live-import row is unreferenced/orphaned. SHA-256 groups identify byte-identical candidates, not proof of API equivalence.",
    componentCopyDefinition: "Production TS/JS source under src/components. Exact copy candidates share both basename and SHA-256 across different React UIs. This is evidence of duplicate text, not proof of shared API semantics or a suitable RCL replacement.",
    localCopies: { files: kitFiles, exactGroups: groups, componentSourceFiles: componentFiles.length, exactComponentGroups: componentCopyGroups },
    uis: uis.sort((a, b) => a.scenario.localeCompare(b.scenario)),
  };
}

export { analyzeUI, applyScaffoldMetrics, discoverScenarioUIs, enforceBudgets, evaluateAdoptionRules, importsIn, makeGate, moduleRequests, uiMetrics };

function evaluateAdoptionRules(uis, registry) {
  const consumers = uis.filter((ui) => ui.ownership === "consumer");
  const checks = (registry?.rules ?? []).map((rule) => {
    if (rule.id === "inline-style") {
      const countsByPath = new Map();
      const errors = [];
      for (const ui of consumers) {
        if (!Array.isArray(ui.styleProps)) {
          errors.push(`${ui.scenario}: missing source-current style prop inventory`);
          continue;
        }
        const inventoryTotal = ui.styleProps.reduce((total, file) => {
          if (!Number.isInteger(file.count) || file.count < 1 || typeof file.path !== "string") {
            errors.push(`${ui.scenario}: invalid style prop inventory row`);
            return total;
          }
          countsByPath.set(file.path, (countsByPath.get(file.path) ?? 0) + file.count);
          return total + file.count;
        }, 0);
        if (inventoryTotal !== (ui.metrics?.inlineStyles ?? 0)) errors.push(`${ui.scenario}: style prop inventory does not match metric`);
      }
      const exceptions = rule.exceptions;
      if (!Array.isArray(exceptions)) errors.push("inline-style exceptions must be an explicit array");
      const seen = new Set();
      let excepted = 0;
      for (const exception of Array.isArray(exceptions) ? exceptions : []) {
        const path = exception?.path;
        const reason = exception?.reason;
        const parts = typeof path === "string" ? path.split("/") : [];
        const canonicalPath = parts.length >= 5 && parts[0] === "scenarios" && parts[2] === "ui" && parts[3] === "src" && !parts.some((part) => !part || part === "." || part === "..") && /\.(?:tsx?|jsx?|mjs|cjs)$/i.test(parts.at(-1));
        const uniquePath = !seen.has(path);
        if (!canonicalPath) errors.push(`invalid exact consumer source path: ${String(path)}`);
        if (!uniquePath) errors.push(`duplicate style exception path: ${String(path)}`);
        seen.add(path);
        const reasonTypes = registry?.styleExceptionReasons ?? [];
        const validReason = typeof reason === "string" && reasonTypes.some((type) => reason.toLowerCase().startsWith(`${type.toLowerCase()}: `) && reason.slice(type.length + 2).trim().length >= 20);
        if (!validReason) {
          errors.push(`invalid style exception reason for ${String(path)}`);
        }
        const count = countsByPath.get(path) ?? 0;
        if (!count) errors.push(`stale or non-consumer style exception: ${String(path)}`);
        if (canonicalPath && uniquePath && count) excepted += count;
      }
      const total = [...countsByPath.values()].reduce((sum, count) => sum + count, 0);
      const observed = total - excepted;
      return {
        id: rule.id, measured: rule.measured, work: rule.work, observed, target: rule.target,
        total, excepted, exceptionErrors: errors, pass: observed <= rule.target && errors.length === 0,
      };
    }
    const observed = consumers.reduce((total, ui) => total + (rule.group === "ui" ? ui.metrics?.[rule.metric] ?? 0 : ui.adoptionMetrics?.[rule.metric] ?? 0), 0);
    return { id: rule.id, measured: rule.measured, work: rule.work, observed, target: rule.target, pass: observed <= rule.target };
  });
  return {
    schema: "rcl-fleet-adoption-lint/v1",
    scope: registry?.scope ?? "consumer scenario UIs",
    consumerUIs: consumers.length,
    passed: checks.every((check) => check.pass),
    checks,
    evidenceLimit: "Static source scan; utility and event-handler detection is syntactic and cannot establish runtime ownership or visual quality.",
  };
}

function summary(report) {
  const { totals, scope } = report;
  const metricLabels = [
    ["codeLines", "TS/TSX/JS code lines"], ["cssLines", "hand-written CSS lines"], ["testLines", "UI test lines"], ["inlineStyles", "JSX style props"], ["inlineStyleObjects", "JSX object style props"],
    ["hex", "hex literals outside token files"], ["paletteTokens", "Tailwind palette tokens"], ["layoutTokens", "Tailwind layout class tokens"], ["cssLayoutDeclarations", "CSS layout declarations"],
    ["tierAFiles", "Tier A duplicate files"], ["tierALines", "Tier A duplicate lines"], ["tierBFiles", "Tier B family files"], ["tierBLines", "Tier B family lines"],
    ["scaffoldFiles", "scaffold-path clone files"], ["scaffoldLines", "scaffold-path clone lines"], ["scaffoldIdenticalExcess", "byte-identical excess lines"],
    ["layoutFiles", "local layout-named files"], ["layoutLines", "local layout-file lines"], ["dialogFrameFiles", "hand-rolled dialog frame files"], ["dialogFrameLines", "hand-rolled dialog frame lines"],
  ];
  return [
    `UI fleet source census · ${scope.uis} UIs (${scope.reactUIs} React, ${scope.vanillaUIs} vanilla, ${scope.libraryOwned} library-owned)`,
    `Source fingerprint: ${report.sourceFingerprint}`,
    `Declarations ${totals.rclDeclared}; live imports ${totals.withLiveRclImport}; depth: ${Object.entries(totals.adoptionDepth).map(([band, count]) => `${band} ${count}`).join(", ")}.`,
    `Direct component depth: ${Object.entries(totals.componentDepthBands).map(([band, count]) => `${band}: ${count}`).join(" · ")}.`,
    `Mean consumer depth: ${totals.averageConsumerDepth.distinctComponents} components; ${totals.averageConsumerDepth.importsPer1000CodeLines} imports/1k code lines; raw-control ratio ${totals.averageConsumerDepth.rawControlRatio}.`,
    "Section 2.1 fleet metrics (per-UI rows are in JSON):",
    ...metricLabels.map(([key, label]) => `  ${label}: ${totals.metrics[key]}`),
    ...RAW_CONTROLS.map((name) => `  raw <${name}>: ${totals.rawControls[name]}`),
    `RCL version imports: ${Object.entries(totals.importVersionStates).map(([state, count]) => `${state}: ${count}`).join(" · ")}.`,
    `Selected local kit: ${totals.localKitFiles} files in ${totals.localKitUIs} UIs; ${totals.byteIdenticalLocalCopyGroups} byte-identical groups shared across multiple UIs.`,
    ...(report.fleetGate ? gateSummary(report.fleetGate) : []),
    ...(report.fleetGates ? report.fleetGates.flatMap((gate) => [
      `${gate.mode}: ${gate.passed ? "PASS" : "FAIL"}`,
      ...gate.checks.map((check) => `  ${check.id}: ${check.observed}/${check.target} · ${check.pass ? "PASS" : "FAIL"}`),
    ]) : []),
    ...(report.adoptionLint ? [
      `adoption lint: ${report.adoptionLint.passed ? "PASS" : "FAIL"} (${report.adoptionLint.consumerUIs} consumer UI rows)`,
      ...report.adoptionLint.checks.map((check) => `  ${check.id}: ${check.observed}/${check.target} · ${check.pass ? "PASS" : "FAIL"}`),
    ] : []),
    "Static source evidence only. Read the JSON for per-UI imports, paths, hashes, and residuals.",
  ].join("\n");
}

function makeGate(report, requireExact) {
  const versions = report.totals.componentImportVersionStates;
  const exactImports = versions["current-exact"];
  const checks = [
    {
      id: "rcl-component-depth-uis",
      target: report.scope.reactUIs - report.scope.libraryOwned,
      pass: report.uis.filter((ui) => ui.ownership === "consumer").every((ui) => ui.depth.distinctComponents > 0),
      observed: report.uis.filter((ui) => ui.ownership === "consumer" && ui.depth.distinctComponents > 0).length,
    },
    {
      id: "selected-local-kit-files",
      observed: report.totals.localKitFiles,
      target: 0,
      pass: report.totals.localKitFiles === 0,
    },
    {
      id: "stale-component-imports",
      observed: versions["stale-exact"] + versions["stale-major"] + versions.unversioned,
      target: 0,
      pass: versions["stale-exact"] + versions["stale-major"] + versions.unversioned === 0,
    },
  ];
  checks.push(...(report.adoptionLint?.checks ?? []));
  checks.push({ id: "fleet-source-invariants", observed: report.sourceInvariants.findings.length, target: 0, pass: report.sourceInvariants.passed, findings: report.sourceInvariants.findings, exceptionIds: report.sourceInvariants.exceptions.map((exception) => exception.id) });
  if (requireExact) {
    checks.push({
      id: "exact-current-component-imports",
      observed: exactImports,
      target: report.totals.componentImports,
      pass: exactImports === report.totals.componentImports,
    });
  }
  return {
    schema: "rcl-fleet-adoption-gate/v1",
    mode: requireExact ? "enforce-exact" : "enforce",
    passed: checks.every((check) => check.pass),
    checks,
    evidenceLimit: "Static source policy only. It does not prove route rendering, runtime identity, behavior, or visual quality.",
  };
}

function gateSummary(gate) {
  const budgetChecks = gate.checks.filter((check) => check.id.includes(":"));
  const failures = budgetChecks.filter((check) => !check.pass);
  return [
    ...gate.checks.filter((check) => !check.id.includes(":")).map((check) => `${check.id}: ${check.observed}/${check.target} · ${check.pass ? "PASS" : "FAIL"}`),
    `per-UI budget ratchet: ${failures.length ? "FAIL" : "PASS"} (${budgetChecks.length - failures.length}/${budgetChecks.length} metrics within budget)`,
    ...failures.slice(0, 10).map((check) => `  ${check.id}: ${check.observed}/${check.target} · FAIL`),
    ...gate.checks.filter((check) => check.id === "fleet-source-invariants").flatMap((check) => check.findings.slice(0, 20).map((finding) => `  ${finding.path}: ${finding.message}`)),
  ];
}

function flattenNumbers(value, prefix = "") {
  return Object.entries(value).flatMap(([key, item]) => {
    const path = prefix ? `${prefix}.${key}` : key;
    return item && typeof item === "object" ? flattenNumbers(item, path) : [[path, item]];
  });
}

async function enforceBudgets(report, budgetPath) {
  const source = await readJson(budgetPath);
  const budgets = source?.budgets ?? {};
  const checks = [];
  for (const ui of report.uis) {
    const allowed = budgets[ui.scenario];
    if (!allowed) {
      checks.push({ id: `budget:${ui.scenario}`, observed: "missing", target: "per-UI budget", pass: false });
      continue;
    }
    const allowedMetrics = new Map(flattenNumbers(allowed));
    for (const [metric, observed] of flattenNumbers(ui.metrics)) {
      const target = allowedMetrics.get(metric);
      checks.push({ id: `${ui.scenario}:${metric}`, observed, target: target ?? "missing", pass: typeof target === "number" && observed <= target });
    }
  }
  return { passed: checks.every((check) => check.pass), checks };
}

async function main(args) {
  if (args.includes("--help") || args.includes("-h")) {
    process.stdout.write(`Usage: node fleet-adoption-census.mjs [--summary] [--json-out <path>] [--adoption-lint] [--enforce] [--enforce-exact] [--all-modes] [--write-budgets [path]] [--budget-file <path>]\n\n--adoption-lint Fail only on the registered fleet adoption rules.\n--enforce       Fail if any per-UI metric exceeds its recorded budget, or adoption checks fail.\n--enforce-exact Also require every catalog component import to name its exact current release. Implies --enforce.\n--all-modes     Record both enforcement modes against the same census fingerprint.\n--write-budgets Snapshot current per-UI metric ceilings (the explicit baseline update operation).\n--budget-file   Read a different budget file for review or verification.\n--json-out      Write the full reproducible source report to a file.\n--summary       Print the section 2.1 table and a concise depth report.\n`);
    return;
  }
  const outFlag = args.indexOf("--json-out");
  const report = await census();
  if (args.includes("--adoption-lint") && !report.adoptionLint.passed) process.exitCode = 1;
  const budgetFlag = args.indexOf("--budget-file");
  const budgetPath = resolve(budgetFlag !== -1 && args[budgetFlag + 1] ? args[budgetFlag + 1] : join(TOOL_DIR, "fleet-adoption-budgets.json"));
  const budgetOut = args.indexOf("--write-budgets");
  if (budgetOut !== -1) {
    const budgets = Object.fromEntries(report.uis.map((ui) => [ui.scenario, ui.metrics]));
    const rows = Object.entries(budgets).map(([scenario, metrics], index, all) => `    ${JSON.stringify(scenario)}: ${JSON.stringify(metrics)}${index < all.length - 1 ? "," : ""}`);
    const json = `{\n  "schema": "rcl-fleet-adoption-budgets/v1",\n  "sourceFingerprint": ${JSON.stringify(report.sourceFingerprint)},\n  "capturedAt": ${JSON.stringify(report.measuredAt)},\n  "budgets": {\n${rows.join("\n")}\n  }\n}\n`;
    await writeFile(resolve(args[budgetOut + 1] && !args[budgetOut + 1].startsWith("--") ? args[budgetOut + 1] : budgetPath), json);
  }
  if (args.includes("--all-modes")) {
    report.fleetGates = [false, true].map((requireExact) => makeGate(report, requireExact));
    const budgetReport = await enforceBudgets(report, budgetPath);
    report.fleetGates.forEach((gate) => { gate.checks.push(...budgetReport.checks); gate.passed &&= budgetReport.passed; });
    if (!report.fleetGates.every((gate) => gate.passed)) process.exitCode = 1;
  } else if (args.includes("--enforce") || args.includes("--enforce-exact")) {
    const budgetReport = await enforceBudgets(report, budgetPath);
    report.fleetGate = makeGate(report, args.includes("--enforce-exact"));
    report.fleetGate.checks.push(...budgetReport.checks);
    report.fleetGate.passed &&= budgetReport.passed;
    if (!report.fleetGate.passed) process.exitCode = 1;
  }
  const json = `${JSON.stringify(report, null, 2)}\n`;
  if (outFlag !== -1 && args[outFlag + 1]) await writeFile(resolve(args[outFlag + 1]), json);
  if (args.includes("--summary")) process.stdout.write(`${summary(report)}\n`);
  else if (budgetOut !== -1) process.stdout.write(`Wrote per-UI metric budgets for ${report.uis.length} UIs to ${resolve(args[budgetOut + 1] && !args[budgetOut + 1].startsWith("--") ? args[budgetOut + 1] : budgetPath)}\n`);
  else if (outFlag === -1 || !args[outFlag + 1]) process.stdout.write(json);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main(process.argv.slice(2));
