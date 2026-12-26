import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError, decodeApiError, request } from "./client";

describe("api/client REST helpers", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("throws ApiError with the typed envelope on non-2xx responses", async () => {
    const err = await decodeApiError(
      new Response(JSON.stringify({ code: "internal", message: "store down" }), {
        status: 500,
      }),
    );

    expect(err).toBeInstanceOf(ApiError);
    expect(err.code).toBe("internal");
    expect(err.status).toBe(500);
    expect(err.message).toContain("store down");
  });

  it("falls back to an internal envelope when the error body is malformed", async () => {
    const err = await decodeApiError(new Response("not json", { status: 502 }));

    expect(err.code).toBe("internal");
    expect(err.status).toBe(502);
    expect(err.message).toContain("unexpected 502 response");
  });

  it("limits authenticated JSON calls to the current host and disables redirects and caches", async () => {
    fetchSpy.mockResolvedValueOnce(new Response("{}", { status: 200 }));
    await request("/api/v1/surfaces", { method: "POST", body: "{}" });
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/api\/v1\/surfaces$/);
    expect(init).toMatchObject({ method: "POST", cache: "no-store", credentials: "same-origin", redirect: "error" });
    const headers = new Headers(init.headers);
    expect(headers.get("X-Surface-Client")).toBe("studio");
    expect(headers.get("X-Surface-Lease")).toBeNull();
    expect(headers.get("Content-Type")).toBe("application/json");
  });
});
