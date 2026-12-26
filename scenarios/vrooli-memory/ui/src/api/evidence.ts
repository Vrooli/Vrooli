import type { UseQueryResult } from "@tanstack/react-query";

// Refresh displayed evidence against the server while this tab is active.
// Until it returns, the previously delivered result stays out of the UI.
export const evidenceQueryOptions = {
  staleTime: 0,
  gcTime: 0,
  retry: false,
  refetchOnMount: "always",
  refetchOnWindowFocus: "always",
  refetchOnReconnect: "always",
  refetchInterval: 15_000,
  networkMode: "always",
} as const;

export function currentEvidence<T>(query: UseQueryResult<T>): T | undefined {
  return query.isSuccess && !query.isFetching ? query.data : undefined;
}
