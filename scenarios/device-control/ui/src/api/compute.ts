import { useQuery } from "@tanstack/react-query";

import { useOperatorGeneration } from "../app/operator";
import { request } from "./client";
import { scenarioOrigin } from "./scenarioOrigin";

// Compute Manager owns renting computers. Studio only links to it.
export function useComputeManager() {
  const generation = useOperatorGeneration();
  return useQuery({
    queryKey: ["compute-manager", generation],
    queryFn: ({ signal }) => request<{ manager_url?: string }>("/api/v1/surfaces/compute", { signal }),
    select: (data) => scenarioOrigin(data.manager_url, "compute-manager")?.href,
    staleTime: 30_000,
    retry: false,
  });
}
