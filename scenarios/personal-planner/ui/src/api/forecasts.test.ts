import { describe, expect, it, vi } from "vitest";

const { getForecast, listForecastSnapshots, previewWhatIf } = vi.hoisted(() => ({
  getForecast: vi.fn(), listForecastSnapshots: vi.fn(), previewWhatIf: vi.fn(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => ({ getForecast, listForecastSnapshots, previewWhatIf }) }));

import { fetchForecast, previewForecastWhatIf, type ForecastWhatIfInput } from "./forecasts";

describe("forecasts api", () => {
  it("requests a bounded deterministic outlook", async () => {
    const signal = new AbortController().signal;
    getForecast.mockResolvedValueOnce({ forecast: { resultState: "feasible_in_scenario" } });
    await expect(fetchForecast({ localDate: "2026-10-01", timezone: "UTC", horizonDays: 28 }, signal)).resolves.toEqual({ resultState: "feasible_in_scenario" });
    expect(getForecast).toHaveBeenCalledWith({ localDate: "2026-10-01", timezone: "UTC", horizonDays: 28 }, { signal });
  });

  it("reads bounded outlook history and rejects empty forecast responses", async () => {
    listForecastSnapshots.mockResolvedValueOnce({ snapshots: [{ id: "snapshot-1" }] });
    const { fetchForecastHistory } = await import("./forecasts");
    await expect(fetchForecastHistory(4)).resolves.toEqual([{ id: "snapshot-1" }]);
    expect(listForecastSnapshots).toHaveBeenCalledWith({ limit: 4 });
    getForecast.mockResolvedValueOnce({});
    await expect((await import("./forecasts")).fetchForecast()).rejects.toThrow("no forecast");
  });

  it("uses the preview RPC and rejects a comparison without both forecasts", async () => {
    const input: ForecastWhatIfInput = {
      localDate: "2026-12-02", timezone: "UTC", horizonDays: 28,
      change: { case: "protectDay", value: { localDate: "2026-12-03" } },
    };
    const signal = new AbortController().signal;
    const comparison = { baseline: {}, scenario: {}, workImpacts: [{ workItemId: "work-1" }] };
    previewWhatIf.mockResolvedValueOnce(comparison);
    await expect(previewForecastWhatIf(input, signal)).resolves.toEqual(comparison);
    expect(previewWhatIf).toHaveBeenCalledWith(input, { signal });

    previewWhatIf.mockResolvedValueOnce({ baseline: {} });
    await expect(previewForecastWhatIf(input, signal)).rejects.toThrow("incomplete forecast comparison");
  });
});
