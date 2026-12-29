import { describe, expect, it } from "vitest";

import { agentsPath, parseWorkspaceRoute } from "./workspaceRoutes";

describe("the address of Manage agents", () => {
  it("names the list or one agent, and keeps the caller's query", () => {
    expect(parseWorkspaceRoute("/agents")).toEqual({ kind: "agents" });
    expect(parseWorkspaceRoute("/agents/claude", "?back=%2Fsettings")).toEqual({ kind: "agents", agentId: "claude" });
    expect(agentsPath()).toBe("/agents");
    expect(agentsPath("claude", "?back=%2Fsettings")).toBe("/agents/claude?back=%2Fsettings");
  });
});
