import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, useQuery } from "@tanstack/react-query";
import type { WatchLiveChangesOptions } from "@vrooli/api-base";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { renderWithProviders } from "../test-utils";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { queryKeys } from "../api/queryKeys";
import { AppShell } from "./AppShell";

const watch = vi.hoisted(() => vi.fn());
const ensureWorkspace = vi.hoisted(() => vi.fn());
vi.mock("@vrooli/api-base", async (importOriginal) => ({
  ...await importOriginal<typeof import("@vrooli/api-base")>(),
  watchLiveChanges: watch,
}));
vi.mock("../api/workspace", () => ({ ensureWorkspace }));
vi.mock("./useShellSummary", () => ({ useShellSummary: () => ({ demoActive: false, groceryCount: 0, fasting: null }) }));

const protectedQuery = vi.fn(async () => "private pantry value");
const draftKey = "nooch.actual-drafts.v1:w1:stock:keep";
const draftRaw = JSON.stringify({
  id: "keep", kind: "stock", workspaceId: "w1", itemId: "rice", lotId: "lot-1",
  amount: "20", unit: "g", amountMode: "exact", storage: "pantry", expression: "",
  bestBeforeDate: "", useSoon: false, baseEventId: "", matchingEventIds: [],
});

function PrivateKitchen() {
  const { data } = useQuery({ queryKey: ["protected"], queryFn: protectedQuery, staleTime: Infinity });
  return <section>
    <span data-testid="protected-value">{data}</span>
    <input aria-label="Private note" />
  </section>;
}

function optionsAt(index: number): WatchLiveChangesOptions {
  const call = watch.mock.calls[index];
  if (!call) throw new Error(`Missing watch call ${index}`);
  return call[0] as WatchLiveChangesOptions;
}

function makeClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity, staleTime: 0 }, mutations: { retry: false } },
  });
}

function renderKitchen(client: QueryClient) {
  return renderWithProviders(
    <MemoryRouter>
      <Routes>
        <Route path="/" element={<AppShell />}>
          <Route index element={<PrivateKitchen />} />
        </Route>
      </Routes>
    </MemoryRouter>,
    { withoutRouter: true, queryClient: client },
  );
}

const retryButton = () => screen.getByRole("button", { name: i18n.t(strings.errorBoundary.retry) });

beforeEach(async () => {
  window.localStorage.clear();
  await setLocale("en");
  watch.mockReset();
  watch.mockImplementation(() => vi.fn());
  ensureWorkspace.mockReset();
  protectedQuery.mockClear();
});

afterEach(() => cleanup());

