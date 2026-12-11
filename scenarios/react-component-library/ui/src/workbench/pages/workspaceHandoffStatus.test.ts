import { describe, expect, it } from "vitest";

import { workspaceHandoffStatus } from "./workspaceHandoffStatus";

describe("workspaceHandoffStatus", () => {
  it("distinguishes aligned and diverged receiver revisions", () => {
    expect(workspaceHandoffStatus(3, 3)).toBe("aligned");
    expect(workspaceHandoffStatus(3, 4)).toBe("workspace-ahead");
    expect(workspaceHandoffStatus(4, 3)).toBe("receiver-ahead");
  });

  it("declines to label invalid revision numbers", () => {
    expect(workspaceHandoffStatus(0, 1)).toBeNull();
    expect(workspaceHandoffStatus(1.5, 2)).toBeNull();
    expect(workspaceHandoffStatus(Number.MAX_SAFE_INTEGER + 1, 2)).toBeNull();
  });
});
