// Typed Connect client for scoped shared UI source anatomy.
import { createClient } from "@connectrpc/connect";
import {
  UISubstrateService,
  type SearchUISubstrateResponse,
} from "@vrooli/proto-types/ui-health/v1/search/search_pb";

import { transport } from "./client";

const substrateClient = createClient(UISubstrateService, transport);

export type UISubstrateEvidence = { path: string; line: number; sha256: string; role: string };
export type UISubstrateHit = {
  id: string; title: string; text: string; path: string; category: string;
  score: number; attestation: "DERIVED" | "PARTIAL"; evidence: UISubstrateEvidence[];
};
export type UISubstrateResponse = {
  results: UISubstrateHit[]; scope: string; degradations: { code: string; message: string }[];
};

export async function searchUISubstrate(query: string, scenario: string, limit = 5): Promise<UISubstrateResponse> {
  const response = await substrateClient.searchUISubstrate({ query, scenario, limit });
  return responseFromProto(response);
}

function responseFromProto(response: SearchUISubstrateResponse): UISubstrateResponse {
  return {
    scope: response.scope,
    results: response.results.map((hit) => ({
      id: hit.id,
      title: hit.title,
      text: hit.text,
      path: hit.path,
      category: hit.category,
      score: hit.score,
      attestation: hit.attestation === "DERIVED" ? "DERIVED" : "PARTIAL",
      evidence: hit.evidence.map((evidence) => ({
        path: evidence.path,
        line: evidence.line,
        sha256: evidence.sha256,
        role: evidence.role,
      })),
    })),
    degradations: response.degradations.map(({ code, message }) => ({ code, message })),
  };
}
