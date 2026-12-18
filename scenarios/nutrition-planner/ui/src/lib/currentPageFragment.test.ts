import { expect, it } from "vitest";
import { currentPageFragment } from "./currentPageFragment";

it("retains the proxy prefix, page and workspace when jumping to an in-page section", () => {
  const previous = window.location.href;
  const prefix = "/apps/nutrition-planner/proxy";
  const page = `${prefix}/transfer?workspace=nooch-demo`;
  window.history.replaceState(null, "", page);
  try {
    const browserBase = `${window.location.origin}${prefix}/`;
    const target = new URL(currentPageFragment("legacy-import-heading"), browserBase);
    expect(target.pathname + target.search).toBe(page);
    expect(target.hash).toBe("#legacy-import-heading");
  } finally {
    window.history.replaceState(null, "", previous);
  }
});
