import { it, expect, vi, afterEach } from "vitest";
import scripts from "./manual.json";
import { setLocale, getCurrentLocale, getLocaleConfig } from "./i18n";

vi.mock("@vrooli/iframe-bridge/spatial", () => ({
  initSpatialNav: () => ({ dispose: vi.fn() }),
}));
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});
it("loads the complete editor in order before opening the library", async () => {
  const ready = vi.fn();
  vi.stubGlobal("openLibrary", ready);
  const loaded: string[] = [];
  vi.spyOn(document.head, "appendChild").mockImplementation((node) => {
    if (node instanceof HTMLScriptElement) {
      expect(node.async).toBe(false);
      loaded.push(node.getAttribute("src") || "");
      node.dispatchEvent(new Event("load"));
    }
    return node;
  });
  await import("./main");
  await vi.waitFor(() => expect(ready).toHaveBeenCalledOnce());
  expect(loaded).toEqual(scripts.map((name) => "./manual/" + name + ".js"));
});
it("applies the locale's reading direction and remembers supported choices", async () => {
  await setLocale("ar");
  expect(getCurrentLocale()).toBe("ar");
  expect(document.documentElement.dir).toBe(getLocaleConfig("ar").dir);
  expect(localStorage.getItem("vrooli.locale")).toBe("ar");
  await setLocale("en");
  expect(document.documentElement.dir).toBe("ltr");
});

it("offers recovery with navigation disabled if an editor script is missing",async()=>{
 vi.resetModules()
 const report=vi.spyOn(console,"error").mockImplementation(()=>{})
 vi.spyOn(document.head,"appendChild").mockImplementation(node=>{
   if(node instanceof HTMLScriptElement)node.dispatchEvent(new Event(node.src.endsWith("/core.js")?"error":"load"))
   return node
 })
 await import("./main")
 await vi.waitFor(()=>expect(document.querySelector("main button")).toBeInTheDocument())
 expect(document.querySelector("main")?.textContent).toContain("Could not load core")
 expect(document.querySelector("header")?.inert).toBe(true)
 expect(report).toHaveBeenCalled()
})

it.each([["ja","en-US","ja"],["invalid","ar-EG","ar"],["invalid","fr","en"]])(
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
