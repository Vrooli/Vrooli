import { beforeEach, describe, expect, it } from "vitest";
import { createMockSession } from "../test-utils/mocks";
import type { WorkspaceLayoutDTO } from "../api/workspace";
import { useWorkspaceStore as workspace } from "../stores/useWorkspaceStore";
import { applyWorkspaceLayout } from "./applyWorkspaceLayout";

const sessions = ["a", "b"].map(id => createMockSession({
  id, shell: "/bin/bash", display_label: "Build " + id,
}));
const options = { initial: false, supportsMessages: () => false };

function snapshot(): WorkspaceLayoutDTO {
  return {
    active_pane: "b",
    panes: sessions.map(({ id }, index) => ({
      session_id: id, name: index ? "Custom" : "bash",
      header_color: "red", theme_id: "dark", font_size: 14,
      group_id: "g", sort_order: index, supports_messages_view: false, manually_unread: false,
    })),
    roles: [],
    groups: [{ id: "g", name: "Team", color: "red", sort_order: 0, is_collapsed: false }],
  };
}

describe("workspace snapshots", () => {
  beforeEach(() => {
    workspace.setState({ panes: [], activePane: null, groups: [], roles: [] });
    applyWorkspaceLayout(snapshot(), sessions, { ...options, initial: true });
  });

  it("uses live labels over shell defaults and keeps custom titles and local focus", () => {
    expect(workspace.getState().panes.map(p => p.name)).toEqual(["Build a", "Custom"]);
    const updated = snapshot();
    updated.active_pane = "a";
    updated.panes.forEach(p => { if (p.session_id === "a") p.name = "terminal"; });
    updated.groups.forEach(g => { g.name = "Design"; });
    applyWorkspaceLayout(updated, sessions.map(s => ({ ...s, display_label: "Updated" })), options);
    expect(workspace.getState().panes.map(p => p.name)).toEqual(["Updated", "Custom"]);
    expect(workspace.getState().groups[0]?.name).toBe("Design");
    expect(workspace.getState().activePane).toBe("b");
  });

  it("keeps membership through a missing row, then applies a remote ungroup alongside a local rename", () => {
    const updated = snapshot();
    updated.panes.pop();
    applyWorkspaceLayout(updated, sessions, options);
    const baseline = workspace.getState();
    expect(baseline.panes[1]?.groupId).toBe("g");
    baseline.renamePaneById("b", "Edited here");
    const removed = snapshot();
    removed.groups = [];
    removed.panes.forEach(p => { p.group_id = null; });
    applyWorkspaceLayout(removed, sessions, { ...options, baseline });
    expect(workspace.getState().panes[1]).toMatchObject({ name: "Edited here", groupId: null });
    expect(workspace.getState().groups).toEqual([]);
  });
});
