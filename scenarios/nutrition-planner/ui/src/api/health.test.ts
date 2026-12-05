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
});
