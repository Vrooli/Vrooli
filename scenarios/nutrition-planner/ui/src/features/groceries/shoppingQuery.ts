import { getShoppingPreview } from "../../api/planning";
import { nextSevenDates } from "../../lib/dates";

export function weeklyShoppingQuery(workspaceId: string, day: string) {
  return {
    queryKey: ["shell", "groceries", workspaceId, day] as const,
    queryFn: async () => {
      const toDate = nextSevenDates(new Date(day + "T12:00:00"))[6];
      return (await getShoppingPreview({ workspaceId, expectedRevision: -1n, fromDate: day, toDate })).lines;
    },
    staleTime: 60_000,
    retry: false,
  };
}
