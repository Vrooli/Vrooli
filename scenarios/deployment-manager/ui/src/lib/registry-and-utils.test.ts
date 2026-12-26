import { describe, expect, it } from "vitest";
import { selectorsManifest } from "../consts/selectors";
import { cn, getErrorMessage } from "./utils";

describe("selector registry and UI utilities", () => {
  it("exposes the literal selector contract and manifest", () => {
    expect(selectorsManifest.selectors).toEqual(expect.objectContaining({
      "street.heading": { testId: "street-heading", selector: '[data-testid="street-heading"]' },
      "picker.search": { testId: "app-search", selector: '[data-testid="app-search"]' },
    }));
  });


  it("merges class names and safely formats unknown errors", () => {
    expect(cn("rounded", "rounded-lg", undefined)).toContain("rounded-lg");
    expect(getErrorMessage(new Error("broken"))).toBe("broken");
    expect(getErrorMessage({ reason: "broken" })).toBe("[object Object]");
  });
});
