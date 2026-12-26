import assert from "node:assert/strict";
import { createRequire } from "node:module";
import test from "node:test";
import { scenarioTailwindConfig } from "./scenario-tailwind-preset.mjs";

const requireRclUi = createRequire(new URL("../../../scenarios/react-component-library/ui/package.json", import.meta.url));
const tailwindcss = requireRclUi("tailwindcss");
const postcss = requireRclUi("postcss");

async function compile(profile, classes) {
  const config = scenarioTailwindConfig(profile);
  config.content = [{ raw: `<div class="${classes}"></div>`, extension: "html" }];
  const result = await postcss([tailwindcss(config)]).process("@tailwind utilities;", { from: undefined });
  return result.css;
}

test("profile-free consumers receive CSS variable-backed semantic app colors", async () => {
  const css = await compile({}, "bg-app-primary text-app-foreground border-app-border");

  assert.match(css, /background-color:\s*color-mix\(in srgb, var\(--color-primary\)/);
  assert.match(css, /color:\s*color-mix\(in srgb, var\(--color-foreground\)/);
  assert.match(css, /border-color:\s*color-mix\(in srgb, var\(--color-border\)/);
});

test("profile colors extend semantic aliases without replacing caller overrides", async () => {
  const css = await compile({ extend: { colors: { brand: "#e11d48", "app-primary": "#7c3aed" } } }, "bg-app-primary text-app-foreground bg-brand");

  assert.match(css, /\.bg-app-primary\s*\{\s*--tw-bg-opacity:\s*1;\s*background-color:\s*rgb\(124 58 237\s*\/\s*var\(--tw-bg-opacity, 1\)\)/);
  assert.match(css, /\.text-app-foreground\s*\{\s*--tw-text-opacity:\s*1;\s*color:\s*color-mix\(in srgb, var\(--color-foreground\)/);
  assert.match(css, /\.bg-brand\s*\{/);
});

test("theme-based consumers receive aliases while keeping base and extended color overrides", async () => {
  const css = await compile({
    theme: {
      colors: { brand: "#e11d48", "app-primary": "#7c3aed" },
      extend: { colors: { "app-success": "#15803d" } },
    },
  }, "bg-app-primary text-app-foreground bg-app-success bg-brand");

  assert.match(css, /\.bg-app-primary\s*\{[^}]*rgb\(124 58 237/);
  assert.match(css, /\.text-app-foreground\s*\{[^}]*var\(--color-foreground\)/);
  assert.match(css, /\.bg-app-success\s*\{[^}]*rgb\(21 128 61/);
  assert.match(css, /\.bg-brand\s*\{/);
});

test("semantic aliases support slash opacity and rgba alpha placeholders remain intact", async () => {
  const css = await compile({
    colorOpacity: true,
    extend: {
      colors: {
        slate: { 50: "rgba(var(--slate-50), <alpha-value>)" },
        brand: "#e11d48",
      },
    },
  }, "bg-app-primary/50 bg-slate-50/25 bg-brand/50");

  assert.match(css, /\.bg-app-primary\\\/50\s*\{[^}]*color-mix\(in srgb, var\(--color-primary\) calc\(0\.5 \* 100%\), transparent\)/);
  assert.match(css, /\.bg-slate-50\\\/25\s*\{[^}]*rgba\(var\(--slate-50\), 0\.25\)/);
  assert.match(css, /\.bg-brand\\\/50\s*\{[^}]*color-mix\(in srgb, #e11d48 calc\(0\.5 \* 100%\), transparent\)/);
});
