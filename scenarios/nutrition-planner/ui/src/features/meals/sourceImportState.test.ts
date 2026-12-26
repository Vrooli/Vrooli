import { afterEach, describe, expect, it, vi } from "vitest";
import { forgetMealImport, lastImport, rememberImport } from "./sourceImportState";

describe("last imported meal context", () => {
  afterEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it("keeps the latest import scoped to its workspace and can clear it", () => {
    expect(lastImport("workspace-a")).toBeNull();
    rememberImport("workspace-a", "meal-a");
    rememberImport("workspace-b", "meal-b");
    expect(lastImport("workspace-a")).toBe("meal-a");
    expect(lastImport("workspace-b")).toBe("meal-b");

    forgetMealImport("workspace-a");
    expect(lastImport("workspace-a")).toBeNull();
    expect(lastImport("workspace-b")).toBe("meal-b");
  });

  it("remains usable when browser storage is disabled", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("storage denied"); });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("storage denied"); });
    vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("storage denied"); });

    expect(lastImport("workspace-a")).toBeNull();
    expect(() => rememberImport("workspace-a", "meal-a")).not.toThrow();
    expect(() => forgetMealImport("workspace-a")).not.toThrow();
  });
});
