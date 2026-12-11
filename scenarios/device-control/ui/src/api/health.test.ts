import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchHealth } from "./health";

describe("api/health.fetchHealth", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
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
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/health$/);
    expect(init).toMatchObject({
      method: "GET",
      cache: "no-store",
    });
  });

  it("preserves the selected artifact and lifecycle identities from the health response", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          status: "healthy",
          service: "device-control",
          timestamp: "2026-12-03T12:00:00Z",
          readiness: true,
          build_identity: "sha256:compiled-source",
          artifact_build_identity: "sha256:embedded-source",
          runtime_release_id: "release-17",
          runtime_release_operation_id: "select-23",
          start_operation_id: "start-31",
        }),
        { status: 200 },
      ),
    );

    const response = await fetchHealth();

    expect(response.buildIdentity).toBe("sha256:compiled-source");
    expect(response.artifactBuildIdentity).toBe("sha256:embedded-source");
    expect(response.runtimeReleaseId).toBe("release-17");
    expect(response.runtimeReleaseOperationId).toBe("select-23");
    expect(response.startOperationId).toBe("start-31");
  });

  it("rejects non-success health responses", async () => {
    fetchSpy.mockResolvedValueOnce(new Response('{"message":"down"}', { status: 503 }));
    await expect(fetchHealth()).rejects.toThrow();
  });
});
