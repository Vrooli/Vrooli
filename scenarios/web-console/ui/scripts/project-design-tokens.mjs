#!/usr/bin/env node
/** Generate the stable dark brand channels and semantic aliases used by Tailwind. */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const sourcePath = path.join(root, "src/design-tokens.css");
const projectionPath = path.join(root, "src/styles.css");
const start = "  /* aquila:brand-rgb-projection:start */";
const end = "  /* aquila:brand-rgb-projection:end */";
const brandAliasesStart = "  /* aquila:brand-aliases:start */";
const brandAliasesEnd = "  /* aquila:brand-aliases:end */";
const stableAliasesStart = "  /* aquila:stable-theme-brand-aliases:start */";
const stableAliasesEnd = "  /* aquila:stable-theme-brand-aliases:end */";
const args = new Set(process.argv.slice(2));
const check = args.has("--check");
if (args.size && !(args.size === 1 && check)) {
  console.error("Usage: node scripts/project-design-tokens.mjs [--check]");
  process.exit(2);
}

const source = fs.readFileSync(sourcePath, "utf8");
const style = fs.readFileSync(projectionPath, "utf8");
const darkRoot = source.match(/:root(?:,\n[^{}]*)?\s*\{([^}]*)\}/)?.[1];
if (!darkRoot) throw new Error("design-tokens.css is missing its base :root token block");
const mappings = [
  ["--wc-brand-background", "--color-background"],
  ["--wc-brand-surface", "--color-surface"],
  ["--wc-brand-surface-input", "--color-surface-input"],
  ["--wc-brand-foreground", "--color-foreground"],
  ["--wc-brand-text-secondary", "--color-text-secondary"],
  ["--wc-brand-text-faint", "--color-text-faint"],
  ["--wc-brand-primary", "--color-primary"],
  ["--wc-brand-primary-foreground", "--color-primary-foreground"],
  ["--wc-brand-border-default", "--color-border-default", "--color-border-default-alpha"],
  ["--wc-brand-border-hover", "--color-border-hover", "--color-border-hover-alpha"],
  ["--wc-brand-accent-border", "--color-accent-border", "--color-accent-border-alpha"],
  ["--wc-brand-accent-active", "--color-accent-active", "--color-accent-active-alpha"],
];
const aliasMappings = [
  ["--wc-surface-base", "--wc-brand-background"],
  ["--wc-surface-raised", "--wc-brand-surface"],
  ["--wc-surface-input", "--wc-brand-surface-input"],
  ["--wc-text-primary", "--wc-brand-foreground"],
  ["--wc-text-secondary", "--wc-brand-text-secondary"],
  ["--wc-text-muted", "--wc-brand-text-faint"],
  ["--wc-text-faint", "--wc-brand-text-faint"],
  ["--wc-border-default", "--wc-brand-border-default"],
  ["--wc-border-hover", "--wc-brand-border-hover"],
  ["--wc-accent", "--wc-brand-primary"],
  ["--wc-accent-fg", "--wc-brand-primary-foreground"],
  ["--wc-accent-border", "--wc-brand-accent-border"],
  ["--wc-accent-active", "--wc-brand-accent-active"],
];

function valueFor(token, alphaToken) {
  const escaped = token.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const matches = [...darkRoot.matchAll(new RegExp(`${escaped}:\\s*(#[0-9a-fA-F]{6})\\s*;`, "g"))];
  if (matches.length !== 1) {
    throw new Error(`${token} must have exactly one six-digit hex source value; found ${matches.length}`);
  }
  const hex = matches[0][1].slice(1);
  const channels = [0, 2, 4].map((offset) => Number.parseInt(hex.slice(offset, offset + 2), 16)).join(" ");
  if (!alphaToken) return channels;

  const alphaEscaped = alphaToken.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const alphaMatches = [...darkRoot.matchAll(new RegExp(`${alphaEscaped}:\\s*(0(?:\\.\\d+)?|1(?:\\.0+)?)\\s*;`, "g"))];
  if (alphaMatches.length !== 1) {
    throw new Error(`${alphaToken} must have exactly one alpha value from 0 to 1; found ${alphaMatches.length}`);
  }
  return `${channels} / ${alphaMatches[0][1]}`;
}

const generated = [start, ...mappings.map(([output, input, alpha]) => `  ${output}: ${valueFor(input, alpha)};`), end].join("\n");
const markerPattern = new RegExp(`${start.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\n[\\s\\S]*?${end.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`);
if (!markerPattern.test(style)) throw new Error("styles.css must contain exactly one brand RGB projection block");
const matches = style.match(new RegExp(markerPattern.source, "g")) ?? [];
if (matches.length !== 1) throw new Error(`expected one projection block, found ${matches.length}`);
let updated = style.replace(markerPattern, generated);

for (const [blockStart, blockEnd, label] of [
  [brandAliasesStart, brandAliasesEnd, "brand aliases"],
  [stableAliasesStart, stableAliasesEnd, "stable-theme brand aliases"],
]) {
  const pattern = new RegExp(`${blockStart.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\n[\\s\\S]*?${blockEnd.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`);
  const blocks = updated.match(new RegExp(pattern.source, "g")) ?? [];
  if (blocks.length !== 1) throw new Error(`expected one ${label} block, found ${blocks.length}`);
  const generatedAliases = [blockStart, ...aliasMappings.map(([output, input]) => `  ${output}: var(${input});`), blockEnd].join("\n");
  updated = updated.replace(pattern, generatedAliases);
}

if (check) {
  if (updated !== style) {
    console.error("Design token projection is stale; run `pnpm tokens:gen`.");
    process.exit(1);
  }
  console.log("Design token projection is current.");
} else {
  fs.writeFileSync(projectionPath, updated);
  console.log("Updated src/styles.css brand channels and aliases.");
}
