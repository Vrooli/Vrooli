import { createClient } from "@connectrpc/connect";
import { AdaptersService, type Adapter } from "@vrooli/proto-types/image-tools/v1/adapters/adapters_pb";
import { transport } from "./client";
import { jsonRequest as request } from "../photos/data";

export { type Adapter };
export const adaptersClient = createClient(AdaptersService, transport);
export async function listAdapters() {
  return (await adaptersClient.listAdapters({})).adapters;
}

export interface ModelEvidence {
  model_id: string;
  reason: string;
  estimated_seconds: number;
  setup_bytes?: number;
  model_bytes?: number;
  peak_bytes?: number;
  local_file?: boolean;
  manual_install?: boolean;
  picks: number;
  wins: number;
}

export function getEvidence(operation: string, model?: string, signal?: AbortSignal) {
  const query = model ? "?model=" + encodeURIComponent(model) : "";
  return request<ModelEvidence>("/evidence/" + encodeURIComponent(operation) + query, "GET", undefined, signal);
}

export function pick(left: string, right: string, winner: string) {
  return request<undefined>("/evidence/pick", "POST", { left, right, winner });
}

export function schedule(id: string, action: "pause" | "tonight" | "resume") {
  return request<undefined>("/jobs/" + encodeURIComponent(id) + "/schedule", "POST", { action });
}

// Selecting a Studio take is a preference, distinct from a blind comparison.
export function preferResult(winner: string) {
  return request<undefined>("/evidence/pick", "POST", { winner });
}
