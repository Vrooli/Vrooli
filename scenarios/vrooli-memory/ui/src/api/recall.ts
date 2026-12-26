import { createClient } from "@connectrpc/connect";
import {
  RecallService,
  type RecallResponse,
} from "@vrooli/proto-types/vrooli-memory/v1/recall/recall_pb";

import { transport } from "./client";

export const recallClient = createClient(RecallService, transport);

export function recallMemory(query: string, limit = 10): Promise<RecallResponse> {
  return recallClient.recall({ query, limit });
}
