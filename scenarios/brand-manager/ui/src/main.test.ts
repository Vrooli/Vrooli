import { it, expect, vi, afterEach } from "vitest";

import { setLocale, getCurrentLocale, getLocaleConfig } from "./i18n";

vi.mock("@vrooli/iframe-bridge/spatial", () => ({
  initSpatialNav: () => ({ dispose: vi.fn() }),
}));
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});
it("opens a private editor with the mounted API and workspace services", async () => {
  const start = vi.fn();
  vi.doMock("virtual:brand-editor", () => ({ startEditor: start }));
  await import("./main");
  await vi.waitFor(() => expect(start).toHaveBeenCalledOnce());
  expect(start).toHaveBeenCalledWith(
    expect.objectContaining({
      brandRequest: expect.any(Function),
      createSaveQueue: expect.any(Function),
      renderNavigation: expect.any(Function),
    }),
  );
  expect(window).not.toHaveProperty("brandRequest");
  vi.doUnmock("virtual:brand-editor");
});
it("applies the locale's reading direction and remembers supported choices", async () => {
  await setLocale("ar");
  expect(getCurrentLocale()).toBe("ar");
  expect(document.documentElement.dir).toBe(getLocaleConfig("ar").dir);
  expect(localStorage.getItem("vrooli.locale")).toBe("ar");
  await setLocale("en");
  expect(document.documentElement.dir).toBe("ltr");
});

it("offers recovery with navigation disabled if an editor script is missing", async () => {
  vi.resetModules();
  const report = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.doMock("virtual:brand-editor", () => {
    throw new Error("unreachable");
  });
  await import("./main");
  await vi.waitFor(() =>
    expect(document.querySelector("main button")).toBeInTheDocument(),
  );
  expect(document.querySelector("main")?.textContent).toContain(
    "Could not load the editor",
  );
  expect(document.querySelector("header")?.inert).toBe(true);
  expect(report).toHaveBeenCalled();
  vi.doUnmock("virtual:brand-editor");
});

it.each([
  ["ja", "en-US", "ja"],
  ["invalid", "ar-EG", "ar"],
  ["invalid", "fr", "en"],
])(
  "resolves stored %s and browser %s to %s",
  async (stored, browser, expected) => {
    vi.resetModules();
    localStorage.setItem("vrooli.locale", stored);
    vi.spyOn(navigator, "language", "get").mockReturnValue(browser);
    const locale = await import("./i18n");
    expect(locale.getCurrentLocale()).toBe(expected);
    await locale.i18n.changeLanguage("cimode");
    expect(locale.getCurrentLocale()).toBe("en");
    localStorage.removeItem("vrooli.locale");
  },
);

it("can open and switch language with browser storage blocked", async () => {
  vi.resetModules();
  const denied = () => {
    throw new DOMException("Storage blocked", "SecurityError");
  };
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(denied);
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(denied);
  vi.spyOn(navigator, "language", "get").mockReturnValue("ja-JP");
  const locale = await import("./i18n");
  expect(locale.getCurrentLocale()).toBe("ja");
  await locale.setLocale("ar");
  expect(document.documentElement.dir).toBe("rtl");
});
