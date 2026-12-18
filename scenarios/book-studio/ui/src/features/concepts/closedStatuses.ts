import type { QualityConfig } from "../../api/studio";

const CLOSED_FALLBACK = ["fixed", "verified", "accepted", "wontfix", "duplicate"];

/** Finding statuses that count as settled, from the quality config's trust policy. */
export function closedStatuses(config: QualityConfig): Set<string> {
  const configured = config.trust_policy?.closed_statuses;
  return new Set(configured && configured.length > 0 ? configured : CLOSED_FALLBACK);
}

const FLAG_CLOSED_FALLBACK = ["resolved", "dismissed"];

/** Flag statuses that count as settled: the ones the quality config marks closed. */
export function closedFlagStatuses(config: QualityConfig): Set<string> {
  const configured = (config.flag_statuses ?? []).filter((status) => status.closed === true).map((status) => status.id);
  return new Set(configured.length > 0 ? configured : FLAG_CLOSED_FALLBACK);
}
