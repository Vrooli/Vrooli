#!/usr/bin/env node
// templates/design/_base/tokens.css owns values. token-map owns consumer names,
// never duplicate values. BaseStyles is migrating to a generated token block.
import { createHash } from 'node:crypto';
import { readFile, realpath, writeFile } from 'node:fs/promises';
import { basename, dirname, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';
import ts from 'typescript';
import { format } from 'prettier';
import { resolveLibrarySpecifier } from '../../../../packages/react-component-library/tooling/resolve-specifier.mjs';
const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const libraryRoot = resolve(uiRoot, '../library');
const argument = (name, args = process.argv) => { const index = args.indexOf(name); return index < 0 ? undefined : args[index + 1]; };
const reference = (name) => `var(${name})`;
export function readTokenCSS(source) {
  const ast = ts.createSourceFile('BaseStyles.ts', source, ts.ScriptTarget.Latest, true);
  let literal;
  const visit = (node) => {
    if (ts.isVariableDeclaration(node) && node.name.getText(ast) === 'baseStyles') {
      if (!node.initializer || !ts.isNoSubstitutionTemplateLiteral(node.initializer)) throw new Error('BaseStyles must declare a static CSS template');
      literal = node.initializer.text;
    }
    ts.forEachChild(node, visit);
  };
  visit(ast);
  if (!literal) throw new Error('BaseStyles CSS template is missing');
  const css = postcss.parse(literal);
  const output = postcss.root();
  const values = {};
  css.walkRules((rule) => {
    if (!rule.selector.includes(':root') && !rule.selector.split(',').some((selector) => selector.trim() === '.dark')) return;
    const declarations = rule.nodes.filter((node) => node.type === 'decl' && (node.prop.startsWith('--') || node.prop === 'color-scheme'));
    if (!declarations.length) return;
    let conditional = false;
    for (let parent = rule.parent; parent; parent = parent.parent) if (parent.type === 'atrule' && parent.name !== 'layer') conditional = true;
    if (!conditional && rule.selector === ':root') for (const declaration of declarations) if (declaration.prop.startsWith('--')) values[declaration.prop] = declaration.value;
    let generated = rule.clone({ nodes: declarations.map((node) => node.clone()) });
    for (let parent = rule.parent; parent && parent.type !== 'root'; parent = parent.parent) if (parent.type === 'atrule') generated = parent.clone({ nodes: [generated] });
    output.append(generated);
  });
  if (Object.keys(values).length === 0) throw new Error('BaseStyles declares no root tokens');
  return { css: output.toString().trim() + '\n', values };
}
export function readBaseTokenDictionary(source) {
  const css = postcss.parse(source);
  const tokens = [];
  css.walkRules((rule) => {
    if (rule.selector.trim() !== ':root') return;
    for (const declaration of rule.nodes.filter((node) => node.type === 'decl' && node.prop.startsWith('--'))) {
      const tier = declaration.prev()?.type === 'comment' ? declaration.prev().text.match(/@tier\s+(\w+)/)?.[1] : undefined;
      if (!tier) throw new Error(`Base token ${declaration.prop} is missing its @tier comment`);
      tokens.push({ name: declaration.prop, tier, value: declaration.value });
    }
  });
  if (!tokens.length) throw new Error('Base token source declares no root tokens');
  if (new Set(tokens.map(({ name }) => name)).size !== tokens.length) throw new Error('Base token source declares duplicate root token names');
  return tokens.sort((a, b) => a.name.localeCompare(b.name));
}
const BASE_STYLES_TOKEN_START = '/* rcl:canonical-tokens:begin */';
const BASE_STYLES_TOKEN_END = '/* rcl:canonical-tokens:end */';
export function renderBaseStylesTokenBlock(source, sourcePath = 'templates/design/_base/tokens.css') {
  const tokens = readBaseTokenDictionary(source);
  const declarations = tokens.map(({ name, value }) => `    ${name}: ${value};`).join('\n');
  const dark = postcss.parse(source).nodes.find((node) => node.type === 'rule' && node.selector.replace(/\s+/g, ' ') === ':root[data-resolved-theme="dark"], .dark');
  const darkDeclarations = dark?.nodes.filter((node) => node.type === 'decl' && (node.prop.startsWith('--') || node.prop === 'color-scheme')) ?? [];
  const darkValues = darkDeclarations.map(({ prop, value }) => `    ${prop}: ${value};`).join('\n');
  const darkBlock = darkValues
    ? `\n  ${dark.selector} {\n${darkValues}\n  }\n  @media (prefers-color-scheme: dark) {\n    :root:not([data-resolved-theme="light"]) {\n${darkValues.replace(/^/gm, '  ')}\n    }\n  }`
    : '';
  const sourceHash = createHash('sha256').update(source).digest('hex');
  return `${BASE_STYLES_TOKEN_START}\n/* Generated from ${sourcePath}; sha256=${sourceHash}. DO NOT EDIT. */\n@layer rcl.tokens {\n  :root {\n${declarations}\n    color-scheme: light;\n  }${darkBlock}\n}\n${BASE_STYLES_TOKEN_END}`;
}
export function replaceBaseStylesTokenBlock(baseStylesSource, tokenSource, sourcePath) {
  const ast = ts.createSourceFile('BaseStyles.ts', baseStylesSource, ts.ScriptTarget.Latest, true);
  let literal;
  let initializer;
  const visit = (node) => {
    if (ts.isVariableDeclaration(node) && node.name.getText(ast) === 'baseStyles') {
      initializer = node.initializer;
      if (!initializer || !ts.isNoSubstitutionTemplateLiteral(initializer)) throw new Error('BaseStyles must declare a static CSS template');
      literal = initializer.text;
    }
    ts.forEachChild(node, visit);
  };
  visit(ast);
  if (!literal || !initializer) throw new Error('BaseStyles CSS template is missing');
  const start = literal.indexOf(BASE_STYLES_TOKEN_START);
  const end = literal.indexOf(BASE_STYLES_TOKEN_END);
  if (start < 0 || end < start) throw new Error('BaseStyles must contain one ordered generated-token block before generation');
  if (literal.indexOf(BASE_STYLES_TOKEN_START, start + 1) >= 0 || literal.indexOf(BASE_STYLES_TOKEN_END, end + 1) >= 0) throw new Error('BaseStyles has duplicate generated-token markers');
  const outside = literal.slice(0, start) + literal.slice(end + BASE_STYLES_TOKEN_END.length);
  postcss.parse(outside).walkRules((rule) => {
    if (!rule.selectors.some((selector) => selector.startsWith(':root') || selector === '.dark')) return;
    const override = rule.nodes.find((node) => node.type === 'decl' && node.prop.startsWith('--'));
    if (override) throw new Error(`BaseStyles declares ${override.prop} outside the generated block. Move shared defaults to ${sourcePath ?? 'the token source'}.`);
  });
  const generated = renderBaseStylesTokenBlock(tokenSource, sourcePath);
  const replacement = `${literal.slice(0, start)}${generated}${literal.slice(end + BASE_STYLES_TOKEN_END.length)}`;
  const replacementLiteral = ts.factory.createNoSubstitutionTemplateLiteral(replacement, replacement);
  const printer = ts.createPrinter();
  return `${baseStylesSource.slice(0, initializer.getStart(ast))}${printer.printNode(ts.EmitHint.Unspecified, replacementLiteral, ast)}${baseStylesSource.slice(initializer.end)}`;
}
export function renderBaseTokenDictionary(source, existingDocument, sourcePath) {
  const tokens = readBaseTokenDictionary(source);
  const lines = existingDocument.trimEnd().split('\n');
  const descriptions = new Map();
  for (const line of lines) {
    const match = line.match(/^\| `(\-\-[^`]+)` \| [^|]+ \| `[^`]*` \| (.*?) \| (.*?) \|$/);
    if (match) descriptions.set(match[1], { meaning: match[2], use: match[3] });
  }
  const rows = tokens.map(({ name, tier, value }) => {
    const old = descriptions.get(name);
    const detail = old ?? (name.startsWith('--ease-') || name.startsWith('--dur-')
      ? { meaning: `Motion timing role for ${name.slice(2).replaceAll('-', ' ')}.`, use: 'Animating the named transition with the shared motion language.' }
      : { meaning: `Canonical design-system value for ${name.slice(2).replaceAll('-', ' ')}.`, use: 'Implementing the named shared component contract.' });
    return `| \`${name}\` | ${tier} | \`${value.replaceAll('|', '\\|')}\` | ${detail.meaning} | ${detail.use} |`;
  }).join('\n');
  const sourceHash = createHash('sha256').update(source).digest('hex');
  const headerIndex = lines.findIndex((line) => line.startsWith('| Property |'));
  if (headerIndex < 0) throw new Error('Token dictionary is missing its table header');
  const markerIndex = lines.findIndex((line) => line.startsWith('<!-- generated-token-table '));
  const startIndex = markerIndex < 0 ? headerIndex : markerIndex;
  const closingIndex = lines.indexOf('<!-- /generated-token-table -->');
  let endIndex = closingIndex;
  if (endIndex < 0) {
    endIndex = headerIndex;
    while (endIndex + 1 < lines.length && lines[endIndex + 1].startsWith('|')) endIndex++;
  }
  if (endIndex < headerIndex) throw new Error('Token dictionary generated block is malformed');
  const block = `<!-- generated-token-table source=${sourcePath} source-sha256=${sourceHash} -->\n| Property | Tier | Vrooli default | Meaning | Use when |\n|---|---|---|---|---|\n${rows}\n<!-- /generated-token-table -->`;
  const prefix = lines.slice(0, startIndex).join('\n');
  const suffix = lines.slice(endIndex + 1).join('\n');
  return `${prefix}${prefix ? '\n' : ''}${block}${suffix ? `\n${suffix}` : ''}\n`;
}
export function buildTheme(aliases, values, appValues) {
  const theme = structuredClone(aliases);
  const available = new Set([...Object.keys(values), ...Object.keys(appValues)]);
  for (const [name, definition] of Object.entries(theme.fontSize)) {
    const shorthand = values[`--text-${name === 'subheading' ? 'subtitle' : name}`] ?? '';
    const weight = shorthand.match(/^\d+/)?.[0];
    if (weight) definition[1].fontWeight = weight;
    if (values[`--text-${name}-tracking`]) definition[1].letterSpacing = reference(`--text-${name}-tracking`);
  }
  for (const match of JSON.stringify(theme).matchAll(/var\((--[\w-]+)\)/g)) if (!available.has(match[1])) throw new Error(`Tailwind alias references undeclared token ${match[1]}`);
  return theme;
}
// Public export names are compatibility mappings, not authored token values.
const tokenGroups = {
  "TOKEN_RAMPS": {
    "space": [
      "--space-4xs",
      "--space-3xs",
      "--space-2xs",
      "--space-xs",
      "--space-sm",
      "--space-md",
      "--space-lg",
      "--space-xl",
      "--space-2xl",
      "--space-4xl"
    ],
    "text": [
      "--text-display",
      "--text-title",
      "--text-heading",
      "--text-body",
      "--text-label",
      "--text-caption",
      "--text-code",
      "--text-overline"
    ],
    "radius": [
      "--radius-control",
      "--radius-panel",
      "--radius-sheet",
      "--radius-overlay",
      "--radius-pill"
    ],
    "elevation": [
      "--elev-flat",
      "--elev-subtle",
      "--elev-raised",
      "--elev-floating",
      "--elev-overlay",
      "--elev-modal"
    ],
    "layer": [
      "--layer-base",
      "--layer-raised",
      "--layer-sticky",
      "--layer-dropdown",
      "--layer-menu",
      "--layer-popover",
      "--layer-overlay",
      "--layer-modal",
      "--layer-toast",
      "--layer-tooltip",
      "--layer-alert"
    ],
    "motion": [
      "--dur-instant",
      "--dur-fast",
      "--dur-quick",
      "--dur-normal",
      "--dur-moderate",
      "--dur-slow",
      "--dur-deliberate",
      "--dur-enter"
    ]
  },
  "SEMANTIC_TOKENS": {
    "background": "--color-background",
    "foreground": "--color-foreground",
    "surface": "--color-surface",
    "surfaceMuted": "--color-surface-muted",
    "border": "--color-border",
    "muted": "--color-muted-foreground",
    "primary": "--color-primary",
    "primaryForeground": "--color-primary-foreground",
    "accent": "--color-accent",
    "success": "--color-success",
    "warning": "--color-warning",
    "danger": "--color-danger",
    "info": "--color-info",
    "focus": "--color-focus"
  },
  "PROVENANCE_TOKENS": {
    "measured": "--provenance-measured",
    "cached": "--provenance-cached",
    "sample": "--provenance-sample",
    "absent": "--provenance-absent",
    "glow": "--glow-primary"
  },
  "COMPONENT_TOKENS": {
    "controlSize": "--control-size-md",
    "controlRadius": "--control-radius",
    "controlPadding": "--control-padding",
    "panelRadius": "--panel-radius",
    "panelPadding": "--panel-padding",
    "focusRing": "--focus-ring"
  },
  "TEXT_STYLES": {
    "display": "--text-display",
    "title": "--text-title",
    "heading": "--text-heading",
    "body": "--text-body",
    "label": "--text-label",
    "caption": "--text-caption",
    "code": "--text-code",
    "overline": "--text-overline",
    "wall": "--text-wall"
  }
};
export function buildTokenModule(header, values, source) {
  const declarations = Object.entries(tokenGroups).map(([name, definition]) => {
    const mapped = JSON.stringify(definition, null, 2).replace(/"(--[\w-]+)"/g, (_, token) => {
      if (!(token in values)) throw new Error(`Tokens public API references undeclared ${token}`);
      return JSON.stringify(reference(token));
    });
    return `export const ${name} = ${mapped} as const;`;
  });
  return `${header}\n// Code generated by node ui/scripts/design-token-generate.mjs; DO NOT EDIT.\n// Source: ${source}\n${declarations.join('\n\n')}\n\nexport type TextStyle = keyof typeof TEXT_STYLES;\nexport const TOKEN_VALUES = ${JSON.stringify(values, null, 2)} as const;\nexport const tokens = { ramps: TOKEN_RAMPS, semantic: SEMANTIC_TOKENS, component: COMPONENT_TOKENS, text: TEXT_STYLES } as const;\n`;
}
// Consumer outputs and the BaseStyles token block derive from _base/tokens.css.
// The Tokens library asset is a published release, so it may lag until someone
// releases it through the draft ladder. That lag is a finding by default;
// `--strict-tokens` (used to prove a Tokens release) makes it fatal.
export function classifyTokenDrift(driftedPaths, tokensPath, { strict = false } = {}) {
  const faults = [];
  const findings = [];
  for (const path of driftedPaths) {
    if (path !== tokensPath) faults.push(path);
    else if (strict) faults.push(path);
    else findings.push(`${path} lags templates/design/_base/tokens.css; release Tokens through the draft ladder (node ui/scripts/design-token-generate.mjs --tokens-out <file>, then content-set and draft-publish).`);
  }
  return { faults, findings };
}

