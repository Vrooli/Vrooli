import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { plannerFetch, decodeApiError } from "./client";

export type PortfolioItem = {
  ref: string; revision: string; title: string; status: string; targetDate?: string;
  forecast?: { low: string; high: string; basis?: string }; uncertainty?: string;
  targetHistory?: { first?: string; current?: string; moves: number; reason?: string };
  dependsOn?: string[]; change?: string;
};
export type PortfolioChange = { ref: string; kind: string; before?: PortfolioItem; after?: PortfolioItem; accepted: boolean; scheduleImpact: string };
export type PortfolioSnapshot = { producer: string; version: number; revision: string; observedAt: string; freshUntil: string; completeness: string; dateSemantics: string; items: Array<{ item: PortfolioItem; present: boolean; accepted: boolean }> };
export type PortfolioResult = { snapshot: PortfolioSnapshot; changes: PortfolioChange[]; fresh: boolean };
const base = "/portfolio-read";
const restBase = resolveApiBase({ appendSuffix: true });

async function request<T = PortfolioResult>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await plannerFetch(buildApiUrl(path, { baseUrl: restBase }), {
    ...init, cache: "no-store", headers,
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<T>;
}
export function refreshPortfolio(line: string) { return request(`${base}/refresh/${encodeURIComponent(line)}`, { method: "POST" }); }
export function fetchPortfolioProjection() { return request(`${base}/projection`); }
export function setPortfolioAccepted(ref: string, accepted: boolean) {
  return request(`${base}/projection/${encodeURIComponent(ref)}/acceptance`, { method: "POST", body: JSON.stringify({ accepted }) });
}

export type PortfolioSchedule = {
  contract?: string; producer?: string; version: number; revision?: string;
  observedAt?: string; freshUntil?: string; availability?: string; completeness?: string;
  timezone: string;
  events: { id: string; at: string; channel: string; kind: string; title: string; status: string; source?: { id: string }; portfolioRef?: { line: string; milestone: string }; timeMeaning?: "unspecified"; operator_action?: string; agent_action?: string; done_when?: string; milestone_title?: string }[];
  roadmap: { id: string; title: string; start: string; end?: string; status: string; source?: { id: string }; timeMeaning?: "portfolio-roadmap-window" }[];
  sources?: { id: string; revision: string; observedAt: string; availability: string; completeness: string }[];
  rejections?: PortfolioScheduleRejection[];
  ownerWork?: PortfolioOwnerWork;
};

export type PortfolioScheduleRejection = {
  id: string | null;
  sourceId: "portfolio.operator-schedule";
  field: "draft" | "channel-or-timezone" | "line-or-milestone" | "id" | "event";
  status: "rejected";
  reason: "invalid-draft-path" | "missing-draft" | "invalid-channel-or-timezone" | "invalid-plan-reference" | "invalid-event-id" | "invalid-event";
};

export type PortfolioOwnerWork = {
  contract: string;
  version: number;
  producer?: string;
  revision?: string;
  observedAt?: string;
  availability: string;
  completeness?: string;
  sourceStates: PortfolioOwnerSourceState[];
  items: PortfolioOwnerWorkItem[];
};
export type PortfolioOwnerSourceState = {
  sourceId: string;
  contract?: string;
  version?: number;
  sourceRevision?: string;
  observedAt?: string;
  availability: string;
  completeness: string;
  freshness: string;
  readiness?: string;
  items?: Array<Record<string, unknown>>;
};
export type PortfolioOwnerWorkItem = {
  id: string;
  sourceId: string;
  sourceItemId: string;
  revision: number;
  sourceRevisionId?: string;
  sourceRevision?: string;
  sourceObservedAt?: string;
  sourceFreshness: string;
  sourceCompleteness: string;
  ownerLifecycle: string;
  workIntent: { semanticType?: string; status: string };
  eventTime: { value: string | null; meaning: string; precision: string; timeZone?: string | null };
  ownerRoute?: string | null;
  ownerRouteState?: string;
  ownerContext?: string | null;
  ownerUpdatedAt?: string | null;
  privacyClass?: string;
  ownerMetadata?: {
    draftId?: string | null;
    completionMeaning?: string | null;
    observedAt?: string | null;
    privacyClass?: string;
  };
  effort?: { state: "known"; minutes: number } | { state: "unknown" };
  dependencies?: { state: "known"; items: string[] } | { state: "unknown" };
  portfolioRef?: { line: string; milestone: string } | null;
  provider: { state: string; [key: string]: unknown };
  acceptedAllocation: { state: string; [key: string]: unknown };
  outcome: { state: string; [key: string]: unknown };
};

export type PortfolioScheduleView = {
  observation: { state: "fresh" | "stale" | "partial" | "unavailable" | "incompatible" | "legacy"; checkedAt?: string; observedAt?: string; freshUntil?: string; freshness: "fresh" | "stale" | "unknown"; availability: string; completeness: string; sourceRevision?: string; error?: string };
  lastGood: PortfolioSchedule | null;
  lastGoodFreshness?: "fresh" | "stale" | "unknown";
  current?: PortfolioSchedule | null;
};

export function fetchPortfolioSchedule() { return request<PortfolioScheduleView>(`${base}/schedule`); }
export function refreshPortfolioSchedule() { return request<PortfolioScheduleView>(`${base}/schedule/refresh`, { method: "POST" }); }
