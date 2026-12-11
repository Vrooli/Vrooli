import { act, cleanup, fireEvent, renderHook, waitFor } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { getWorkspaceMock, saveWorkspaceMock } = vi.hoisted(() => ({
  getWorkspaceMock: vi.fn(),
  saveWorkspaceMock: vi.fn(),
}));

vi.mock("../../api/workspaces", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/workspaces")>();
  return {
    ...actual,
    getWorkspace: getWorkspaceMock,
    saveWorkspace: saveWorkspaceMock,
  };
});

import {
  DisplayDevice,
  WorkspaceProvenance,
  type Workspace,
} from "../../api/workspaces";
import { useWorkspacePersistence, workspaceSignature } from "./useWorkspacePersistence";

const baseWorkspace: Workspace = {
  $typeName: "vrooli.react_component_library.v1.workspace.Workspace",
  id: "ws_reconnect",
  name: "Reconnect proof",
  summary: "",
  provenance: WorkspaceProvenance.AUTHORED,
  tags: [],
  bindingScenario: "",
  bindingPage: "",
  themeJson: "{}",
  optionsJson: "{}",
  revision: 1,
  createdAt: "",
  updatedAt: "",
  originWorkspaceId: "",
  pages: [
    {
      $typeName: "vrooli.react_component_library.v1.workspace.WorkspacePage",
      id: "page",
      name: "Page",
      route: "/",
      pageTypeId: "",
      sortOrder: 0,
      specJson: "{}",
      displays: [
        {
          $typeName: "vrooli.react_component_library.v1.workspace.WorkspaceDisplay",
          id: "display",
          device: DisplayDevice.DESKTOP,
          width: 1180,
          height: 780,
          sortOrder: 0,
          states: [],
        },
      ],
    },
  ],
};

function setup() {
  const editedWorkspace = { ...baseWorkspace, name: "Edited while offline" };
  const workspaceRef = { current: baseWorkspace as Workspace | null };
  const options = {
    workspaceId: baseWorkspace.id,
    workspace: baseWorkspace as Workspace | null,
    workspaceRef,
    pageIdRef: { current: "page" },
    displayIdRef: { current: "display" },
    signature: workspaceSignature(baseWorkspace),
    readOnly: false,
    setModel: vi.fn(),
    setPageId: vi.fn(),
    setDisplayId: vi.fn(),
    setStateByDisplay: vi.fn(),
    setSelectedId: vi.fn(),
  };
  const hook = renderHook((props) => useWorkspacePersistence(props), {
    initialProps: options,
  });
  return { ...hook, options, editedWorkspace };
}

describe("useWorkspacePersistence reconnect recovery", () => {
  beforeEach(() => {
    getWorkspaceMock.mockResolvedValue(baseWorkspace);
    saveWorkspaceMock.mockReset();
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("retries a failed dirty save once when connectivity returns", async () => {
    saveWorkspaceMock
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ ...baseWorkspace, revision: 2 });
    const { result, rerender, options, editedWorkspace } = setup();
    await waitFor(() => expect(result.current.ready).toBe(true));

    options.workspaceRef.current = editedWorkspace;
    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
    });
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    await waitFor(() => expect(result.current.saveFailed).toBe(true));

    fireEvent(window, new Event("online"));
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(2));
    await waitFor(() => {
      expect(result.current.saveFailed).toBe(false);
      expect(result.current.saved?.revision).toBe(2);
    });
    expect(saveWorkspaceMock).toHaveBeenLastCalledWith(editedWorkspace, 1);
  });

  it("queues one retry when connectivity returns before an in-flight save fails", async () => {
    let rejectFirst!: (reason: Error) => void;
    const firstAttempt = new Promise<Workspace>((_resolve, reject) => {
      rejectFirst = reject;
    });
    saveWorkspaceMock
      .mockReturnValueOnce(firstAttempt)
      .mockResolvedValueOnce({ ...baseWorkspace, revision: 2 });
    const { result, rerender, options, editedWorkspace } = setup();
    await waitFor(() => expect(result.current.ready).toBe(true));

    options.workspaceRef.current = editedWorkspace;
    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
    });
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    fireEvent(window, new Event("online"));
    expect(saveWorkspaceMock).toHaveBeenCalledTimes(1);

    await act(async () => rejectFirst(new Error("connection dropped")));
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.saveFailed).toBe(false));
    expect(saveWorkspaceMock).toHaveBeenLastCalledWith(editedWorkspace, 1);
  });

  it("leaves a second reconnect failure visible without looping", async () => {
    saveWorkspaceMock
      .mockRejectedValueOnce(new Error("offline"))
      .mockRejectedValueOnce(new Error("still offline"));
    const { result, rerender, options, editedWorkspace } = setup();
    await waitFor(() => expect(result.current.ready).toBe(true));

    options.workspaceRef.current = editedWorkspace;
    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
    });
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    fireEvent(window, new Event("online"));
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.saving).toBe(false));

    await new Promise((resolve) => setTimeout(resolve, 950));
    expect(saveWorkspaceMock).toHaveBeenCalledTimes(2);
    expect(result.current.saveFailed).toBe(true);
    rerender({ ...options, workspace: editedWorkspace, signature: workspaceSignature(editedWorkspace), readOnly: true });
  });

  it("does not retry a conflicted save when connectivity returns", async () => {
    getWorkspaceMock
      .mockResolvedValueOnce(baseWorkspace)
      .mockResolvedValueOnce({ ...baseWorkspace, revision: 2 });
    saveWorkspaceMock.mockRejectedValueOnce(new ConnectError("stale revision", Code.Aborted));
    const { result, rerender, options, editedWorkspace } = setup();
    await waitFor(() => expect(result.current.ready).toBe(true));

    options.workspaceRef.current = editedWorkspace;
    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
    });
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    await waitFor(() => expect(result.current.conflict?.current.revision).toBe(2));

    fireEvent(window, new Event("online"));
    await act(async () => Promise.resolve());
    expect(saveWorkspaceMock).toHaveBeenCalledTimes(1);
  });

  it("does not retry a failed save after the workspace becomes read-only", async () => {
    saveWorkspaceMock.mockRejectedValueOnce(new Error("offline"));
    const { result, rerender, options, editedWorkspace } = setup();
    await waitFor(() => expect(result.current.ready).toBe(true));

    options.workspaceRef.current = editedWorkspace;
    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
    });
    await waitFor(() => expect(saveWorkspaceMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    await waitFor(() => expect(result.current.saveFailed).toBe(true));

    rerender({
      ...options,
      workspace: editedWorkspace,
      signature: workspaceSignature(editedWorkspace),
      readOnly: true,
    });
    fireEvent(window, new Event("online"));
    await act(async () => Promise.resolve());
    expect(saveWorkspaceMock).toHaveBeenCalledTimes(1);
  });
});