export function renderTailwindV4Theme(theme) {
  const colors = theme?.colors;
  if (!colors || typeof colors !== 'object' || Array.isArray(colors)) {
    throw new TypeError('Tailwind theme must define semantic app colors');
  }
  const entries = Object.entries(colors);
  if (!entries.length || entries.some(([name, value]) => !/^app-[\w-]+$/.test(name) || typeof value !== 'string' || !value.trim())) {
    throw new TypeError('Tailwind app colors must be non-empty app-* color roles');
  }
  return `/* Generated by node ui/scripts/design-token-generate.mjs. DO NOT EDIT. */\n@theme {\n${entries.map(([name, value]) => `  --color-${name}: ${value};`).join('\n')}\n}\n`;
}
const TOKEN_SOURCE_SPECIFIER = '@vrooli/react-component-library/BaseStyles/1';
const TOKEN_SOURCE_PATH = 'templates/design/_base/tokens.css';

async function realPathForOutput(path) {
  let candidate = resolve(path);
  const missing = [];
  while (true) {
    try {
      return resolve(await realpath(candidate), ...missing);
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
      const parent = dirname(candidate);
      if (parent === candidate) throw error;
      missing.unshift(basename(candidate));
      candidate = parent;
    }
  }
}

async function isWithin(root, path) {
  const fromRoot = relative(await realpath(root), await realPathForOutput(path));
  return fromRoot === '' || (fromRoot !== '..' && !fromRoot.startsWith(`..${sep}`));
}

