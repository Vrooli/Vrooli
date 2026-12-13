/**
 * Generated from RCL workspace "ws_8824bf94f5bf6ce102bd32f7c494c8a3" page "pg_personal_planner_schedule_range" display "dp_personal_planner_plan_desktop" state "st_personal_planner_schedule_range_default" revision 3.
 * Update through RCL; behavior remains owned by the receiver's named slots.
 */
import type { CSSProperties, ReactNode } from 'react';

export type ScheduleRangeRegionSlots = {
  "composer"?: ReactNode;
  "feedback"?: ReactNode;
  "job-status"?: ReactNode;
  "proposal"?: ReactNode;
};

export function ScheduleRangeRegion({ slots }: { slots: ScheduleRangeRegionSlots }) {
  return (
    <section data-rcl-region="schedule-range" data-rcl-region-version="1" data-planner-region="schedule-range" aria-label="Schedule placement controls" className="rcl-workspace-region" style={{ display: 'grid', gap: "var(--space-xs, 12px)", minWidth: 0 }}>
      <div data-rcl-node="schedule-range-root" className="rcl-workspace-page" style={{"display":"flex","flexDirection":"column","padding":"0px"} as CSSProperties}>
    <div data-rcl-node="schedule-range-stack" className="rcl-workspace-stack" style={{"display":"flex","flexDirection":"column","gap":"var(--space-sm, 16px)"} as CSSProperties}>
        <div data-rcl-node="composer" data-rcl-slot="composer" className="rcl-workspace-slot">{slots["composer"] ?? <></>}</div>
        <div data-rcl-node="job-status" data-rcl-slot="job-status" className="rcl-workspace-slot">{slots["job-status"] ?? <></>}</div>
        <div data-rcl-node="feedback" data-rcl-slot="feedback" className="rcl-workspace-slot">{slots["feedback"] ?? <></>}</div>
        <div data-rcl-node="proposal" data-rcl-slot="proposal" className="rcl-workspace-slot">{slots["proposal"] ?? <></>}</div>
      </div>
  </div>
    </section>
  );
}

export default ScheduleRangeRegion;