describe("access loss envelope", () => {
  it("replaces private content and dialogs on live denial, clears reads, keeps drafts, and recovers only on a fresh same-workspace read", async () => {
    const user = userEvent.setup();
    const client = makeClient();
    const firstStop = vi.fn();
    const secondStop = vi.fn();
    watch.mockReturnValueOnce(firstStop).mockReturnValueOnce(secondStop);
    ensureWorkspace.mockResolvedValue({ id: "w1" });
    window.localStorage.setItem(draftKey, draftRaw);
    const view = renderKitchen(client);

    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(1));
    const first = optionsAt(0);
    expect(document.querySelector("dialog.shell-dialog")).toBeInTheDocument();

    act(() => { first.onState?.("denied"); });

    expect(screen.getByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.livePermissionLost));
    expect(screen.queryByTestId("protected-value")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Private note")).not.toBeInTheDocument();
    expect(document.querySelector("dialog.shell-dialog")).toBeNull();
    await waitFor(() => expect(client.getQueryData(["protected"])).toBeUndefined());
    expect(window.localStorage.getItem(draftKey)).toBe(draftRaw);
    expect(ensureWorkspace).toHaveBeenCalledTimes(1);

    ensureWorkspace.mockRejectedValueOnce(new ConnectError("still denied", Code.PermissionDenied));
    await user.click(retryButton());
    await waitFor(() => expect(ensureWorkspace).toHaveBeenLastCalledWith({ fresh: true }));
    await waitFor(() => expect(retryButton()).toBeEnabled());
    expect(screen.getByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.livePermissionLost));
    expect(screen.queryByTestId("protected-value")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Private note")).not.toBeInTheDocument();
    expect(client.getQueryData(["protected"])).toBeUndefined();
    expect(protectedQuery).toHaveBeenCalledTimes(1);

    ensureWorkspace.mockResolvedValueOnce({ id: "w2" });
    await user.click(retryButton());
    await waitFor(() => expect(ensureWorkspace).toHaveBeenCalledTimes(3));
    await waitFor(() => expect(retryButton()).toBeEnabled());
    expect(screen.queryByTestId("protected-value")).not.toBeInTheDocument();
    expect(watch).toHaveBeenCalledTimes(1);
    expect(client.getQueryData(["protected"])).toBeUndefined();

    ensureWorkspace.mockResolvedValueOnce({ id: "w1" });
    await user.click(retryButton());
    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(2));
    expect(ensureWorkspace).toHaveBeenLastCalledWith({ fresh: true });
    expect(protectedQuery).toHaveBeenCalledTimes(2);
    expect(firstStop).toHaveBeenCalled();
    view.unmount();
  });

  it("treats an explicit startup workspace denial as terminal until retry", async () => {
    const user = userEvent.setup();
    const client = makeClient();
    client.setQueryData(["protected"], "cached private pantry");
    ensureWorkspace.mockRejectedValueOnce(new ConnectError("sign in", Code.Unauthenticated));
    renderKitchen(client);

    expect(await screen.findByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.livePermissionLost));
    expect(screen.queryByTestId("protected-value")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Private note")).not.toBeInTheDocument();
    await waitFor(() => expect(client.getQueryData(["protected"])).toBeUndefined());
    expect(watch).not.toHaveBeenCalled();

    ensureWorkspace.mockRejectedValueOnce(new ConnectError("still denied", Code.PermissionDenied));
    await user.click(retryButton());
    await waitFor(() => expect(ensureWorkspace).toHaveBeenLastCalledWith({ fresh: true }));
    await waitFor(() => expect(retryButton()).toBeEnabled());
    expect(screen.queryByTestId("protected-value")).not.toBeInTheDocument();
    expect(client.getQueryData(["protected"])).toBeUndefined();
    expect(protectedQuery).not.toHaveBeenCalled();

    ensureWorkspace.mockResolvedValueOnce({ id: "w1" });
    await user.click(retryButton());
    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    expect(protectedQuery).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(1));
  });

  it("ignores a stale watch's denial after the workspace switches", async () => {
    const client = makeClient();
    ensureWorkspace.mockResolvedValue({ id: "w1" });
    const view = renderKitchen(client);

    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(1));
    const stale = optionsAt(0);
    act(() => { client.setQueryData(queryKeys.workspace, "w2"); });
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(2));

    act(() => { stale.onState?.("denied"); });
    expect(screen.getByTestId("protected-value")).toHaveTextContent("private pantry value");
    expect(screen.queryByTestId("live-update-notice")).not.toBeInTheDocument();
    expect(client.getQueryData(["protected"])).toBe("private pantry value");
    view.unmount();
  });

  it("keeps offline mode distinct and leaves cached content, edits, and drafts available", async () => {
    const user = userEvent.setup();
    const client = makeClient();
    ensureWorkspace.mockResolvedValue({ id: "w1" });
    window.localStorage.setItem(draftKey, draftRaw);
    const view = renderKitchen(client);

    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(1));
    act(() => { optionsAt(0).onState?.("offline"); });

    expect(screen.getByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.liveDisconnected));
    expect(screen.getByTestId("protected-value")).toHaveTextContent("private pantry value");
    const note = screen.getByLabelText("Private note");
    await user.type(note, "unfinished edit");
    expect(note).toHaveValue("unfinished edit");
    expect(client.getQueryData(["protected"])).toBe("private pantry value");
    expect(window.localStorage.getItem(draftKey)).toBe(draftRaw);
    view.unmount();
  });

  it("does not treat a failed startup workspace network read as access denial", async () => {
    const client = makeClient();
    client.setQueryData(["protected"], "private pantry value");
    ensureWorkspace.mockRejectedValueOnce(new TypeError("network down"));
    renderKitchen(client);

    expect(await screen.findByTestId("protected-value")).toHaveTextContent("private pantry value");
    expect(screen.getByLabelText("Private note")).toBeInTheDocument();
    expect(screen.queryByText(i18n.t(strings.layout.livePermissionLost))).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: i18n.t(strings.errorBoundary.retry) })).not.toBeInTheDocument();
    expect(client.getQueryData(["protected"])).toBe("private pantry value");
  });
});
