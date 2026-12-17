import { resolveLocalUiUrl } from "./localUiUrl";

afterEach(() => { vi.unstubAllGlobals(); });

it("resolves the current UI port for each handoff and keeps the origin local", async () => {
  const config = vi.fn();
  vi.stubGlobal("fetch", config);
  for (const uiPort of ["30123", "31234"]) {
    config.mockResolvedValueOnce(Response.json({ service: "web-console", uiPort }));
    expect(await resolveLocalUiUrl("/devices")).toBe(`http://localhost:${uiPort}/devices`);
  }
  config.mockResolvedValueOnce(Response.json({ service: "web-console", uiPort: "30123" }));
  expect(await resolveLocalUiUrl("//example.com")).toBeUndefined();
});

it.each(["0", "65536", "123@example.org", undefined])("rejects invalid UI port %s", async uiPort => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ service: "web-console", uiPort })));
  expect(await resolveLocalUiUrl("/devices")).toBeUndefined();
});
