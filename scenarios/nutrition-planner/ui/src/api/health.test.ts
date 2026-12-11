import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";

import { fetchHealth } from "./health";

function firstRequest(fetchSpy: Mock<typeof fetch>): [string, RequestInit] {
  const call = fetchSpy.mock.calls[0];
  if (!call) throw new Error("Expected fetch to be called");
  const [input, init] = call;
  if (typeof input !== "string" || !init) throw new Error("Expected fetch to receive a URL and request options");
  return [input, init];
}

describe("api/health.fetchHealth", () => {
  let fetchSpy: Mock<typeof fetch>;

  beforeEach(() => {
    fetchSpy = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("requests /health with cache: 'no-store'", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response('{"status":"healthy","service":"x","timestamp":"t","readiness":true}', {
        status: 200,
      }),
    );

    await fetchHealth();

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = firstRequest(fetchSpy);
    expect(url).toMatch(/\/health$/);
    expect(init).toMatchObject({
      method: "GET",
      cache: "no-store",
    });
  });

  it("preserves degraded readiness and dependency failures from the server", async () => {
    fetchSpy.mockResolvedValueOnce(new Response(JSON.stringify({
      status: "degraded",
      service: "nutrition-planner",
      timestamp: "2026-12-08T04:00:00Z",
      readiness: false,
      dependencies: { database: { connected: false, latencyMs: 0, error: "database unavailable", database: "sqlite" } },
    }), { status: 200 }));

    const report = await fetchHealth();
    expect(report.status).toBe("degraded");
    expect(report.readiness).toBe(false);
    expect(report.dependencies.database).toMatchObject({ connected: false, error: "database unavailable", database: "sqlite" });
  });

  it("decodes health endpoint failures for the recovery UI", async () => {
    fetchSpy.mockResolvedValueOnce(new Response(JSON.stringify({ code: "unavailable", message: "health probe failed" }), { status: 503 }));

    await expect(fetchHealth()).rejects.toThrow("unavailable: health probe failed");
  });
});
