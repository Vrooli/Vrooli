// DOC: docs/internal/SEAMS.md#capability-registry-seam-api
import { useActionQuery } from "../lib/actionQueries";
import { fetchCapabilities, type CapabilitiesResponse } from "../api/capabilities";

/**
 * React-query hook for polling dependency capabilities.
 * Mirrors git-control-tower's useCapabilities pattern with 30s refetch.
 *
 * @param enabled - Pass false to pause fetching (e.g. when the settings modal is closed).
 */
export function useCapabilities(enabled = true) {
  return useActionQuery<CapabilitiesResponse, Error>({
    queryKey: ["capabilities"],
    queryFn: fetchCapabilities,
    refetchInterval: 30_000,
    enabled,
    meta: { operation: "capabilities.list" },
  });
}
