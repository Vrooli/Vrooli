import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// The AA claim for the text-on-surface token pairs, pinned. Values come from
// the shipped sources, not from copies in this file: BaseStyles owns them and
// templates/design/_base/tokens.css must carry the same values (the harness
// paints previews from it).
const root = resolve(process.cwd(), "..");
const baseStyles = readFileSync(resolve(root, "library/foundations/BaseStyles/versions/1.3.2/BaseStyles.ts"), "utf8");
const baseTokens = readFileSync(resolve(root, "../../templates/design/_base/tokens.css"), "utf8");

type Rgb = [number, number, number];
const declarations = (css: string) =>
  Object.fromEntries(Array.from(css.matchAll(/(--[\w-]+):\s*([^;]+);/g), (match) => [match[1]!, match[2]!.trim()]));

const lightBlock = baseStyles.match(/rcl:canonical-tokens:begin \*\/[\s\S]*?:root \{([\s\S]*?)\n  \}/)![1]!;
const darkBlock = baseStyles.match(/:root\[data-resolved-theme="dark"\],\s*\.dark \{([\s\S]*?)\n\}/)![1]!;
const light = declarations(lightBlock);
const dark = { ...light, ...declarations(darkBlock) };

// A translucent colour (rgba) is painted over something: `over` is that backdrop.
function resolveColor(value: string, tokens: Record<string, string>, over: Rgb = [255, 255, 255]): Rgb {
  const trimmed = value.trim();
  const rgba = trimmed.match(/^rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\s*\)$/);
  if (rgba) {
    const alpha = Number(rgba[4]);
    return [1, 2, 3].map((i) => Number(rgba[i]) * alpha + over[i - 1]! * (1 - alpha)) as Rgb;
  }
  const reference = trimmed.match(/^var\((--[\w-]+)\)$/);
  if (reference) return resolveColor(tokens[reference[1]!]!, tokens, over);
  const hex = trimmed.match(/^#([0-9a-f]{6})$/i);
  if (hex) return [0, 2, 4].map((i) => Number.parseInt(hex[1]!.slice(i, i + 2), 16)) as Rgb;
  const mix = trimmed.match(/^color-mix\(in srgb,\s*(.+?)\s+(\d+)%,\s*(.+)\)$/);
  if (mix) {
    const share = Number(mix[2]) / 100;
    const a = resolveColor(mix[1]!, tokens);
    const b = resolveColor(mix[3]!, tokens);
    return a.map((channel, index) => channel * share + b[index]! * (1 - share)) as Rgb;
  }
  throw new Error(`cannot resolve ${value}`);
}

const luminance = ([r, g, b]: Rgb) => {
  const channel = (v: number) => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4);
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
};
const contrast = (a: Rgb, b: Rgb) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi! + 0.05) / (lo! + 0.05);
};

