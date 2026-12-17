import { afterEach, describe, expect, it } from "vitest";

import { getCurrentLocale, getLocaleConfig, i18n, loadPreferredLocale, setLocale } from "./index";

describe("i18n runtime helpers", () => {
  afterEach(async () => {
    await setLocale("en");
  });

  it("does not let an older download change the user's latest choice", async () => {
    const first = setLocale("ja");
    await setLocale("en");
    expect(await first).toBe(false);
    expect(document.documentElement.lang).toBe("en");
    expect(localStorage.getItem("vrooli.locale")).toBe("en");
  });

  it.each(["ar", "ja"] as const)("loads both namespaces before switching to %s", async (language) => {
    localStorage.setItem("vrooli.locale", language);
    expect(await loadPreferredLocale()).toBe(true);
    expect(getCurrentLocale()).toBe(language);
    expect(document.documentElement.dir).toBe(getLocaleConfig(language).dir);
    expect(i18n.getResource(language, "translation", "layout.nav.devices")).toBeTruthy();
    expect(i18n.getResource(language, "workbench", "recording")).toBeTruthy();
  });

  it("falls back to the canonical locale for unsupported runtime languages", async () => {
    await i18n.changeLanguage("dev");
    expect(getCurrentLocale()).toBe("en");
    expect(document.documentElement.lang).toBe("dev");
    expect(document.documentElement.dir).toBe("ltr");
    expect(getLocaleConfig("ar").dir).toBe("rtl");
  });
});
