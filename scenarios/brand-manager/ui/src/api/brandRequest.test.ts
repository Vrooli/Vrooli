import { afterEach, describe, expect, it, vi } from "vitest";
import { createBrandRequest } from "./brandRequest";

afterEach(() => vi.useRealTimers());

describe("Brand Manager requests", () => {
  it("preserves the proxy mount for both services and the body of a binary restore", async () => {
    const send = vi
      .fn<typeof fetch>()
      .mockImplementation(() => Promise.resolve(Response.json({ ok: true })));
    const request = createBrandRequest(
      "https://example.test/apps/brands/",
      send,
    );
    const file = new File(["zip"], "backup.zip", { type: "application/zip" });
    await request("/intake/storage", {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/zip" },
    });
    await request("/vrooli.example.Service/Call", {
      method: "POST",
      body: { id: "studio" },
    });
    expect(send.mock.calls[0]?.[0]).toBe(
      "https://example.test/apps/brands/api/v1/intake/storage",
    );
    expect(send.mock.calls[0]?.[1]?.body).toBe(file);
    expect(
      new Headers(send.mock.calls[0]?.[1]?.headers).get("Content-Type"),
    ).toBe("application/zip");
    expect(send.mock.calls[1]?.[0]).toBe(
      "https://example.test/apps/brands/vrooli.example.Service/Call",
    );
    expect(send.mock.calls[1]?.[1]?.body).toBe('{"id":"studio"}');
    expect(
      new Headers(send.mock.calls[1]?.[1]?.headers).get(
        "Connect-Protocol-Version",
      ),
    ).toBe("1");
  });

  it.each([
    [
      503,
      '{"code":"review_unavailable","message":"Start the local model."}',
      "review_unavailable",
      "Start the local model.",
    ],
    [
      502,
      "<html>Bad gateway. Internal diagnostics</html>",
      "http_502",
      "The service is unavailable (HTTP 502).",
    ],
    [400, '{"error":"Missing document"}', "http_400", "Missing document"],
    [
      200,
      "<html>Sign in</html>",
      "invalid_response",
      "Brand Manager returned an unreadable response.",
    ],
    [
      200,
      "",
      "invalid_response",
      "Brand Manager returned an unreadable response.",
    ],
  ] as const)(
    "rejects %i %s without acknowledging it",
    async (status, raw, code, message) => {
      const acknowledge = vi.fn();
      const request = createBrandRequest(".", () =>
        Promise.resolve(new Response(raw, { status })),
      );
      await expect(
        request("/workspace", {}, acknowledge),
      ).rejects.toMatchObject({ code, status, message });
      expect(acknowledge).not.toHaveBeenCalled();
    },
  );

  it("includes reading a stalled body in the timeout and never replays a write", async () => {
    vi.useFakeTimers();
    const send = vi.fn<typeof fetch>((_, options) =>
      Promise.resolve(
        new Response(
          new ReadableStream({
            start(controller) {
              options?.signal?.addEventListener("abort", () =>
                controller.error(new Error("aborted")),
              );
            },
          }),
        ),
      ),
    );
    const request = createBrandRequest(".", send);
    const result = expect(
      request("/delivery", { method: "POST", timeoutMs: 50 }),
    ).rejects.toMatchObject({
      code: "timeout",
      message: expect.stringContaining("Check the result"),
    });
    await vi.advanceTimersByTimeAsync(50);
    await result;
    expect(send).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("keeps cancellation separate from a network outage", async () => {
    const request = createBrandRequest(".", () =>
      Promise.reject(new TypeError("Failed to fetch")),
    );
    await expect(request("/catalog")).rejects.toMatchObject({
      code: "network",
    });
    const c = new AbortController();
    c.abort();
    await expect(
      request("/catalog", { signal: c.signal }),
    ).rejects.toMatchObject({ code: "cancelled" });
  });
});
