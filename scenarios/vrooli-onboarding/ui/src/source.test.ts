import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { findHardcodedStrings } from "../scripts/strings-check.mjs";
import en from "./i18n/locales/en.json";

const SRC = __dirname;
const SCENARIOS = path.resolve(SRC, "../../..");

const files = (folder: string): string[] =>
  readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(folder, entry.name);
    if (entry.isDirectory()) return entry.name === "test-utils" ? [] : files(full);
    return /\.(tsx?|json|css)$/.test(entry.name) && !/\.test\./.test(entry.name) ? [full] : [];
  });

describe("the source", () => {
  it("names no app", () => {
    const ids = readdirSync(SCENARIOS, { withFileTypes: true }).filter((entry) => entry.isDirectory() && entry.name.includes("-")).map((entry) => entry.name);
    expect(ids.length).toBeGreaterThan(50);
    const found = files(SRC).flatMap((file) => {
      // Not apps on a screen: the packages we import, and our own name for whoever embeds us.
      const text = readFileSync(file, "utf8").replaceAll(/from "@vrooli\/proto-types\/[^"]+"|@vrooli\/react-component-library|react-component-library:|appId: "vrooli-onboarding"/g, "");
      return ids.filter((id) => new RegExp(`(?<![\\w-])${id}(?![\\w-])`).test(text)).map((id) => `${path.relative(SRC, file)}: ${id}`);
    });
    expect(found).toEqual([]);
  });

  it("keeps every word in the copy", () => { expect(findHardcodedStrings()).toEqual([]); });

  it("speaks plainly", () => {
    const copy = JSON.stringify(en);
    expect(copy).not.toMatch(/scenario|resource|manifest|closure|\bapply\b|configur|—/i);
    // The product's name is told by the house, never written here.
    expect(copy).not.toMatch(/cepheus/i);
  });
});
