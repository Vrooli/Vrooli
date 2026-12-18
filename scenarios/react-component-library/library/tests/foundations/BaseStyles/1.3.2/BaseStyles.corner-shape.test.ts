import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const root = resolve(process.cwd(), "..");
const baseStyles = readFileSync(resolve(root, "library/foundations/BaseStyles/versions/1.3.5/BaseStyles.ts"), "utf8");
const baseTokens = readFileSync(resolve(root, "../../templates/design/_base/tokens.css"), "utf8");

describe("BaseStyles corner-shape theme contract", () => {
  it("has one rounded default in the library and shared design tokens", () => {
    expect(baseStyles).toMatch(/\/\* @tier Expression \*\/\s*--corner-shape:\s*round;/);
    expect(baseTokens).toMatch(/\/\* @tier Expression \*\/\s*--corner-shape:\s*round;/);
  });

  it("applies the selected theme shape without removing portable radii", () => {
    expect(baseStyles).toMatch(/:where\(\*\)\s*\{\s*corner-shape:\s*var\(--corner-shape,\s*round\);\s*\}/);
    expect(baseStyles).toContain("border-radius: var(--radius-control)");
  });
});
