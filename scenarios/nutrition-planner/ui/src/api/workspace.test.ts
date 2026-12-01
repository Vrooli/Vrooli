import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { WorkspaceSchema } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";

const listWorkspaces = vi.hoisted(() => vi.fn());
const createWorkspace = vi.hoisted(() => vi.fn());
vi.mock("@connectrpc/connect", () => ({ createClient: () => ({ listWorkspaces, createWorkspace }) }));
vi.mock("./client", () => ({ transport: {}, freshTransport: {} }));

import { ensureWorkspace, selectWorkspace } from "./workspace";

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


  it("keeps the demo out of the implicit default and remembers an explicit deep link", async () => {
    const daily = create(WorkspaceSchema, { id: "w1", name: "Daily" });
    const demo = create(WorkspaceSchema, { id: "nooch-demo", name: "Nooch demo" });
    listWorkspaces.mockResolvedValue({ workspaces: [demo, daily] });
    await expect(ensureWorkspace()).resolves.toBe(daily);

    window.history.replaceState(null, "", "/today?workspace=nooch-demo");
    await expect(ensureWorkspace()).resolves.toBe(demo);
    window.history.replaceState(null, "", "/week");
    await expect(ensureWorkspace()).resolves.toBe(demo);
    selectWorkspace(daily.id);
    await expect(ensureWorkspace()).resolves.toBe(daily);
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it("rejects a hollow create response", async () => {
    listWorkspaces.mockResolvedValue({ workspaces: [] });
    createWorkspace.mockResolvedValue({});
    await expect(ensureWorkspace()).rejects.toThrow("no workspace");
  });

  it("keeps a stale link from opening or creating another workspace", async () => {
    listWorkspaces.mockResolvedValue({ workspaces: [create(WorkspaceSchema, { id: "personal", name: "Kitchen" })] });
    selectWorkspace("personal");
    window.history.replaceState(null, "", "/today?workspace=missing");
    await expect(ensureWorkspace()).rejects.toThrow("workspace in this link is unavailable");
    expect(createWorkspace).not.toHaveBeenCalled();
    window.history.replaceState(null, "", "/today");
    await expect(ensureWorkspace()).resolves.toMatchObject({ id: "personal" });
  });
});
