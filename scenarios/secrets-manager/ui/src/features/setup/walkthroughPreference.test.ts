import { expect, it, vi } from "vitest";
import { dismissWalkthrough, needsWalkthrough } from "./walkthroughPreference";

it("remembers tour completion independently of vault setup", () => {
  localStorage.clear();
  expect(needsWalkthrough()).toBe(true);
  dismissWalkthrough();
  expect(needsWalkthrough()).toBe(false);
  localStorage.clear();
});

it("allows a visit with storage disabled", () => {
  vi.stubGlobal("localStorage", { getItem: () => { throw new Error("disabled"); } });
  try {
    expect(needsWalkthrough()).toBe(true);
    expect(dismissWalkthrough).not.toThrow();
  } finally {
    vi.unstubAllGlobals();
  }
});