async function assertNoOpenTokenDrafts(root) {
  for (const [asset, label] of [['BaseStyles', 'BaseStyles'], ['Tokens', 'the token source']]) {
    try {
      const manifest = JSON.parse(await readFile(join(root, 'foundations', asset, 'component.json'), 'utf8'));
      if (manifest.draft) throw new Error(`Token generation is blocked while an open draft touches ${label}; finish or close that draft first.`);
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
  }
}

export async function main({
  args = process.argv,
  roots = {},
  resolveAsset = resolveLibrarySpecifier,
  read = readFile,
  write = writeFile,
  log = console.log,
  warn = console.warn,
} = {}) {
  const commandUIRoot = roots.uiRoot ?? uiRoot;
  const commandLibraryRoot = roots.libraryRoot ?? libraryRoot;
  await assertNoOpenTokenDrafts(commandLibraryRoot);
  const guardedWrite = async (path, content) => {
    if (await isWithin(commandLibraryRoot, path)) throw new Error(`Token generator cannot write under library/: ${path}`);
    return write(path, content);
  };
  const base = await resolveAsset(TOKEN_SOURCE_SPECIFIER, { libraryRoot: commandLibraryRoot });
  const currentTokens = await resolveAsset('@vrooli/react-component-library/Tokens/1', { libraryRoot: commandLibraryRoot });
  const baseTokenPath = resolve(commandUIRoot, '../../../templates/design/_base/tokens.css');
  const baseTokenSource = await read(baseTokenPath, 'utf8');
  const tokenValues = Object.fromEntries(readBaseTokenDictionary(baseTokenSource).map(({ name, value }) => [name, value]));
  const currentBaseStyles = await read(base.sourcePath, 'utf8');
  const generatedBaseStyles = replaceBaseStylesTokenBlock(currentBaseStyles, baseTokenSource, TOKEN_SOURCE_PATH);
  const { css, values } = readTokenCSS(generatedBaseStyles);
  const sourceNames = Object.keys(tokenValues).sort();
  const generatedNames = Object.keys(values).sort();
  if (JSON.stringify(generatedNames) !== JSON.stringify(sourceNames)) {
    const missing = sourceNames.filter((name) => !(name in values));
    const extra = generatedNames.filter((name) => !(name in tokenValues));
    throw new Error(`BaseStyles root token set differs from templates/design/_base/tokens.css; missing: ${missing.join(', ') || 'none'}; extra: ${extra.join(', ') || 'none'}. Reconcile the source vocabulary before generating consumers.`);
  }
  const appCSS = postcss.parse(await read(join(commandUIRoot, 'src/app-tokens.css'), 'utf8'));
  const appValues = {};
  appCSS.walkDecls(/^--/, (decl) => {
    if (decl.prop in tokenValues) throw new Error(`App token duplicates shared authority: ${decl.prop}`);
    appValues[decl.prop] = decl.value;
  });
  const mapping = JSON.parse(await read(join(commandUIRoot, 'token-map.json'), 'utf8'));
  const source = TOKEN_SOURCE_PATH;
  const theme = { _generated: `Generated by node ui/scripts/design-token-generate.mjs from ${source}. DO NOT EDIT.`, ...buildTheme(mapping.tailwindAliases, tokenValues, appValues) };
  const outputs = new Map([
    [join(commandUIRoot, 'src/design-tokens.css'), `/* Generated by node ui/scripts/design-token-generate.mjs from ${source}. DO NOT EDIT. */\n${css}`],
    [join(commandUIRoot, 'src/theme/tailwind.theme.json'), JSON.stringify(theme, null, 2) + '\n'],
    [join(commandUIRoot, 'src/theme/tailwind-v4.css'), renderTailwindV4Theme(theme)],
  ]);
  const baseStylesOut = argument('--base-styles-out', args);
  const check = args.includes('--check');
  if (baseStylesOut && await isWithin(commandLibraryRoot, baseStylesOut)) throw new Error(`Token generator cannot write under library/: ${baseStylesOut}`);
  if (check) outputs.set(base.sourcePath, generatedBaseStyles);
  else if (generatedBaseStyles !== currentBaseStyles && !baseStylesOut) {
    throw new Error(`BaseStyles needs the generated token block. Export it with --base-styles-out <file>, then use content-set and draft-publish.`);
  }
  const dictionaryPath = resolve(commandUIRoot, '../../../docs/design/TOKEN-DICTIONARY.md');
  const existingDictionary = await read(dictionaryPath, 'utf8');
  outputs.set(dictionaryPath, renderBaseTokenDictionary(baseTokenSource, existingDictionary, TOKEN_SOURCE_PATH));
  const prior = await read(currentTokens.sourcePath, 'utf8');
  const version = argument('--tokens-version', args) ?? currentTokens.version;
  const header = prior.slice(0, prior.indexOf('*/') + 2).replace(/@version\s+\S+/, `@version ${version}`) + '\n/** @vrooliComponentSource react-component-library:Tokens */';
  const formatting = JSON.parse(await read(join(commandUIRoot, '.prettierrc.json'), 'utf8'));
  const tokenModule = await format(buildTokenModule(header, values, `${source}; sha256=${createHash("sha256").update(baseTokenSource).digest("hex")}`), { ...formatting, parser: 'typescript' });
  const tokenOut = argument('--tokens-out', args);
  if (tokenOut) {
    if (await isWithin(commandLibraryRoot, tokenOut)) throw new Error(`Token generator cannot write under library/: ${tokenOut}`);
    if (check) outputs.set(resolve(tokenOut), tokenModule);
    else await guardedWrite(tokenOut, tokenModule);
  } else outputs.set(currentTokens.sourcePath, tokenModule);
  if (baseStylesOut && !check) await guardedWrite(baseStylesOut, generatedBaseStyles);
  else if (baseStylesOut && check) outputs.set(resolve(baseStylesOut), generatedBaseStyles);
  const drifted = [];
  for (const [path, content] of outputs) {
    const current = await read(path, 'utf8').catch((error) => { if (error.code === 'ENOENT') return ''; throw error; });
    if (current === content) continue;
    if (check || path === currentTokens.sourcePath || path === base.sourcePath) drifted.push(path);
    else await guardedWrite(path, content);
  }
  const { faults, findings } = classifyTokenDrift(drifted.map((path) => relative(commandUIRoot, path)), relative(commandUIRoot, currentTokens.sourcePath), { strict: args.includes('--strict-tokens') });
  for (const finding of findings) warn(`Finding: ${finding}`);
  if (faults.length) throw new Error(`Generated token drift: ${faults.join(', ')}. Regenerate consumers: node ui/scripts/design-token-generate.mjs.`);
  log(`Token ${check ? 'check' : 'generation'} passed${findings.length ? ' with a finding' : ''}: ${Object.keys(tokenValues).length} shared defaults, ${Object.keys(appValues).length} app-local tokens; source ${source}.`);
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main().catch((error) => { console.error(error.message); process.exitCode = 1; });
