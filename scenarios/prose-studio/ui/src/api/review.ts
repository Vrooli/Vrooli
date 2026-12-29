import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, decodeApiError } from "./client";

/** One number for an aspect of a version: what it is, who decided it, and whether it may close work. */
export type ReviewNumber = {
  n: number | null;
  basis: string | null;
  confident: boolean;
};

export type ReviewFinding = {
  finding: string;
  severity: string;
  owner: string | null;
  action: string;
  aspect: string | null;
};

/** One copy deliverable Prose Studio owns, as the review ledger reports it. */
export type ReviewItem = {
  deliverable_id: string;
  version: string;
  title: string;
  kind: string;
  line?: string | null;
  at?: string | null;
  summary?: string | null;
  review_prompt?: string | null;
  source?: string | null;
  number: ReviewNumber | null;
  aspects: Record<string, ReviewNumber | null>;
  open: ReviewFinding[];
  can_close: boolean;
};

export type ReviewList = {
  owner: string;
  count: number;
  items: ReviewItem[];
  trust: Record<string, { trust: number; trusted: boolean }>;
};

export type ReviewPart = { role: string; path: string };
export type ReviewEvent = {
  judge?: string;
  decision?: string;
  score?: number;
  aspect?: string;
  owner?: string;
  at?: string;
  note?: string;
  parts?: { kind: string; ref: string; quote?: string }[];
};

/** A declared improvable owner a process-level finding may name. */
export type ReviewOwner = { id: string; kind: string; path: string; description: string };

/** One attached part of a finding: a passage of the copy, quoted for context. */
export type FindingPart = { kind: string; ref: string; quote?: string };

export type ReviewDetail = ReviewItem & {
  copy: string;
  copy_path: string;
  sha256?: string | null;
  review_binding?: string;
  manifest_sha256?: string | null;
  parts: ReviewPart[];
  flags: ReviewEvent[];
  dismissals: ReviewEvent[];
  verdicts: ReviewEvent[];
  critiques: ReviewEvent[];
  dispositions: ReviewEvent[];
};

/** What the operator sends for one exact version. */
export type VerdictInput = {
  deliverable_id: string;
  version: string;
  sha256: string;
  review_binding?: string;
  decision: "approve" | "revise" | "rate_only" | "feedback_only";
  source: "hub" | "operator-chat" | "operator-file";
  ref: string;
  at: string;
  judge?: "operator";
  note?: string;
  score?: number;
  aspect?: string;
  owner?: string;
  parts?: FindingPart[];
};

/** A related-work flag: a finding on one version also concerns the named drafts' aspect. */
export type FlagInput = {
  sourceVersion?: string;
  targetVersions?: Record<string, string>;
  aspect: string;
  targets: string[];
  severity?: "low" | "medium" | "high";
  note?: string;
};

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(buildApiUrl(path, { baseUrl: API_BASE }), { cache: "no-store", ...init });
  if (!response.ok) throw await decodeApiError(response);
  return (await response.json()) as T;
}

export const reviewApi = {
  piece: (id: string, version?: string) =>
    request<{ pieceId: string; version: string; sha256: string; changed: boolean }>(
      `/api/v1/review/items/${encodeURIComponent(id)}/piece${version ? "?version=" + encodeURIComponent(version) : ""}`,
      { method: "POST", headers: { "content-type": "application/json" }, body: "{}" },
    ),
  list: () => request<ReviewList>("/api/v1/review/items"),
  show: (id: string, version?: string) => request<ReviewDetail>(`/api/v1/review/items/${encodeURIComponent(id)}${version ? "?version=" + encodeURIComponent(version) : ""}`),
  owners: () => request<ReviewOwner[]>("/api/v1/review/owners"),
  verdict: (id: string, body: VerdictInput) =>
    request<{ deliverable_id: string; version: string; decision: string }>(`/api/v1/review/items/${encodeURIComponent(id)}/verdict`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body),
    }),
  flag: (id: string, body: FlagInput) =>
    request<ReviewEvent[]>(`/api/v1/review/items/${encodeURIComponent(id)}/flag`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body),
    }),
};

/** The rating sliders a prose verdict may set, strongest first. */
export const REVIEW_ASPECTS: { id: string; label: string }[] = [
  { id: "overall", label: "Overall" },
  { id: "prose", label: "Prose" },
  { id: "hook", label: "Hook" },
  { id: "clarity", label: "Clarity" },
  { id: "mechanics", label: "Mechanics" },
  { id: "tone", label: "Tone" },
];

export type ReviewPreferences = {
  enabled: boolean;
  notifications: boolean;
  sessions: number;
  minutesPerItem: number;
  maxMinutes: number;
};

export function reviewSettings(settings?: ReviewPreferences) {
  return request<{
    settings: ReviewPreferences;
    status: { schedule?: string; state: string; pending: number; minutes: number; reminder: string };
  }>("/api/v1/review/settings", settings && {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(settings),
  });
}
