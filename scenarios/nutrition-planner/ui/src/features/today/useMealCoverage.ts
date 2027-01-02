import { queryOptions, useQuery } from "@tanstack/react-query";
import { getRecipeCoverage } from "../../api/nutrition";

export function mealCoverageQuery(workspaceId: string, recipeId: string, revision: bigint, quantity: string) {
  return queryOptions({
    queryKey: ["recipe-coverage", workspaceId, recipeId, revision.toString(), quantity],
    queryFn: () => getRecipeCoverage({ workspaceId, recipeId, recipeRevision: revision, quantity }),
    enabled: Boolean(workspaceId && recipeId && revision > 0n && quantity),
    retry: false, staleTime: 300_000,
  });
}

export function useMealCoverage(workspaceId: string, recipeId: string, revision: bigint, quantity: string) {
  return useQuery(mealCoverageQuery(workspaceId, recipeId, revision, quantity)).data;
}
