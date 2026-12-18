import type { MessageInitShape } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { ForecastsService, PreviewWhatIfRequestSchema, type Forecast, type ForecastSnapshotSummary, type PreviewWhatIfRequest, type PreviewWhatIfResponse } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";

import { transport } from "./client";

const forecastsClient = createClient(ForecastsService, transport);
export type { Forecast, ForecastSnapshotSummary };

export type ForecastWhatIfChange = Exclude<NonNullable<MessageInitShape<typeof PreviewWhatIfRequestSchema>["change"]>, { case: undefined }>;
export type ForecastWhatIfInput = Pick<PreviewWhatIfRequest, "localDate" | "timezone" | "horizonDays"> & {
  change: ForecastWhatIfChange;
};
export type ForecastWhatIfComparison = Omit<PreviewWhatIfResponse, "$typeName" | "baseline" | "scenario"> & {
  baseline: Forecast;
  scenario: Forecast;
};

export async function previewForecastWhatIf(input: ForecastWhatIfInput, signal?: AbortSignal): Promise<ForecastWhatIfComparison> {
  const { baseline, scenario, workImpacts } = await forecastsClient.previewWhatIf(input, { signal });
  if (!baseline || !scenario) throw new Error("The server returned an incomplete forecast comparison");
  return { baseline, scenario, workImpacts };
}

export async function fetchForecast(input: { localDate?: string; timezone?: string; horizonDays?: number } = {}, signal?: AbortSignal): Promise<Forecast> {
  const response = await forecastsClient.getForecast({
    localDate: input.localDate ?? "",
    timezone: input.timezone ?? "",
    horizonDays: input.horizonDays ?? 28,
  }, { signal });
  if (!response.forecast) throw new Error("The server returned no forecast");
  return response.forecast;
}

export async function fetchForecastHistory(limit = 8): Promise<ForecastSnapshotSummary[]> {
  const response = await forecastsClient.listForecastSnapshots({ limit });
  return response.snapshots;
}
