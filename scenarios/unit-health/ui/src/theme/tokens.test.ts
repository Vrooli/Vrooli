import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const tokens = readFileSync(resolve(process.cwd(), "src/design-tokens.css"), "utf8");

const hex = (block: string, name: string) => {
  const value = block.match(new RegExp(`--${name}:\\s*(#[\\da-f]{6})`, "i"))?.[1];
  if (!value) throw new Error(`Missing color token --${name}`);
  return value;
};

const luminance = (color: string) => {
  const [red, green, blue] = color.match(/[\da-f]{2}/gi)!.map((part) => {
    const channel = parseInt(part, 16) / 255;
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
  });
  return red! * 0.2126 + green! * 0.7152 + blue! * 0.0722;
};

const contrast = (first: string, second: string) => {
  const values = [luminance(first), luminance(second)].sort((a, b) => b - a);
  return (values[0]! + 0.05) / (values[1]! + 0.05);
};

describe("Unit Health theme tokens", () => {
  it("keeps foreground and muted foreground readable against the surface in both themes", () => {
    const themes = [
      ["light", /:root\s*\{([^}]+)\}/],
      ["dark", /:root\[data-resolved-theme="dark"\],\s*\.dark\s*\{([^}]+)\}/],
    ] as const;

    for (const [name, pattern] of themes) {
      const block = tokens.match(pattern)?.[1];
      if (!block) throw new Error(`Missing ${name} theme tokens`);
      const surface = hex(block, "color-surface");
      expect(contrast(hex(block, "color-foreground"), surface), `${name} foreground`).toBeGreaterThanOrEqual(4.5);
      expect(contrast(hex(block, "color-muted-foreground"), surface), `${name} muted foreground`).toBeGreaterThanOrEqual(4.5);
    }
  });
});
