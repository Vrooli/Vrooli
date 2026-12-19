import { renderWithShell } from "../../observatory/testing/rig";
import { QueryClient, useQueryClient } from "@tanstack/react-query";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { plannerFetch } from "../../api/client";
import { strings } from "../../consts/strings";
import { WorkspaceAccess, WorkspaceAccount } from "./WorkspaceAccess";
import { useWorkspaceSession } from "./workspaceSession";

const labels = strings.workspaceAccess;
const alpha = { workspace: "alpha", email: "alpha@example.test" };
const bravo = { workspace: "bravo", email: "bravo@example.test" };

function json(value: unknown, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function openWorkspace(capture: (client: QueryClient) => void = () => undefined) {
  function PrivateContent() {
    capture(useQueryClient());
    const session = useWorkspaceSession();
    return <><h2>Workspace {session?.workspace}</h2><WorkspaceAccount /></>;
  }
  renderWithShell(<WorkspaceAccess><PrivateContent /></WorkspaceAccess>);
}

describe("private browser workspace", () => {
  let fetchSpy: ReturnType<typeof vi.fn<typeof fetch>>;
  beforeEach(() => {
    fetchSpy = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", fetchSpy);
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it.each([undefined, "local_multi_user", "remote_vrooli"])("opens a verified workspace without a Planner login in mode %s", async (mode) => {
    fetchSpy.mockResolvedValueOnce(json({ session: alpha, mode }));
    openWorkspace();

    expect(screen.queryByRole("heading", { name: "Workspace alpha" })).not.toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Workspace alpha" })).toBeInTheDocument();
    expect(screen.getByRole("group", { name: labels.account })).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, request] = fetchSpy.mock.calls[0] ?? [];
    expect(url).toMatchObject({ pathname: "/api/v1/access/status" });
    expect(request).toMatchObject({ credentials: "same-origin", cache: "no-store", redirect: "error", body: "{}" });
  });

  it("opens the local planner without an account card", async () => {
    const localWorkspace = "local-planner";
    const workspaceHeading = `Workspace ${localWorkspace}`;
    fetchSpy.mockResolvedValueOnce(json({ mode: "personal_local", session: { workspace: localWorkspace } }))
      .mockResolvedValueOnce(json({ items: [] }));
    openWorkspace();

    expect(await screen.findByRole("heading", { name: workspaceHeading })).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: labels.account })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    await plannerFetch("/api/v1/work");
    const [, request] = fetchSpy.mock.calls[1] ?? [];
    const headers = new Headers(request?.headers);
    expect(headers.get("X-Personal-Planner-Workspace")).toBe(localWorkspace);
    expect(headers.has("Authorization")).toBe(false);
  });

  it("keeps private routes locked for an invalid workspace value", async () => {
    fetchSpy.mockResolvedValueOnce(json({ session: { workspace: 1 } })).mockResolvedValueOnce(json({ session: alpha }));
    openWorkspace();

    expect(await screen.findByText(labels.statusUnavailable)).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /Workspace/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: labels.retryStatus }));
    expect(await screen.findByRole("heading", { name: "Workspace alpha" })).toBeInTheDocument();
    expect(fetchSpy).toHaveBeenCalledTimes(2);
  });

  it("pins data requests to the active workspace and drops query and mutation caches on identity change", async () => {
    fetchSpy.mockResolvedValueOnce(json({ session: alpha }))
      .mockResolvedValueOnce(json({ code: "unauthenticated" }, 401))
      .mockResolvedValueOnce(json({ session: bravo }));
    let activeClient: QueryClient | undefined;
    openWorkspace((client) => { activeClient = client; });
    await screen.findByRole("heading", { name: "Workspace alpha" });
    if (!activeClient) throw new Error("Workspace did not mount a query client");
    const original = activeClient;
    original.setQueryData(["today"], "private alpha data");
    original.getMutationCache().build(original, { mutationKey: ["alpha command"] });
    await act(async () => {
      await plannerFetch("/api/v1/work/alpha/complete", { method: "POST" });
    });
    expect(await screen.findByRole("heading", { name: "Workspace bravo" })).toBeInTheDocument();
    const [, request] = fetchSpy.mock.calls[1] ?? [];
    expect(new Headers(request?.headers).get("X-Personal-Planner-Workspace")).toBe("alpha");
    expect(activeClient).not.toBe(original);
    expect(activeClient.getQueryData(["today"])).toBeUndefined();
    expect(original.getQueryCache().getAll()).toHaveLength(0);
    expect(original.getMutationCache().getAll()).toHaveLength(0);
  });

  it("keeps private routes locked after a failed status check and allows retry", async () => {
    fetchSpy.mockResolvedValueOnce(json({ code: "unavailable" }, 503))
      .mockResolvedValueOnce(json({ session: alpha }));
    openWorkspace();
    expect(await screen.findByText(labels.statusUnavailable)).toHaveTextContent(labels.statusUnavailable);
    expect(screen.queryByRole("heading", { name: "Workspace alpha" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: labels.retryStatus }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "Workspace alpha" })).toBeInTheDocument());
  });

  it("leaves the workspace closed when the launcher supplies no verified identity", async () => {
    fetchSpy.mockResolvedValueOnce(json({ session: null }));
    openWorkspace();
    expect(await screen.findByText(labels.workspaceUnavailable)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Workspace alpha" })).not.toBeInTheDocument();
  });
});
