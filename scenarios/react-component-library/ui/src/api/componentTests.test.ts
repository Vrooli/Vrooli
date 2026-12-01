import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  getComponentTestQueue,
  getComponentTestReport,
  listComponentTestReports,
  runComponentTest,
} from "./componentTests";

describe("api/componentTests", () => {
  const fetchSpy = vi.fn();

  beforeEach(() => vi.stubGlobal("fetch", fetchSpy));
  afterEach(() => {
    vi.unstubAllGlobals();
    fetchSpy.mockReset();
  });

  it("posts a test request and returns its report", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(JSON.stringify({ report: { id: "report-1", verdict: "passed", results: [] } }), {
        status: 200,
      }),
    );

    await expect(
      runComponentTest({ componentId: "asset-1", version: "1.0.0", includeClosure: true }),
    ).resolves.toMatchObject({ report: { id: "report-1" }, reused: false });
    expect(fetchSpy).toHaveBeenCalledWith(
      expect.stringContaining("/RunComponentTest"),
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("reports a run served from an unchanged source as reused", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          report: { id: "report-3", verdict: "passed", results: [] },
          reused: true,
        }),
        { status: 200 },
      ),
    );
    await expect(
      runComponentTest({ componentId: "asset-1", version: "1.0.0", includeClosure: false }),
    ).resolves.toMatchObject({ reused: true });
  });

  it("lets a queued run wait past the old three minute deadline without reading as failed", async () => {
    vi.useFakeTimers();
    try {
      fetchSpy.mockImplementationOnce(
        () =>
          new Promise<Response>((resolve) => {
            setTimeout(
              () =>
                resolve(
                  new Response(JSON.stringify({ report: { id: "report-late", results: [] } })),
                ),
              4 * 60_000,
            );
          }),
      );
      const run = runComponentTest({ componentId: "a", version: "1.0.0", includeClosure: false });
      await vi.advanceTimersByTimeAsync(4 * 60_000);
      await expect(run).resolves.toMatchObject({ report: { id: "report-late" } });
    } finally {
      vi.useRealTimers();
    }
  });

  it("reads where a run stands in the API's browser queue and marks which entry is the caller's", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          limit: 2,
          entries: [
            { label: "Card@1.0.0", running: true },
            { label: "Button@2.0.0", position: 1 },
            { label: "Heading@1.1.7", position: 2, yours: true },
          ],
        }),
        { status: 200 },
      ),
    );
    await expect(
      getComponentTestQueue({ componentId: "asset-1", version: "1.1.7" }),
    ).resolves.toEqual({
      limit: 2,
      entries: [
        { label: "Card@1.0.0", running: true, position: 0, yours: false },
        { label: "Button@2.0.0", running: false, position: 1, yours: false },
        { label: "Heading@1.1.7", running: false, position: 2, yours: true },
      ],
    });
    expect(fetchSpy).toHaveBeenCalledWith(
      expect.stringContaining("/GetComponentTestQueue"),
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("lets a run outlive the five second interactive deadline", async () => {
    vi.useFakeTimers();
    try {
      const slow = (body: unknown) => () =>
        new Promise<Response>((resolve) => {
          setTimeout(() => resolve(new Response(JSON.stringify(body))), 10_000);
        });
      fetchSpy.mockImplementationOnce(
        slow({ report: { id: "report-slow", verdict: "passed", results: [] } }),
      );
      const run = runComponentTest({ componentId: "a", version: "1.0.0", includeClosure: false });
      await vi.advanceTimersByTimeAsync(10_000);
      await expect(run).resolves.toMatchObject({ report: { id: "report-slow" } });
    } finally {
      vi.useRealTimers();
    }
  });

  it("returns a saved report and normalizes an empty report collection", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(JSON.stringify({ report: { id: "report-2", verdict: "passed", results: [] } }), {
        status: 200,
      }),
    );
    await expect(getComponentTestReport("report-2")).resolves.toMatchObject({ id: "report-2" });

    fetchSpy.mockResolvedValueOnce(new Response("{}", { status: 200 }));
    await expect(listComponentTestReports({ componentId: "asset-1" })).resolves.toEqual([]);
  });

  it("rejects responses that omit a required report", async () => {
    fetchSpy.mockResolvedValueOnce(new Response("{}", { status: 200 }));
    await expect(
      runComponentTest({ componentId: "asset-1", version: "1.0.0", includeClosure: false }),
    ).rejects.toThrow("no component test report");
  });

  it("surfaces transport errors and missing saved reports", async () => {
    fetchSpy.mockResolvedValueOnce(
      new Response(JSON.stringify({ code: "unavailable", message: "provider offline" }), {
        status: 503,
      }),
    );
    await expect(
      listComponentTestReports({ componentId: "asset-1", limit: 3 }),
    ).rejects.toMatchObject({ code: "unavailable", status: 503 });

    fetchSpy.mockResolvedValueOnce(new Response("{}", { status: 200 }));
    await expect(getComponentTestReport("missing")).rejects.toThrow("no component test report");
  });
});
