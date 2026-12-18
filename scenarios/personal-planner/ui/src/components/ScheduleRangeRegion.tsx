import {
  ScheduleRangeRegion as ScheduleRangeRegionLayout,
  type ScheduleRangeRegionSlots,
} from "./ScheduleRangeRegionLayout.generated";

export type ScheduleRangeSlots = ScheduleRangeRegionSlots;
// Receiver-side mapping copied from the checked source lineage receipt. The
// generated layout and its lineage remain owned by the normal RCL update CLI.
export const ScheduleRangeRegionSource = {
  schema: "rcl.workspace-region-source/v1",
  workspaceId: "ws_8824bf94f5bf6ce102bd32f7c494c8a3",
  pageId: "pg_personal_planner_schedule_range",
  displayId: "dp_personal_planner_plan_desktop",
  stateId: "st_personal_planner_schedule_range_default",
  revision: 3,
  regionId: "schedule-range",
} as const;

/**
 * Presentation boundary for the RCL-owned schedule-range region. PlanPage
 * continues to own every query, mutation, async transition, and callback; this
 * component only places those live behavior slots in the authored layout.
 */
export function ScheduleRangeRegion({
  visible,
  slots,
}: {
  visible: boolean;
  slots: ScheduleRangeSlots;
}) {
  if (!visible) return null;

  return <ScheduleRangeRegionLayout slots={slots} />;
}
