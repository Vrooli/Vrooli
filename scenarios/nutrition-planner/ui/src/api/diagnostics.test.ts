import { afterEach, describe, expect, it, vi } from "vitest";

import { fetchDiagnostics } from "./diagnostics";

describe("diagnostics API", () => {
  afterEach(() => vi.unstubAllGlobals());

  const validReport = {
    workspaceId: "w1",
    generatedAt: "2026-09-18T00:00:00Z",
    schemaVersion: 1,
    databaseOk: true,
    providers: [{ name: "images", state: "disabled", reason: "Permission is off" }],
    findings: [{ code: "unknown_target", severity: "warning", count: 1, message: "Target is not configured", action: "Review nutrition settings" }],
  };

  function serve(payload: unknown) {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(payload)));
  }

  it("fetches a workspace-scoped report", async () => {
    const report = { workspaceId: "w1", generatedAt: "2026-09-18T00:00:00Z", schemaVersion: 0, databaseOk: true, providers: [], findings: [] };
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify(report), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(fetchDiagnostics("workspace/1")).resolves.toEqual(report);
    expect(fetchMock).toHaveBeenCalledWith(expect.stringMatching(/\/api\/v1\/diagnostics\?workspace_id=workspace%2F1$/), expect.objectContaining({ method: "GET", cache: "no-store" }));
  });

  it("decodes a failed diagnostics response", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: "permission_denied", message: "not yours" }), { status: 403 })));
    await expect(fetchDiagnostics("w1")).rejects.toThrow("permission_denied: not yours");
  });

  it("accepts each explicit image-generation capability state without inventing availability", async () => {
    for (const capability of ["available", "unavailable", "unknown"] as const) {
      const report = {
        ...validReport,
        imageGeneration: {
          capability,
          reason: "Local image tools are not configured",
          permission: "off",
          dispatchAllowed: false,
          quoteAvailable: false,
        },
      };
      serve(report);
      await expect(fetchDiagnostics("w1")).resolves.toEqual(report);
    }
  });

  it.each([
    ["missing workspace", { ...validReport, workspaceId: undefined }],
    ["invalid timestamp", { ...validReport, generatedAt: 3 }],
    ["invalid schema version", { ...validReport, schemaVersion: "1" }],
    ["invalid database status", { ...validReport, databaseOk: "true" }],
    ["invalid providers collection", { ...validReport, providers: null }],
    ["malformed provider", { ...validReport, providers: [{ name: "images", state: "disabled", reason: 4 }] }],
    ["invalid findings collection", { ...validReport, findings: {} }],
    ["malformed finding", { ...validReport, findings: [{ ...validReport.findings[0], count: "1" }] }],
    ["non-object image capability", { ...validReport, imageGeneration: "unknown" }],
    ["unknown image capability value", { ...validReport, imageGeneration: { capability: "enabled", reason: "", permission: "off", dispatchAllowed: true, quoteAvailable: true } }],
    ["invalid image capability reason", { ...validReport, imageGeneration: { capability: "unknown", reason: null, permission: "off", dispatchAllowed: false, quoteAvailable: false } }],
    ["invalid image permission", { ...validReport, imageGeneration: { capability: "unknown", reason: "", permission: "remote", dispatchAllowed: false, quoteAvailable: false } }],
    ["invalid dispatch permission", { ...validReport, imageGeneration: { capability: "unknown", reason: "", permission: "off", dispatchAllowed: "false", quoteAvailable: false } }],
    ["invalid quote availability", { ...validReport, imageGeneration: { capability: "unknown", reason: "", permission: "off", dispatchAllowed: false, quoteAvailable: 0 } }],
  ])("rejects a diagnostics payload with %s", async (_label, payload) => {
    serve(payload);
    await expect(fetchDiagnostics("w1")).rejects.toThrow("invalid diagnostics report");
  });
});
