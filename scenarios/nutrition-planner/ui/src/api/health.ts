import { fromJson } from "@bufbuild/protobuf";
import { buildApiUrl } from "@vrooli/api-base";
import { ResponseSchema } from "@vrooli/proto-types/nutrition-planner/v1/shared/health_pb";
import type { Response as HealthResponse } from "@vrooli/proto-types/nutrition-planner/v1/shared/health_pb";

import { API_BASE, PROTO_READ_OPTIONS, decodeApiError } from "./client";
import { jsonValue } from "./json";

export async function fetchHealth(): Promise<HealthResponse> {
  const res = await fetch(buildApiUrl("/health", { baseUrl: API_BASE }), {
    method: "GET",
    cache: "no-store",
  });
  if (!res.ok) {
    throw await decodeApiError(res);
  }
  const json: unknown = await res.json();
  return fromJson(ResponseSchema, jsonValue(json), PROTO_READ_OPTIONS);
}

export type { HealthResponse };
