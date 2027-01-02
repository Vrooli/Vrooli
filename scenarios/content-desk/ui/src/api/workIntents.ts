import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

import { decodeApiError } from "./client";

const REST_API_BASE = resolveApiBase({ appendSuffix: true });

export interface MarketingWorkIntent {
  id: string;
  draft_id: string;
  revision: number;
  source_revision_id: string;
  semantic_type: "prepare" | "review" | "approve" | "prepare-assets";
  wanted_by_date?: string;
  time_zone?: string;
  status: string;
  tombstone: boolean;
  owner_route: string;
  completion_meaning: string;
  observed_at: string;
}

export interface MarketingWorkIntentSnapshot {
  contract: "marketing.work-intent";
  version: number;
  source_id: string;
  source_revision: string;
  observed_at: string;
  freshness: string;
  completeness: string;
  items: MarketingWorkIntent[];
}

/** Read the authenticated owner's durable editorial work-intent projection. */
export async function getMarketingWorkIntentSnapshot(signal?: AbortSignal): Promise<MarketingWorkIntentSnapshot> {
  const response = await fetch(buildApiUrl("/api/v1/marketing/work-intents", { baseUrl: REST_API_BASE }), {
    headers: { Accept: "application/json" },
    cache: "no-store",
    signal,
  });
  if (!response.ok) throw await decodeApiError(response);
  return (await response.json()) as MarketingWorkIntentSnapshot;
}
