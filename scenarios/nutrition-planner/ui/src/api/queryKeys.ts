/** Canonical cache keys shared by the shell and its open views. */
export const queryKeys = {
  workspace: ["shell", "workspace"] as const,
  shoppingList: (workspaceId: string, fromDate: string, toDate: string) =>
    ["shopping-list", workspaceId, fromDate, toDate] as const,
  mealPlan: (workspaceId: string, fromDate: string, toDate: string) =>
    ["meal-plan", workspaceId, fromDate, toDate] as const,
};

export const workspaceQueryKey = queryKeys.workspace;
export const shoppingListQueryKey = queryKeys.shoppingList;
export const mealPlanQueryKey = queryKeys.mealPlan;
