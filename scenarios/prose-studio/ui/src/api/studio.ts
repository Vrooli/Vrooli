import type { Fact, Opening } from "./jobs";
import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, decodeApiError } from "./client";

export type VoiceVersion = { key: string; version: number };
export type Voice = {
  key: string;
  version?: number;
  parent?: string;
  frozen?: boolean;
  authority?: string;
  directives?: string[];
  anti_patterns?: string[];
  lexicon?: string[];
  exemplars?: string[];
};
export type Situation = {
  id?: string;
  wordsPerMinute?: number;
  pinned?: boolean;
  readerProfile?: "general" | "resume" | "cover-letter";
  title: string;
  description: string;
  instructions: string;
  skills: string[];
  examples: string[];
  sources?: string[];
};
export type BrowserSource = {
  url: string;
  title?: string;
  retrievedAt: string;
  excerpt: string;
};
export type WritingSelection = {
  materialFrom?: string;
  openingId?: string;
  factIds?: string[];
};
export type WriteRequest = WritingSelection & {
  revisionOf?: string;
  passage?: string;
  version?: number;
  message: string;
  voice?: string;
  situation?: string;
  draft?: string;
  context?: string;
  model?: string;
  localOnly?: boolean;
  creativeFreedom?: string;
  research?: boolean;
  researchQuery?: string;
  sourceUrls?: string[];
  browserSources?: BrowserSource[];
  count?: number;
  mode?: "completion" | "agent";
  preview?: boolean;
};
export type AuthorCheck = {
  kind: string;
  message: string;
  advice?: string;
  literal?: string;
  actual?: number;
  min?: number;
  max?: number;
};
export type CandidateAuthorChecks = {
  text: string;
  checks: AuthorCheck[];
};
export type Run = {
  steps?: {
    name: string;
    role: string;
    provider?: string;
    model?: string;
    inputTokens: number;
    outputTokens: number;
    costMicros: number;
  }[];
  summary?: boolean;
  voiceVersions?: VoiceVersion[];
  timing?: {
    plannedBeats?: number;
    completedBeats: number;
    wordsPerMinute: number;
    targetWords: number;
    minWords: number;
    maxWords: number;
  };
  material?: { facts?: Fact[]; opening?: Opening };
  grounding?: ({
    text: string;
    supported: boolean;
    citations?: number[];
    reason?: string;
  }[] | null)[];
  claims?: ({ text: string; factIds: string[] }[] | null)[];
  id: string;
  status: "queued" | "running" | "done" | "failed";
  request: WriteRequest;
  situation?: Situation;
  guidance?: string[];
  sources?: string[];
  evidence?: {
    query?: string;
    summary?: string;
    gaps?: string[];
    recovery?: {
      url?: string;
      action: string;
      instruction: string;
      reason: string;
      skill?: string;
      receiptId?: string;
      httpStatus?: number;
    }[];
    citations?: {
      origin?: "browser";
      url: string;
      title?: string;
      retrievedAt?: string;
      excerpt?: string;
      truncated?: boolean;
      receiptId?: string;
      passageId?: string;
    }[];
  };
  drafts?: string[];
  authorChecks?: CandidateAuthorChecks[];
  error?: string;
  createdAt: string;
  model?: string;
};

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(buildApiUrl(path, { baseUrl: API_BASE }), {
    ...init,
    headers: { "content-type": "application/json" },
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<T>;
}

export const studioApi = {
  showcase: () => request<Collection[]>("/api/v1/studio/showcase"),
  rate: (body: Rating) => request<Rating>("/api/v1/studio/showcase/rating", {
    method: "PUT", body: JSON.stringify(body),
  }),
  voices: () => request<VoiceVersion[]>("/api/v1/studio/voices"),
  voice: (key: string) =>
    request<Voice>("/api/v1/studio/voices?key=" + encodeURIComponent(key)),
  saveVoice: (style: Voice) =>
    request<VoiceVersion>("/api/v1/prose/styles", {
      method: "POST",
      body: JSON.stringify(style),
    }),
  situations: () => request<Situation[]>("/api/v1/studio/situations"),
  saveSituation: (situation: Situation) =>
    request<Situation>("/api/v1/studio/situations", {
      method: "PUT",
      body: JSON.stringify(situation),
    }),
  write: (body: WriteRequest) =>
    request<Run>("/api/v1/studio/write", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  save: (body: WriteRequest & { draft: string }) =>
    request<Run>("/api/v1/studio/save", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  handoff: (id: string) =>
    request<{
      runId: string;
      remainingPages: number;
      retainedPages: number;
      acceptsExcerpt: boolean;
    }>(`/api/v1/studio/runs/${encodeURIComponent(id)}/handoff`),
  recover: (id: string, source: BrowserSource, retryRemaining: boolean) =>
    request<{ id: string; recoveredFrom: string; status: string }>(
      `/api/v1/studio/runs/${encodeURIComponent(id)}/recover`,
      {
        method: "POST",
        body: JSON.stringify({ browserSources: [source], retryRemaining }),
      },
    ),
  sample: (id: string, version: number) =>
    request<{ text: string; generated: boolean }>(
      `/api/v1/studio/runs/${encodeURIComponent(id)}?view=sample&version=${version}`,
    ),
  runs: () => request<Run[]>("/api/v1/studio/runs?view=summary"),
  run: (id: string) =>
    request<Run>(`/api/v1/studio/runs/${encodeURIComponent(id)}`),
};

type Rating = { run: string; version: number; score: number; note: string };
export type Example = Rating & {
  status: string;
  created: string;
  steps?: Array<{ name: string; model: string; provider: string }>;
};
export type Collection = {
  situation: string;
  title: string;
  examples: Example[];
  rated: number;
  mean?: number;
};
