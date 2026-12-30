import { getShoppingPreview } from "../../api/planning";
import { shoppingListQueryKey } from "../../api/queryKeys";
import { nextSevenDates } from "../../lib/dates";

export function weeklyShoppingQuery(workspaceId: string, day: string) {
  const toDate = nextSevenDates(new Date(day + "T12:00:00"))[6];
  return {
    queryKey: shoppingListQueryKey(workspaceId, day, toDate),
    queryFn: async () => {
      return (await getShoppingPreview({ workspaceId, expectedRevision: -1n, fromDate: day, toDate })).lines;
    },
    staleTime: 60_000,
    retry: false,
  };
}
