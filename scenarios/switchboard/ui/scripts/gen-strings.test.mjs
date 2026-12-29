import { it, expect } from "vitest";
import { generateContents, isOutOfDate } from "./gen-strings.mjs";

// The shared registry tests cover synthetic catalogs. Check this UI's real binding.
it("generates the current application registry without catalog comments", () => {
  const output = generateContents();
  expect(output).not.toMatch(/_comment/);
  expect(output).toMatch(/app: \{/);
  expect(isOutOfDate()).toBe(false);
});
