#!/usr/bin/env node
// BaseStyles owns values. token-map owns consumer names, never duplicate values.
import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';
import ts from 'typescript';
import { format } from 'prettier';
import { resolveLibrarySpecifier } from '../../../../packages/react-component-library/tooling/resolve-specifier.mjs';
const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const libraryRoot = resolve(uiRoot, '../library');
const argument = (name) => { const index = process.argv.indexOf(name); return index < 0 ? undefined : process.argv[index + 1]; };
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
// BaseStyles is the authority for token values; templates/design/_base/tokens.css
// mirrors them for the preview harness and the dictionary. Every key both files
// declare must agree: the mirror is rewritten from BaseStyles (keeping its own
// keys, order, comments and tiers) and each difference is named.
export function syncBaseTokens(baseSource, authority) {
  const css = postcss.parse(baseSource);
  const drift = [];
  css.walkRules((rule) => {
    if (rule.selector.trim() !== ':root') return;
    for (const declaration of rule.nodes.filter((node) => node.type === 'decl' && node.prop.startsWith('--'))) {
      const wanted = authority[declaration.prop];
      if (wanted === undefined || wanted === declaration.value) continue;
      drift.push({ name: declaration.prop, base: declaration.value, authority: wanted });
      declaration.value = wanted;
    }
  });
  return { source: css.toString(), drift };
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
// Two kinds of file derive from BaseStyles. The consumers inside this repo
// (design-tokens.css, the Tailwind theme, the _base mirror, the dictionary) are
// regenerated by this script, so being out of date is a fault: the build must not
// ship them. The Tokens library asset is different: it is a published release,
// so after BaseStyles publishes it lags until someone releases Tokens through
// the draft ladder. That lag is a true state with a next action, not a build
// fault, and failing the build on it would couple every restart to a second
// asset's publish. It is reported as a finding; `--strict-tokens` (what a Tokens
// release is proven with) makes it fatal.
export function classifyTokenDrift(driftedPaths, tokensPath, { strict = false } = {}) {
  const faults = [];
  const findings = [];
  for (const path of driftedPaths) {
    if (path !== tokensPath) faults.push(path);
    else if (strict) faults.push(path);
    else findings.push(`${path} lags BaseStyles; release Tokens through the draft ladder (node ui/scripts/design-token-generate.mjs --tokens-out <file>, then content-set and draft-publish).`);
  }
  return { faults, findings };
}
const TOKEN_SOURCE_SPECIFIER = '@vrooli/react-component-library/BaseStyles/1';

async function main() {
  const base = await resolveLibrarySpecifier(TOKEN_SOURCE_SPECIFIER, { libraryRoot });
  const currentTokens = await resolveLibrarySpecifier('@vrooli/react-component-library/Tokens/1', { libraryRoot });
  const { css, values } = readTokenCSS(await readFile(base.sourcePath, 'utf8'));
  const appCSS = postcss.parse(await readFile(join(uiRoot, 'src/app-tokens.css'), 'utf8'));
  const appValues = {};
  appCSS.walkDecls(/^--/, (decl) => {
    if (decl.prop in values) throw new Error(`App token duplicates library authority: ${decl.prop}`);
    appValues[decl.prop] = decl.value;
  });
  const mapping = JSON.parse(await readFile(join(uiRoot, 'token-map.json'), 'utf8'));
  // Generated files name the source by its major specifier, not the resolved
  // release folder: a BaseStyles patch that leaves every token value unchanged
  // must not register as drift (it would force a Tokens release for a comment).
  const source = TOKEN_SOURCE_SPECIFIER;
  const theme = { _generated: `node ui/scripts/design-token-generate.mjs from ${source}`, ...buildTheme(mapping.tailwindAliases, values, appValues) };
  const outputs = new Map([
    [join(uiRoot, 'src/design-tokens.css'), `/* Generated by node ui/scripts/design-token-generate.mjs from ${source}. DO NOT EDIT. */\n${css}`],
    [join(uiRoot, 'src/theme/tailwind.theme.json'), JSON.stringify(theme, null, 2) + '\n'],
  ]);
  const basePath = resolve(uiRoot, '../../../templates/design/_base/tokens.css');
  const synced = syncBaseTokens(await readFile(basePath, 'utf8'), values);
  if (process.argv.includes('--check') && synced.drift.length) {
    throw new Error(`templates/design/_base/tokens.css differs from BaseStyles (the authority):\n${synced.drift.map(({ name, base, authority }) => `  ${name}: _base has ${base}, BaseStyles has ${authority}`).join('\n')}\nRun node ui/scripts/design-token-generate.mjs to regenerate the mirror.`);
  }
  outputs.set(basePath, synced.source);
  const baseTokenSource = synced.source;
  const dictionaryPath = resolve(uiRoot, '../../../docs/design/TOKEN-DICTIONARY.md');
  const existingDictionary = await readFile(dictionaryPath, 'utf8');
  outputs.set(dictionaryPath, renderBaseTokenDictionary(baseTokenSource, existingDictionary, 'templates/design/_base/tokens.css'));
  const prior = await readFile(currentTokens.sourcePath, 'utf8');
  const version = argument('--tokens-version') ?? currentTokens.version;
  const header = prior.slice(0, prior.indexOf('*/') + 2).replace(/@version\s+\S+/, `@version ${version}`) + '\n/** @vrooliComponentSource react-component-library:Tokens */';
  const formatting = JSON.parse(await readFile(join(uiRoot, '.prettierrc.json'), 'utf8'));
  const tokenModule = await format(buildTokenModule(header, values, source), { ...formatting, parser: 'typescript' });
  const tokenOut = argument('--tokens-out');
  if (tokenOut) {
    if (resolve(tokenOut).startsWith(libraryRoot + '/')) throw new Error('Use content-set and draft-publish for catalog writes; tokens-out must be outside library/');
    await writeFile(tokenOut, tokenModule);
  } else outputs.set(currentTokens.sourcePath, tokenModule);
  const check = process.argv.includes('--check');
  const drifted = [];
  for (const [path, content] of outputs) {
    const current = await readFile(path, 'utf8').catch((error) => { if (error.code === 'ENOENT') return ''; throw error; });
    if (current === content) continue;
    if (check || path === currentTokens.sourcePath) drifted.push(path);
    else await writeFile(path, content);
  }
  const { faults, findings } = classifyTokenDrift(drifted.map((path) => relative(uiRoot, path)), relative(uiRoot, currentTokens.sourcePath), { strict: process.argv.includes('--strict-tokens') });
  for (const finding of findings) console.warn(`Finding: ${finding}`);
  if (faults.length) throw new Error(`Generated token drift: ${faults.join(', ')}. Regenerate consumers: node ui/scripts/design-token-generate.mjs.`);
  console.log(`Token ${check ? 'check' : 'generation'} passed${findings.length ? ' with a finding' : ''}: ${Object.keys(values).length} library defaults, ${Object.keys(appValues).length} app-local tokens; source ${source} (${relative(resolve(uiRoot, '..'), base.sourcePath)}).`);
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main().catch((error) => { console.error(error.message); process.exitCode = 1; });
