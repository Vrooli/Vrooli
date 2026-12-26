import { describe, expect, it } from "vitest";

import {
  memoryViewPreferences,
  readViewPreference,
  writeViewPreference,
  type FileViewerViewPreferences,
} from "../viewPreferences.js";

function storage(): FileViewerViewPreferences & { values: Map<string, string> } {
  const values = new Map<string, string>();
  return { values, read: (key) => values.get(key) ?? null, write: (key, value) => { values.set(key, value); } };
}

describe("view preferences", () => {
  it("round-trips values through the host adapter", () => {
    const host = storage();
    writeViewPreference(host, "directory.sort", "mtime_desc");
    expect(readViewPreference(host, "directory.sort", "name", (value): value is string => typeof value === "string")).toBe("mtime_desc");
  });

  it("falls back when a stored value is malformed or no longer valid", () => {
    const host = storage();
    host.values.set("directory.showHidden", "{not json");
    expect(readViewPreference(host, "directory.showHidden", false)).toBe(false);
    host.values.set("directory.showHidden", JSON.stringify("yes"));
    expect(readViewPreference(host, "directory.showHidden", false, (value): value is boolean => typeof value === "boolean")).toBe(false);
  });

  it("works without a host adapter and survives a write failure", () => {
    expect(readViewPreference(undefined, "code.wrap", true)).toBe(true);
    const failing: FileViewerViewPreferences = {
      read: () => { throw new Error("blocked"); },
      write: () => { throw new Error("blocked"); },
    };
    expect(readViewPreference(failing, "code.wrap", true)).toBe(true);
    expect(() => { writeViewPreference(failing, "code.wrap", false); }).not.toThrow();
  });

  it("the default in-memory fallback keeps a value for the page", () => {
    writeViewPreference(memoryViewPreferences, "html.viewport", "phone");
    expect(readViewPreference(memoryViewPreferences, "html.viewport", "responsive")).toBe("phone");
  });
});
