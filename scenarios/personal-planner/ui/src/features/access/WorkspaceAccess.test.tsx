import { renderWithShell } from "../../observatory/testing/rig";
import { QueryClient, useQueryClient } from "@tanstack/react-query";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { WatchLiveChangesOptions } from "@vrooli/api-base";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { plannerFetch } from "../../api/client";
import { strings } from "../../consts/strings";
import { pendingCalendarCreates, pendingCalendarEntryStorageKey, tryQueuePendingCalendarCreate } from "../../observatory/data/calendarPending";
import { WorkspaceAccess, WorkspaceAccount } from "./WorkspaceAccess";
import { useWorkspaceSession } from "./workspaceSession";

const watchLive = vi.hoisted(() => vi.fn());
vi.mock("@vrooli/api-base", async (importOriginal) => ({
  ...await importOriginal<typeof import("@vrooli/api-base")>(),
  watchLiveChanges: watchLive,
}));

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
    return <>
      <h2>Workspace {session?.workspace}</h2>
      <p data-testid="private-route">Private route content</p>
      <div role="dialog" aria-label="Private overlay">Private overlay</div>
      <WorkspaceAccount />
    </>;
  }
  renderWithShell(<WorkspaceAccess><PrivateContent /></WorkspaceAccess>);
}

function captureLiveWatch() {
  const options: WatchLiveChangesOptions[] = [];
  watchLive.mockImplementation((next: WatchLiveChangesOptions) => {
    options.push(next);
    return vi.fn();
  });
  return options;
}

