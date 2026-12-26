import { resolveApiBase, buildApiUrl } from "@vrooli/api-base";
import { createClient } from "@connectrpc/connect";
import { createScenarioConnectTransport } from "@vrooli/api-base";
import { IntegrationsService } from "@vrooli/proto-types/command-center/v1/integrations/integrations_pb";
import type { ListIntegrationsResponse } from "@vrooli/proto-types/common/v1/integrations_pb";
import { apiRequestError } from "./apiErrors";

import type { LadderReading } from "./ladder";

/** "wide" gives the hero both figure columns; the scene dims behind it. */
export type BeatLayout = "standard" | "wide";

const API_BASE = resolveApiBase({ appendSuffix: true });
const connectTransport = createScenarioConnectTransport({ baseUrl: resolveApiBase() });
const integrationsClient = createClient(IntegrationsService, connectTransport);

export type Coverage = "NOW" | "IN-REACH" | "MISSING" | "UNREGISTERED";
export type Trust = "VALID" | "CACHED" | "UNAVAILABLE" | "UNTRUSTED";
export type Empirical = "NONE" | "PENDING" | "HIT" | "MISS" | "UNMEASURABLE";

export interface SourceBinding {
  team?: string;
  binding?: string;
  read?: string;
  select?: string;
	 integrationId?: string;
	 featureId?: string;
	 contractVersion?: string;
	 selector?: string;
	 expectedUnit?: string;
	 sourceTimePolicy?: string;
	origin?: string;
  ttlSeconds?: number;
  instrumentStatus?: string;
  instrumentArchetype?: string;
}

export interface Sample {
  value: number;
  series: number[];
  basis: string;
  rows?: PanelRow[];
  ladder?: LadderReading;
}

export interface Reading {
  id: string;
  label: string;
  description?: string;
  unit?: string;
  format?: string;
  source: SourceBinding;
  coverage: Coverage;
  trust: Trust;
  trustReason?: string;
  empirical: Empirical;
  value: number | null;
  kind?: "scalar" | "panel" | "ladder" | "funnel" | "leaderboard" | "posture";
  rows?: PanelRow[];
  ladder?: LadderReading;
  observedAt: string | null;
  ttlSeconds: number;
  target: { direction: string; bar: number | null; barRef?: string; distanceToTarget?: number } | null;
  owner: string | null;
  whatIsNeeded: string | null;
  firstObservedMissing: string | null;
  gapOpenDays: number | null;
  sample: Sample | null;
  prediction: { target: number; direction: string; remainingHorizonSeconds: number } | null;
  trend?: { state: "meaningful" | "neutral" | "insufficient_data" | "not_applicable"; movement?: "up" | "down" | "flat"; delta?: number; percent?: number; comparison?: string; polarity?: "favorable" | "unfavorable" };
  origin: string;
  /** "local", "production", or another deployment's name. */
  origin_env: string;
  origin_display: string;
}

export interface PanelRow {
  key: string; label: string; value: number; share: number; detail?: string; ink?: "solid" | "reduced" | "hollow" | "dotted";
  denominator?: number; denominator_key?: string; rate?: number; probability?: number; verdict?: string; is_control?: boolean; cta_clicks?: number; cta_trials?: number;
}

export interface SourceMetadata {
  from_cache: boolean;
  staleness_ts: string | null;
  integration_id?: string;
  integration_status?: "available" | "unavailable" | "unknown";
  integration_reason_code?: string;
  feature_status?: Record<string, string>;
  origin?: string;
  origin_env?: string;
  origin_display?: string;
}

export interface BoardRoom {
  id: string;
  title: string;
  category?: string;
  theme?: string;
  composition?: string;
  metricIds?: string[];
	beats?: { hero: string; readingIds?: string[]; composition?: string; layout?: BeatLayout; dwellSeconds?: number }[];
	bind?: Record<string, string>;
}

export interface BoardSource {
  name: string;
  team: string;
  instrumentStatus: string;
  instrumentArchetype: string;
  readable: boolean;
  reason: string;
	 integrationId?: string;
	state?: { status: string; reasonCode?: string; checkedAt?: string; featureStatus?: Record<string, string> };
}

