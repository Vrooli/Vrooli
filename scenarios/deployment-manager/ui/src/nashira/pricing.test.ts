import { it, expect } from "vitest";
import { estimatedProceeds, monthlyAmount, priceCents } from "./pricing";
it("accepts exact cents without rounding or guessing separators", () => {
  expect(priceCents("0")).toBe(0);
  expect(priceCents("8.05")).toBe(805);
  expect(priceCents("8,9")).toBe(890);
  expect(priceCents("1000000")).toBe(100000000);
  expect(monthlyAmount(810)).toBe("$8.10");
  for (const invalid of ["-2", "8.501", "1e2", "1,000", "1000000.01", "", " "])
    expect(priceCents(invalid)).toBeNull();
});

it("applies the example fee only to the modeled checkout route", () => {
  for (const shop of ["website", "win", "linux", "mac"]) {
    expect(estimatedProceeds(shop, 800, true)).toBe(713);
    expect(estimatedProceeds(shop, 800, false)).toBe(747);
    expect(estimatedProceeds(shop, 20, false)).toBe(0);
  }
  for (const shop of ["play", "ios"])
    expect(estimatedProceeds(shop, 800, true)).toBe(680);
  expect(estimatedProceeds("chrome", 800, true)).toBeNull();
});