describe("private browser workspace", () => {
  let fetchSpy: ReturnType<typeof vi.fn<typeof fetch>>;
  beforeEach(() => {
    watchLive.mockReset();
    watchLive.mockImplementation(() => vi.fn());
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

  it("starts live updates in the active workspace and replaces them when the workspace changes", async () => {
    const stops: ReturnType<typeof vi.fn>[] = [];
    watchLive.mockImplementation(() => { const stop = vi.fn(); stops.push(stop); return stop; });
    fetchSpy.mockResolvedValueOnce(json({ session: alpha }))
      .mockResolvedValueOnce(json({ code: "unauthenticated" }, 401))
      .mockResolvedValueOnce(json({ session: bravo }));
    openWorkspace();
    await screen.findByRole("heading", { name: "Workspace alpha" });
    expect(watchLive).toHaveBeenCalledTimes(1);
    await act(async () => {
      await plannerFetch("/api/v1/work/alpha/complete", { method: "POST" });
    });
    expect(await screen.findByRole("heading", { name: "Workspace bravo" })).toBeInTheDocument();
    expect(watchLive).toHaveBeenCalledTimes(2);
    expect(stops[0]).toHaveBeenCalledTimes(1);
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

  it("hides private routes, overlays and caches after live denial and re-verifies only on user retry", async () => {
    const live = captureLiveWatch();
    fetchSpy.mockResolvedValueOnce(json({ session: alpha }))
      .mockResolvedValueOnce(json({ session: bravo }));
    let activeClient: QueryClient | undefined;
    openWorkspace((client) => { activeClient = client; });
    await screen.findByRole("heading", { name: "Workspace alpha" });
    if (!activeClient) throw new Error("Workspace did not mount a query client");
    const original = activeClient;
    original.setQueryData(["today"], "private alpha data");
    original.getMutationCache().build(original, { mutationKey: ["alpha command"] });
    window.localStorage.setItem("unrelated-device-value", "keep");

    act(() => live[0]?.onState?.("denied"));
    expect(await screen.findByText(labels.liveDenied)).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Workspace alpha" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("private-route")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Private overlay" })).not.toBeInTheDocument();
    expect(original.getQueryCache().getAll()).toHaveLength(0);
    expect(original.getMutationCache().getAll()).toHaveLength(0);
    expect(window.localStorage.getItem("unrelated-device-value")).toBe("keep");
    await expect(plannerFetch("/api/v1/work")).rejects.toMatchObject({ status: 401 });
    expect(fetchSpy).toHaveBeenCalledTimes(1);

    await act(async () => {
      window.dispatchEvent(new Event("focus"));
      document.dispatchEvent(new Event("visibilitychange"));
      await Promise.resolve();
    });
    expect(fetchSpy).toHaveBeenCalledTimes(1);

    await userEvent.click(screen.getByRole("button", { name: labels.retryStatus }));
    expect(await screen.findByRole("heading", { name: "Workspace bravo" })).toBeInTheDocument();
    expect(fetchSpy).toHaveBeenCalledTimes(2);
    expect(fetchSpy.mock.calls[1]?.[0]).toMatchObject({ pathname: "/api/v1/access/status" });
    expect(activeClient).not.toBe(original);
    expect(live).toHaveLength(2);
  });

  it("keeps workspace-scoped pending drafts through denial and does not replay them in another workspace", async () => {
    const live = captureLiveWatch();
    const input = {
      title: "Private appointment", subject: "", notes: "Bring forms", event_kind: "personal" as const,
      availability: "busy" as const, timezone: "UTC", all_day: false, start_date: "", end_date_exclusive: "",
      start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
    };
    const queued = tryQueuePendingCalendarCreate(alpha.workspace, {
      key: "event:alpha-draft", input, createdAt: "2026-12-20T09:00:00.000Z",
    });
    expect(queued.status).toBe("pending");
    const storageKey = pendingCalendarEntryStorageKey(alpha.workspace, "event:alpha-draft");
    const stored = window.localStorage.getItem(storageKey);
    expect(stored).toContain("Private appointment");

    fetchSpy.mockResolvedValueOnce(json({ session: alpha }))
      .mockResolvedValueOnce(json({ session: bravo }));
    openWorkspace();
    await screen.findByRole("heading", { name: "Workspace alpha" });
    act(() => live[0]?.onState?.("denied"));
    await screen.findByText(labels.liveDenied);

    await userEvent.click(screen.getByRole("button", { name: labels.retryStatus }));
    expect(await screen.findByRole("heading", { name: "Workspace bravo" })).toBeInTheDocument();
    expect(window.localStorage.getItem(storageKey)).toBe(stored);
    expect(pendingCalendarCreates(alpha.workspace)).toHaveLength(1);
    expect(pendingCalendarCreates(bravo.workspace)).toEqual([]);
  });

  it("keeps a transient offline live state usable without clearing access", async () => {
    const live = captureLiveWatch();
    fetchSpy.mockResolvedValueOnce(json({ session: alpha }));
    let activeClient: QueryClient | undefined;
    openWorkspace((client) => { activeClient = client; });
    await screen.findByRole("heading", { name: "Workspace alpha" });
    if (!activeClient) throw new Error("Workspace did not mount a query client");
    const original = activeClient;
    original.setQueryData(["today"], "still here");

    act(() => live[0]?.onState?.("offline"));
    expect(screen.getByRole("heading", { name: "Workspace alpha" })).toBeInTheDocument();
    expect(screen.getByText(labels.liveOffline)).toBeInTheDocument();
    expect(original.getQueryData(["today"])).toBe("still here");
    expect(activeClient).toBe(original);
    expect(fetchSpy).toHaveBeenCalledTimes(1);

    fetchSpy.mockResolvedValueOnce(json({}));
    await plannerFetch("/api/v1/work");
    const [, request] = fetchSpy.mock.calls[1] ?? [];
    expect(new Headers(request?.headers).get("X-Personal-Planner-Workspace")).toBe("alpha");
  });

  it("leaves the workspace closed when the launcher supplies no verified identity", async () => {
    fetchSpy.mockResolvedValueOnce(json({ session: null }));
    openWorkspace();
    expect(await screen.findByText(labels.workspaceUnavailable)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Workspace alpha" })).not.toBeInTheDocument();
  });
});
