import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

export type Profile = {
  id: string;
  handle: string;
  display_label: string;
  platform_id: string;
  status: string;
  purpose: string;
  environment_ref: string;
  notes: string;
  goals?: string[];
  owner_ref: string;
  automation_mode: string;
  d009_acceptance_ref: string;
  attestations?: Record<string, boolean>;
  lane_grants: string[];
};
export type Action = {
  id: string;
  identity_id: string;
  kind: string;
  window: string;
  status: string;
  rolled_count: number;
  execution_id: string;
  execution_error: string;
  evidence: string;
};
export type Release = {
  id: string;
  identity_id: string;
  action_id: string;
  draft_id: string;
  status: string;
  published_url: string;
  delivery_status: string;
};
export type Platform = {
  id: string;
  manual_handoff_only: boolean;
  daily_ceiling: number;
  action_kinds: string[];
  post_types?: { id: string; format_kind: string }[];
};
type Program = {
  id: string;
  platform_id: string;
  preconditions: string[];
  phases: { allowed: string[] }[];
  provenance: { confidence: string; revisit_trigger: string };
};
export type Ledger = {
  identities: Record<string, Profile>;
  platforms: Record<string, Platform>;
  actions?: Record<string, Action>;
  releases?: Record<string, Release>;
  programs?: Record<string, Program>;
  automation?: Record<string, { profile_key: string; enabled_kinds: string[] }>;
  portfolio: {
    minimum_post_gap_minutes: number;
    window_minutes: number;
    max_posts_per_window: number;
  };
  activity_events?: {
    id: string;
    identity_id: string;
    event_type: string;
    occurred_at: string;
    actor_type: string;
  }[];
  flags?: Record<string, { Metric: string; Value: number; Baseline: number }[]>;
  metric_samples?: Record<
    string,
    {
      release_id: string;
      metric: string;
      value: number;
      delivery_status: string;
    }
  >;
};
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
export function isLedger(value: unknown): value is Ledger {
  return isRecord(value) && isRecord(value.identities) && isRecord(value.platforms);
}
export function isPreview(
  value: unknown,
): value is {
  ReleaseAllowed: boolean;
  BlockingErrors: string[];
  CaptionTruncated: boolean;
  Caption: string;
  MediaPresentation: string;
} {
  return (
    isRecord(value) &&
    typeof value.ReleaseAllowed === "boolean" &&
    (value.ReleaseAllowed || Array.isArray(value.BlockingErrors)) &&
    typeof value.Caption === "string"
  );
}
type Payload = Record<string, unknown>;
export type Save = (path: string, data: Payload, message: string, method?: string) => Promise<void>;
export const path = "/channel-manager";
export const describe = (e: unknown) =>
  e instanceof Error ? e.message : i18n.t(strings.operations.unableToReachChannelManager);
export const display = (s: string) => s.replace(/[._-]+/g, " ");
export const date = (s: string) => new Date(s).toLocaleString();
export function input(data: FormData, key: string) {
  const value = data.get(key);
  return typeof value === "string" ? value.trim() : "";
}
