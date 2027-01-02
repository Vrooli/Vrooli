/** Per-call policy for reproducible cache arms; production defaults enabled. */
export interface LayoutCacheOptions {
  cache: "enabled" | "disabled";
}

/** Resolve the build-selected arm while keeping non-profile builds enabled. */
export function resolveLayoutCacheOptions(mode: string, requestedArm?: string): LayoutCacheOptions {
  if (mode === "profile" && requestedArm && requestedArm !== "enabled" && requestedArm !== "disabled") {
    throw new Error(`Unsupported Swarm Manager layout cache arm: ${requestedArm}`);
  }
  return {
    cache: mode === "profile" && requestedArm === "disabled" ? "disabled" : "enabled",
  };
}

const requestedArm = import.meta.env.VITE_SWARM_MANAGER_LAYOUT_CACHE_ARM;

/** Shared by the app entry and GraphCanvas so every graph capture carries its arm. */
export const graphLayoutCacheOptions = resolveLayoutCacheOptions(import.meta.env.MODE, requestedArm);

if (import.meta.env.MODE === "profile") {
  try {
    // The stable marker is retained in the profile bundle and the BAS trace.
    // Performance Health verifies this before reporting the selected arm.
    performance.mark(`⚛ GraphLayoutCacheArm/${graphLayoutCacheOptions.cache}`);
  } catch {
    // Arm attribution must not prevent the graph from rendering.
  }
}
