import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, decodeApiError } from "./client";

export type StudioDocument = { id: string; assembled_text?: string; outline?: {intent: string; summary: string; target_words: number}[] };

export type SetMeasurements = {
  candidate_count?: number;
  pair_count?: number;
  diversity_available?: boolean;
  diversity?: number;
  basis?: string;
};

export type Candidate = {
  set_measurements?: SetMeasurements;
  id: string;
  text: string;
  measurements?: { word_count?: number; readability?: { flesch_kincaid?: number }; mattr?: number };
  eligibility?: { eligible: boolean; reason?: string };
};

export type Generation = {
  session: Session;
  round: { measurement_basis?: string; measurement_fallback?: string; semantic_set_measurements?: SetMeasurements; lexical_set_measurements?: SetMeasurements };
  candidates?: Candidate[];
  selected?: Candidate;
};

export type Session = {
  id: string;
  status?: string;
  pinned?: string[];
  rejected?: string[];
};

async function post<T>(path: string, body: unknown): Promise<T> {
  const response = await fetch(buildApiUrl(path, { baseUrl: API_BASE }), { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
  if (!response.ok) throw await decodeApiError(response);
  return (await response.json()) as T;
}

// The REST document routes return the document itself; older mocks and
// callers wrap it in a {document} envelope. Accept both without dropping the
// returned outline or assembled text.
function documentEnvelope(value: StudioDocument | { document: StudioDocument }): { document: StudioDocument } {
  const candidate = value as { document?: StudioDocument };
  return "document" in value && candidate.document ? value : { document: value as StudioDocument };
}

export type Deliverable = {
  deliverable_id: string;
  title: string;
  words: number;
  html: string;
  markdown: string;
  pdf?: string;
  assets?: string[];
  created_at: string;
};

export const proseApi = {
  generate: (profileKey: string, query: string) => post<Generation>("/api/v1/prose/generate", { profile_key: profileKey, query, include_candidates: true }),
  reroll: (sessionId: string) => post<Generation>("/api/v1/prose/sessions/reroll", { session_id: sessionId, include_candidates: true }),
  sessionAction: (action: "pin" | "unpin" | "reject" | "commit", sessionId: string, candidateId: string) => post<Session>("/api/v1/prose/sessions/action", { action, session_id: sessionId, candidate_id: candidateId }),
  createDocument: async (title: string, profileKey: string) =>
    documentEnvelope(await post<StudioDocument | { document: StudioDocument }>("/api/v1/prose/documents", { document: { title, profile_key: profileKey } })),
  assemble: async (id: string) =>
    documentEnvelope(await post<StudioDocument | { document: StudioDocument }>("/api/v1/prose/documents/assemble", { id })),
  renderDeliverable: (id: string, options: { pdf?: boolean; byline?: string; title?: string } = {}) =>
    post<{ deliverable: Deliverable }>("/api/v1/prose/documents/render", { id, pdf: options.pdf ?? false, byline: options.byline ?? "", title_override: options.title ?? "" }),
  registry: () => post<Record<string, unknown>>("/api/v1/prose/registry", {}),
};
