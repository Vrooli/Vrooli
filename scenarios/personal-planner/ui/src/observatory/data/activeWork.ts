import { queryOptions } from "@tanstack/react-query";
import { WorkItemListScope } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { workClient } from "../../api/work";
import { refetchSharedOnMount, workKeys } from "./queryKeys";

export const WORK_LIST_LIMIT = 1000;

// Cache the wire list once. Today and the palette select different views
// without keeping a second list or losing fields needed by recent captures.
export const activeWorkQuery = queryOptions({
  queryKey: workKeys.active,
  queryFn: async () => (await workClient.listWorkItems({ scope: WorkItemListScope.ACTIVE, limit: WORK_LIST_LIMIT })).workItems,
  refetchOnMount: refetchSharedOnMount,
});
