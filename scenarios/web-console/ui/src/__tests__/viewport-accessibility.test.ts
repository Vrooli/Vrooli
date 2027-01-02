import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const UI_ROOT = resolve(fileURLToPath(import.meta.url), "..", "..", "..");
const INDEX_HTML = readFileSync(resolve(UI_ROOT, "index.html"), "utf8");

describe("initial viewport accessibility", () => {
  it("preserves browser zoom and the responsive layout viewport", () => {
    const html = new DOMParser().parseFromString(INDEX_HTML, "text/html");
    const viewport = html.querySelector<HTMLMetaElement>('meta[name="viewport"]');

    expect(viewport).not.toBeNull();
    const content = viewport?.content ?? "";
    expect(content).toMatch(/(?:^|,)\s*width\s*=\s*device-width(?:\s*,|$)/i);
    expect(content).not.toMatch(/(?:^|,)\s*(?:maximum-scale\s*=\s*1(?:\.0+)?|user-scalable\s*=\s*no)(?:\s*,|$)/i);
  });
});
