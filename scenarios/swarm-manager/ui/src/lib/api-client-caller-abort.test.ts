import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient } from "./api-client";

describe("ApiClient caller cancellation", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("aborts an in-flight fetch and preserves its AbortError", async () => {
    const caller = new AbortController();
    let fetchStarted!: (signal: AbortSignal) => void;
    const started = new Promise<AbortSignal>((resolve) => {
      fetchStarted = resolve;
    });

    vi.stubGlobal(
      "fetch",
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        const signal = init?.signal as AbortSignal;
        fetchStarted(signal);
        return new Promise<Response>((_resolve, reject) => {
          signal.addEventListener(
            "abort",
            () => reject(new DOMException("The operation was aborted.", "AbortError")),
            { once: true },
          );
        });
      }),
    );

    const request = new ApiClient("http://localhost", 10_000).get("/in-flight", {
      signal: caller.signal,
    });
    const localSignal = await started;
    const rejected = expect(request).rejects.toMatchObject({ name: "AbortError" });

    caller.abort();

    await expect.poll(() => localSignal.aborted).toBe(true);
    await rejected;
  });
});
