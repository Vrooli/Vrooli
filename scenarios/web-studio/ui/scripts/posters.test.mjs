import { URL } from "node:url";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { expect, test } from "vitest";

test("Folio builds stable standalone art for each study", () => {
  const source = readFileSync(
    new URL("../src/library/posters.js", import.meta.url),
    "utf8",
  );
  const { poster, editions } = runInNewContext(
    source + "\n;({poster, editions})",
  );
  expect(Object.keys(editions)).toHaveLength(84);
  const studies = new Set();
  for (const id of Object.keys(editions)) {
    for (const index of [0, 1, 2]) {
      const svg = poster({ id }, index);
      expect(svg).toEqual(poster({ id }, index));
      expect(svg).toMatch(
        /^<svg xmlns="http:\/\/www.w3.org\/2000\/svg" aria-label="[^"]+"/,
      );
      expect(svg).not.toMatch(/undefined|NaN|<script|<image/);
      for (const [, target] of svg.matchAll(/url\(#([^)]+)\)/g))
        expect(svg).toContain('id="' + target + '"');
      studies.add(svg.replaceAll("folio-" + id + "-" + index + "-", ""));
    }
  }
  expect(studies.size).toBe(252);
});
