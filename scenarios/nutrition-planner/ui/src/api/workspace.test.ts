import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { WorkspaceSchema } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";

const listWorkspaces = vi.hoisted(() => vi.fn());
const createWorkspace = vi.hoisted(() => vi.fn());
vi.mock("@connectrpc/connect", () => ({ createClient: () => ({ listWorkspaces, createWorkspace }) }));
vi.mock("./client", () => ({ transport: {}, freshTransport: {} }));

import { ensureWorkspace } from "./workspace";

describe("workspace API", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    window.history.replaceState(null, "", "/today");
  });

  it("reuses the first workspace", async () => {
    const workspace = create(WorkspaceSchema, { id: "w1", name: "Daily" });
    listWorkspaces.mockResolvedValue({ workspaces: [workspace] });
    await expect(ensureWorkspace()).resolves.toBe(workspace);
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it("creates a workspace when none exists", async () => {
    const workspace = create(WorkspaceSchema, { id: "w1", name: "Daily" });
    listWorkspaces.mockResolvedValue({ workspaces: [] });
    createWorkspace.mockResolvedValue({ workspace });
    await expect(ensureWorkspace()).resolves.toBe(workspace);
    expect(createWorkspace).toHaveBeenCalledWith(expect.objectContaining({ name: "My Nooch workspace", idempotencyKey: expect.any(String) }));
  });


  it("uses only the server-provided dataset and ignores workspace links and browser storage", async () => {
    const demo = create(WorkspaceSchema, { id: "nooch-demo", name: "Nooch demo" });
    const local = create(WorkspaceSchema, { id: "w1", name: "Daily" });
    listWorkspaces.mockResolvedValue({ workspaces: [demo, local] });
    await expect(ensureWorkspace()).resolves.toBe(demo);

    window.history.replaceState(null, "", "/today?workspace=nooch-demo");
    await expect(ensureWorkspace()).resolves.toBe(demo);
    window.localStorage.setItem("nooch.activeWorkspace", demo.id);
    window.history.replaceState(null, "", "/week?workspace=missing");
    await expect(ensureWorkspace()).resolves.toBe(demo);
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it("rejects a hollow create response", async () => {
    listWorkspaces.mockResolvedValue({ workspaces: [] });
    createWorkspace.mockResolvedValue({});
    await expect(ensureWorkspace()).rejects.toThrow("no workspace");
  });

  it("does not bootstrap a workspace during a fresh offline read", async () => {
    listWorkspaces.mockResolvedValue({ workspaces: [] });
    await expect(ensureWorkspace({ fresh: true })).rejects.toThrow("workspace is unavailable");
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it("shares concurrent bootstrap calls without retaining a stale workspace", async () => {
    const first = create(WorkspaceSchema, { id: "first" });
    const next = create(WorkspaceSchema, { id: "next" });
    listWorkspaces.mockResolvedValueOnce({ workspaces: [first] }).mockResolvedValue({ workspaces: [next] });
    await expect(Promise.all([ensureWorkspace(), ensureWorkspace()])).resolves.toEqual([first, first]);
    await expect(ensureWorkspace()).resolves.toBe(next);
    expect(listWorkspaces).toHaveBeenCalledTimes(2);
  });
});
