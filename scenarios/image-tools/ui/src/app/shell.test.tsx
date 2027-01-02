import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import en from "../i18n/locales/en.json";
import { page } from "../test-utils/house";
import { useNotifications } from "./notifications";
import { readAccess } from "./access";
import { explainError } from "./problems";
import QuickActions from "./QuickActions";
import ActivitySignal from "./ActivitySignal";
import { JobState, jobsClient } from "../api/jobs";
import { activityKey } from "../house/jobs";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

it("never waits forever for access or turns cancellation into a retry", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("fetch", (_: string, options: RequestInit) => new Promise((_resolve, reject) => {
    options.signal?.addEventListener("abort", () => reject(options.signal?.reason instanceof Error ? options.signal.reason : new DOMException("Canceled", "AbortError")));
  }));
  const controller = new AbortController();
  const stopped = readAccess(controller.signal).catch(explainError);
  controller.abort();
  expect(await stopped).toMatchObject({ kind: "canceled" });
  const timeout = readAccess(new AbortController().signal).catch(explainError);
  await vi.advanceTimersByTimeAsync(12001);
  expect(await timeout).toMatchObject({ kind: "timeout" });
});

it("keeps a setup or usage remedy distinct from an ordinary version conflict", () => {
  for (const [code, kind] of [["model_missing", "missing"], ["spend_limit", "limit"]] as const) {
    const error = new ConnectError("Unavailable", Code.FailedPrecondition);
    error.metadata.set("Image-Tools-Error", code);
    expect(explainError(error)).toMatchObject({ kind, retryable: false });
  }
});

it("allows an import directly from the keyboard, then handles an empty search", async () => {
  vi.stubGlobal("fetch", () => Promise.resolve(Response.json({ enabled: false, batch: true })));
  HTMLElement.prototype.scrollIntoView = vi.fn();
  const close = vi.fn();
  const { user, workspace } = page(<QuickActions close={close} />);
  const search = screen.getByRole("combobox");
  expect(search).toHaveFocus();
  await user.type(search, "nowhere998");
  expect(screen.getByRole("status")).toHaveTextContent("No matches");
  await user.keyboard("{Enter}");
  expect(close).not.toHaveBeenCalled();
  await user.clear(search);
  await user.keyboard("{ArrowUp}{ArrowDown}{Enter}");
  expect(workspace.bringIn).toHaveBeenCalledOnce();
  expect(close).toHaveBeenCalledOnce();
});

it("a status cannot erase Undo and a failed Undo remains actionable", async () => {
  const undo = vi.fn().mockRejectedValue(new Error("Cannot restore this item."));
  function Example() {
    const { notify, notification } = useNotifications();
    return <><button onClick={() => { notify("Removed", undo); notify("Saved"); }}>Change</button>{notification}</>;
  }
  const { click } = page(<Example />);
  vi.useFakeTimers();
  fireEvent.click(screen.getByRole("button", { name: "Change" }));
  expect(screen.getByText(/^Saved$/)).toBeVisible();
  const button = screen.getByRole("button", { name: "Undo" });
  fireEvent.pointerEnter(button);
  await act(() => vi.advanceTimersByTimeAsync(12000));
  expect(screen.getByText(en.ui.removed)).toBeVisible();
  expect(screen.queryByText(/^Saved$/)).toBeNull();
  vi.useRealTimers();
  await click(/Undo/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Cannot restore this item.");
  await click(/Dismiss/);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(undo).toHaveBeenCalledOnce();
});

it("links to live work and its result, without announcing the old history", async () => {
  const request = vi.spyOn(jobsClient, "listJobs").mockImplementation(() => new Promise(() => {}));
  const { queryClient } = page(<ActivitySignal />);
  const publish = (state: JobState) => {
    queryClient.setQueryData(activityKey, { pageParams: [""], pages: [{ jobs: [
      { id: "1:2", state, operation: "model_install", progress: 56 },
    ] }] });
  };
  await waitFor(() => expect(request).toHaveBeenCalled());
  publish(JobState.SUCCEEDED);
  expect(screen.queryByRole("link")).toBeNull();
  queryClient.setQueryDefaults(["models"], { gcTime: Infinity });
  queryClient.setQueryData(["models"], []);
  publish(JobState.RUNNING);
  const link = await screen.findByRole("link");
  expect(link).toHaveTextContent("56%");
  expect(link).toHaveAttribute("href", "/activity?job=1%3A2");
  publish(JobState.SUCCEEDED);
  await screen.findByText(en.ui.done);
  expect(queryClient.getQueryState(["models"])?.isInvalidated).toBe(true);
});
