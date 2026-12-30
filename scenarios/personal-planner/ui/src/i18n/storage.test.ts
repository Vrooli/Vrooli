import { afterEach, describe, expect, it, vi } from "vitest";

const STORAGE_KEY = "vrooli.locale";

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

describe("i18n storage access in privacy-restricted contexts", () => {
  it("boots from the browser locale when the localStorage getter is denied", async () => {
    vi.spyOn(window.navigator, "language", "get").mockReturnValue("ja-JP");
    const restoreStorage = denyLocalStorage();
    try {
      vi.resetModules();
      const module = await import("./index");
      await module.i18nReady;
      expect(module.i18n.language).toBe("ja");

      await expect(module.setLocale("en")).resolves.toBeUndefined();
      expect(module.i18n.language).toBe("en");
    } finally {
      restoreStorage();
    }
  });

  it("keeps the chosen locale for the visit when setItem is denied", async () => {
    window.localStorage.setItem(STORAGE_KEY, "ja");
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("The operation is insecure.", "SecurityError");
    });
    try {
      vi.resetModules();
      const module = await import("./index");
      await module.i18nReady;
      expect(module.i18n.language).toBe("ja");

      await expect(module.setLocale("en")).resolves.toBeUndefined();
      expect(module.i18n.language).toBe("en");
    } finally {
      setItem.mockRestore();
    }
  });
});
