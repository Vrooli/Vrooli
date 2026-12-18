import { describe, expect, it } from "vitest";

import { rclWorkspaceHandoffPath } from "./rclWorkspaceHandoff";

describe("RCL workspace handoff address", () => {
  it("pins the workspace composition and normal return route", () => {
    const path = rclWorkspaceHandoffPath({
      workspaceId: "ws_8824bf94f5bf6ce102bd32f7c494c8a3",
      pageId: "pg_personal_planner_schedule_range",
      displayId: "dp_personal_planner_plan_desktop",
      stateId: "st_personal_planner_schedule_range_default",
      revision: 3,
      regionId: "schedule-range",
    });
    const parsed = new URL(path, "https://rcl.test");
    expect(parsed.pathname).toBe("/design");
    expect(parsed.searchParams.get("workspace")).toBe("ws_8824bf94f5bf6ce102bd32f7c494c8a3");
    expect(parsed.searchParams.get("page")).toBe("pg_personal_planner_schedule_range");
    expect(parsed.searchParams.get("display")).toBe("dp_personal_planner_plan_desktop");
    expect(parsed.searchParams.get("state")).toBe("st_personal_planner_schedule_range_default");
    expect(parsed.searchParams.get("sourceRevision")).toBe("3");
    expect(parsed.searchParams.get("sourceRegion")).toBe("schedule-range");
    expect(parsed.searchParams.get("returnScenario")).toBe("personal-planner");
    expect(parsed.searchParams.get("returnPath")).toBe("/plan");
  });
});