export type IntegrationsResponse = ListIntegrationsResponse;

export interface BoardResponse {
  schemaVersion: string;
  generatedAt: string;
  rooms: BoardRoom[];
  denominator: { outcomeCategories: number; confidence: string; rationale: string };
  sources: BoardSource[];
}

export interface BoardSettings {
  cycleSeconds: number;
  transition: string;
  rooms: { id: string; enabled: boolean }[];
}

export const DEFAULT_BOARD_SETTINGS: BoardSettings = {
  cycleSeconds: 60,
  transition: "crossfade",
  rooms: [],
};

/** One room as the panorama sees it: every reading it holds. */
export interface Constellation {
  room: BoardRoom;
  readings: Reading[];
}

export interface RoomResponse {
  room: BoardRoom;
  readings: Reading[];
  sources: Record<string, SourceMetadata>;
  /** Set only for a panorama room: every other room, in registry order. */
  constellations?: Constellation[];
}

export type FocusKind = "untrusted-reading" | "source-unavailable" | "no-instrument" | "no-pipeline" | "unregistered-outcome";

export interface FocusEntry {
  kind: FocusKind;
  owner: string;
  reason: string;
  metricId?: string;
  rankReason: string;
}

export interface FocusResponse {
  generatedAt: string;
  entries: FocusEntry[];
}

export interface OpenLoopSelfEntry {
  id: string;
  reason: string;
  firstObservedMissing: string;
  gapOpenDays: number;
}

export interface OpenLoopResponse {
  generatedAt: string;
  missing: Reading[];
  unregistered: Reading[];
  self: OpenLoopSelfEntry[];
}

async function getJSON<T>(path: string): Promise<T> {
  const url = buildApiUrl(path, { baseUrl: API_BASE });
  const res = await fetch(url, { headers: { Accept: "application/json" }, cache: "no-store" });
  if (!res.ok) {
    throw await apiRequestError(res, "API request failed");
  }
  return res.json() as Promise<T>;
}

export const fetchBoard = (): Promise<BoardResponse> => getJSON("/board");
export const fetchBoardSettings = (): Promise<BoardSettings> => getJSON("/board-settings");
export async function saveBoardSettings(settings: BoardSettings): Promise<BoardSettings> {
  const url = buildApiUrl("/board-settings", { baseUrl: API_BASE });
  const res = await fetch(url, { method: "PUT", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify(settings) });
  if (!res.ok) throw await apiRequestError(res, "Board settings save failed");
  return res.json() as Promise<BoardSettings>;
}
export const fetchRoom = (id: string, samples: string): Promise<RoomResponse> => getJSON(`/rooms/${id}?samples=${samples}`);
export const fetchFocus = (): Promise<FocusResponse> => getJSON("/focus");
export const fetchOpenLoop = (): Promise<OpenLoopResponse> => getJSON("/open-loop");
export const fetchIntegrations = (): Promise<IntegrationsResponse> => integrationsClient.list({});

export type CatalogEntry = Record<string, unknown> & { id: string };
export type Catalogs = Record<string, CatalogEntry[]>;
export const fetchCatalogs = (): Promise<Catalogs> => getJSON("/catalogs");
export async function saveCatalogEntry(catalog: string, entry: CatalogEntry): Promise<CatalogEntry> {
  const url = buildApiUrl(`/catalogs/${catalog}/${encodeURIComponent(entry.id)}`, { baseUrl: API_BASE });
  const res = await fetch(url, { method: "PUT", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify(entry) });
  if (!res.ok) throw new Error(`Catalog save failed: ${res.status.toString()}`);
  return res.json() as Promise<CatalogEntry>;
}
export async function deleteCatalogEntry(catalog: string, id: string): Promise<void> {
  const url = buildApiUrl(`/catalogs/${catalog}/${encodeURIComponent(id)}`, { baseUrl: API_BASE });
  const res = await fetch(url, { method: "DELETE", headers: { Accept: "application/json" } });
  if (!res.ok) throw new Error(`Catalog delete failed: ${res.status.toString()}`);
}

export const hasValue = (reading: Pick<Reading, "value">): reading is Reading & { value: number } =>
  typeof reading.value === "number" && Number.isFinite(reading.value);
