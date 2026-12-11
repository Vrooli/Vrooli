import { afterEach, describe, expect, it } from "vitest";
import { i18n, setLocale } from "./index";

const localStorageDescriptor = Object.getOwnPropertyDescriptor(window, "localStorage");

afterEach(async () => {
  if (localStorageDescriptor) Object.defineProperty(window, "localStorage", localStorageDescriptor);
  await setLocale("en");
});

describe("locale preference recovery", () => {
  it("keeps the selected locale active while storage is blocked and persists after recovery", async () => {
    let available = false;
    const values = new Map<string, string>();
    Object.defineProperty(window, "localStorage", {
      configurable: true,
      get: () => {
        if (!available) throw new DOMException("Blocked", "SecurityError");
        return {
          getItem: (key: string) => values.get(key) ?? null,
          setItem: (key: string, value: string) => { values.set(key, value); },
        };
      },
    });

    await setLocale("ar");
    expect(i18n.language).toBe("ar");
    expect(document.documentElement.dir).toBe("rtl");
    expect(values.has("vrooli.locale")).toBe(false);

    available = true;
    await setLocale("ja");
    expect(i18n.language).toBe("ja");
    expect(values.get("vrooli.locale")).toBe("ja");
  });
});
