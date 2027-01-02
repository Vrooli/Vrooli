import { afterEach, describe, expect, it, vi } from "vitest";
import { DEFAULT_PREFERENCES } from "./preferences";
import { preferenceCache } from "./preferenceCache";

function denyLocalStorage(): () => void {
  const own = Object.getOwnPropertyDescriptor(window, "localStorage");
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    get() {
      throw new DOMException("The operation is insecure.", "SecurityError");
    },
  });
  return () => {
    if (own) Object.defineProperty(window, "localStorage", own);
    else delete (window as unknown as Record<string, unknown>).localStorage;
  };
}

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe("preferenceCache in privacy-restricted contexts", () => {
  it("falls back to defaults and skips the device copy when the localStorage getter is denied", () => {
    const restoreStorage = denyLocalStorage();
    try {
      expect(preferenceCache.load()).toBeNull();
      expect(() => preferenceCache.save(DEFAULT_PREFERENCES)).not.toThrow();
    } finally {
      restoreStorage();
    }
  });

  it("keeps the visit's preferences when setItem is denied", () => {
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("The operation is insecure.", "SecurityError");
    });
    try {
      expect(preferenceCache.load()).toBeNull();
      expect(() => preferenceCache.save(DEFAULT_PREFERENCES)).not.toThrow();
    } finally {
      setItem.mockRestore();
    }
  });
});