// Design kits override tokens (templates/design/<kit>/adapters/...). Each kit's
// own muted and tone text pairs are held to the same bar against that kit's
// own surfaces. Kits whose text colours are authored as other colour syntaxes
// than hex/var/color-mix are reported as unresolved, never silently skipped.
const kitRoot = resolve(root, "../../templates/design");
const KIT_BLOCKS: Record<string, { light: RegExp; dark?: RegExp }> = {
  "switchboard-console": { light: /^:root \{([\s\S]*?)\n\}/m, dark: /^:root\[data-resolved-theme="dark"\][^{]*\{([\s\S]*?)\n\}/m },
  "vrooli-default": { light: /^:root \{([\s\S]*?)\n\}/m, dark: /^\.dark \{([\s\S]*?)\n\}/m },
  "vrooli-conversion-landing": { light: /^:root \{([\s\S]*?)\n\}/m },
};
// vrooli-command-display is not pinned here: its surfaces are translucent
// (rgba over a themed backdrop) and its six display themes swap the palette,
// so a single resolved pair per token would be a guess, not a measurement.
const baseRoot = declarations(baseTokens.match(/:root \{([\s\S]*?)\n\}/)![1]!);

const SURFACES = ["--color-background", "--color-surface", "--color-surface-raised", "--color-surface-muted", "--color-surface-sunken"];
// Each tone's own tint, 10-16% over the surface, is what badges, banners and
// avatars paint behind the tone's text colour.
const TONES: Record<string, string> = {
  success: "--color-success-foreground",
  warning: "--color-warning-foreground",
  danger: "--color-danger-foreground",
  info: "--color-info-foreground",
  primary: "--color-primary-text",
};
const TINTS = [10, 12, 14, 16];

for (const [theme, tokens] of [["light", light], ["dark", dark]] as const) {
  const color = (name: string) => resolveColor(tokens[name]!, tokens);
  describe(`${theme} theme text pairs hold AA (4.5:1)`, () => {
    it.each(SURFACES)("muted-foreground on %s", (surface) => {
      expect(contrast(color("--color-muted-foreground"), color(surface))).toBeGreaterThanOrEqual(4.5);
    });
    it.each(SURFACES)("foreground on %s", (surface) => {
      expect(contrast(color("--color-foreground"), color(surface))).toBeGreaterThanOrEqual(4.5);
    });
    for (const [tone, textToken] of Object.entries(TONES)) {
      it(`${textToken} on the surfaces and on every ${tone} tint`, () => {
        const text = color(textToken);
        for (const surface of SURFACES) expect(contrast(text, color(surface))).toBeGreaterThanOrEqual(4.5);
        const toneColor = tone === "primary" ? "--color-primary" : `--color-${tone}`;
        for (const tint of TINTS) {
          const fill = resolveColor(`color-mix(in srgb, var(${toneColor}) ${tint}%, var(--color-surface))`, tokens);
          expect(contrast(text, fill), `${tint}% tint`).toBeGreaterThanOrEqual(4.5);
        }
      });
    }
  });
}

describe("single source", () => {
  it("templates/design/_base/tokens.css carries BaseStyles' light values for every token it declares", () => {
    const base = declarations(baseTokens.match(/:root \{([\s\S]*?)\n\}/)![1]!);
    const drift = Object.keys(base).filter((name) => light[name] !== undefined && light[name] !== base[name]);
    expect(drift).toEqual([]);
  });
  it("declares the new text tokens in both sources", () => {
    for (const name of ["--color-info-foreground", "--color-primary-text"]) {
      expect(light[name]).toBeDefined();
      expect(baseTokens).toContain(name);
    }
  });
});

describe("kit overrides hold the same pairs", () => {
  const failures: string[] = [];
  for (const [kit, blocks] of Object.entries(KIT_BLOCKS)) {
    const css = readFileSync(resolve(kitRoot, kit, "adapters/react-vite-tailwind/tokens.css"), "utf8");
    const themes: Array<[string, Record<string, string>]> = [["light", { ...baseRoot, ...declarations(css.match(blocks.light)![1]!) }]];
    if (blocks.dark) themes.push(["dark", { ...themes[0]![1], ...declarations(css.match(blocks.dark)![1]!) }]);
    for (const [theme, tokens] of themes) {
      const page = resolveColor(tokens["--color-background"]!, tokens);
      for (const surface of SURFACES) {
        for (const text of ["--color-muted-foreground", ...Object.values(TONES)]) {
          try {
            const painted = resolveColor(tokens[surface]!, tokens, page);
            const ratio = contrast(resolveColor(tokens[text]!, tokens, painted), painted);
            if (ratio < 4.5) failures.push(`${kit} ${theme} ${text} on ${surface}: ${ratio.toFixed(2)}`);
          } catch (error) {
            failures.push(`${kit} ${theme} ${text} on ${surface}: unresolved (${(error as Error).message})`);
          }
        }
      }
    }
  }
  // Known debt, named so it can only shrink: the switchboard-console kit's own
  // light muted text (#697772) is below AA on its tinted surfaces. Fixing it is
  // a kit design decision (a value near #5a6863 clears every surface).
  const KNOWN_KIT_DEBT = [
    "switchboard-console light --color-muted-foreground on --color-background: 4.24",
    "switchboard-console light --color-muted-foreground on --color-surface-muted: 3.96",
    "switchboard-console light --color-muted-foreground on --color-surface-sunken: 4.04",
  ];
  it("lists no pair below 4.5:1 beyond the named kit debt", () => {
    expect(failures, "switchboard-console light muted text is below AA on its tinted surfaces: set --color-muted-foreground to #5a6863 in templates/design/switchboard-console/adapters/react-vite-tailwind/tokens.css, then delete KNOWN_KIT_DEBT").toEqual(KNOWN_KIT_DEBT);
  });
});
