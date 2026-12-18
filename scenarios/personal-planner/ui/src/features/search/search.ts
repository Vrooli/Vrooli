import { API_BASE, plannerFetch } from "../../api/client";
import { isRecord, readPrivateResponse } from "../../api/privateResponse";

type SearchResultBase = { id: string; title: string; source: string; source_label?: string };
export type SearchResult = SearchResultBase & (
  | { kind: "work" | "goal" | "commitment" }
  | { kind: "milestone"; parent_id: string }
  | { kind: "source"; stale?: boolean }
  | { kind: "event"; date: string }
);

type SearchResponse = { items: SearchResult[]; has_more: boolean };

function isSearchResult(value: unknown): value is SearchResult {
  if (!isRecord(value) || typeof value.id !== "string" || typeof value.title !== "string" ||
      typeof value.source !== "string" || (value.source_label !== undefined && typeof value.source_label !== "string")) return false;
  switch (value.kind) {
    case "work": case "goal": case "commitment": return true;
    case "milestone": return typeof value.parent_id === "string";
    case "source": return value.stale === undefined || typeof value.stale === "boolean";
    case "event": return typeof value.date === "string";
    default: return false;
  }
}

function isSearchResponse(value: unknown): value is SearchResponse {
  return isRecord(value) && typeof value.has_more === "boolean" && Array.isArray(value.items) && value.items.every(isSearchResult);
}

export async function searchTitles(query: string, signal: AbortSignal): Promise<SearchResponse> {
  const response = await plannerFetch(`${API_BASE}/api/v1/search?${new URLSearchParams({ q: query })}`, { signal, cache: "no-store" });
  return readPrivateResponse(response, isSearchResponse);
}

function route(path: string, params: Record<string, string>): string {
  return `${path}?${new URLSearchParams(params)}`;
}

export function resultPath(result: SearchResult): string {
  switch (result.kind) {
    case "work": return route("/plan/work", { id: result.id });
    case "commitment": return route("/plan", { view: "commitments", commitment: result.id });
    case "goal": return route("/goals", { goal: result.id });
    case "milestone": return route("/goals", { goal: result.parent_id, milestone: result.id });
    case "source": return route("/plan/source-intents", { source: result.source, intent: result.id });
    case "event": return route("/plan", { view: "month", date: result.date, event: result.id });
  }
}
