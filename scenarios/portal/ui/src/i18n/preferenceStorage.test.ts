import { describe, expect, it } from "vitest";
import { createBrowserPreference, type PreferenceStorage } from "./preferenceStorage";

describe("browser preference storage", () => {
  it("keeps the selected value in the current page when storage is blocked, then persists it after recovery", () => {
    let available = false;
    const values = new Map<string, string>();
    const storage = (): PreferenceStorage => {
      if (!available) throw new DOMException("Blocked", "SecurityError");
      return {
        getItem: (key) => values.get(key) ?? null,
        setItem: (key, value) => { values.set(key, value); },
      };
    };
    const preference = createBrowserPreference("vrooli.locale", storage);

    expect(preference.read()).toBeNull();
    expect(preference.write("ar")).toBe(false);
    expect(preference.read()).toBe("ar");

    available = true;
    expect(preference.write("ar")).toBe(true);
    expect(values.get("vrooli.locale")).toBe("ar");
    expect(preference.read()).toBe("ar");
  });

  it("uses a saved preference when the browser store is available", () => {
    const preference = createBrowserPreference("vrooli.locale", () => ({
      getItem: () => "ja",
      setItem: () => undefined,
    }));

    expect(preference.read()).toBe("ja");
  });
});
