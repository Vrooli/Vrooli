/**
 * The one resolution of the workspace's time zone.
 *
 * A profile's first revision carrying "UTC" is the server's unset default;
 * an explicitly saved UTC increments the revision and stays UTC. Until a zone
 * is saved (or when there is no profile yet), the device's local zone is the
 * default, with "UTC" only as the browser fallback.
 */

export type ZoneProfile = { timezone?: string; revision?: bigint };

/** The device's IANA zone, or "UTC" when the runtime will not say. */
export function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/** True only for the server's fresh, never-saved profile placeholder. */
export function isFreshUtc(profile?: ZoneProfile): boolean {
  return profile?.revision === 1n && profile.timezone === "UTC";
}

/** Explicit saved profile zone wins; fresh placeholder or no profile uses the device zone. */
export function workspaceZone(profile?: ZoneProfile): string {
  return profile?.timezone && !isFreshUtc(profile) ? profile.timezone : browserZone();
}
