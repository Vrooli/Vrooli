import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { ViewerProjectionSchema } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { viewShare, viewShareLive, type SharedView } from "../../api/sharing";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithShell } from "../../observatory/testing/rig";
import { SharedViewerPage } from "./SharedViewerPage";

vi.mock("../../api/sharing", () => ({ viewShare: vi.fn(), viewShareLive: vi.fn() }));

const copy = strings.pages.sharing;
const publicCriteria = "Acceptance checklist complete";
const publicReason = "Available time changed";
const publicNote = "Please bring the checklist";
const promisedDate = "2030-05-12";
const forecastDate = "2030-05-10";
const ownerCode = "a".repeat(64);
const grantId = "74a58f28-c1ff-46f1-9536-c251467f70b3";
const route = `/shared#${ownerCode}.${grantId}`;
const liveMock = vi.mocked(viewShareLive);
const legacyMock = vi.mocked(viewShare);
const projection = create(ViewerProjectionSchema, {
  commitments: [{
    result: "Deliver the prototype",
    promisedBoundary: { value: promisedDate, timezone: "UTC" },
    forecastDate,
  }],
});
const updated = create(ViewerProjectionSchema, {
  commitments: [{ result: "Deliver the prototype v2" }],
});
const empty = create(ViewerProjectionSchema);

type Deferred<T> = { promise: Promise<T>; resolve: (value: T) => void; reject: (error: unknown) => void };

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const held = <T,>() => new Promise<T>(() => {});

function live(value = projection, cursor = "c1"): SharedView {
  return { projection: value, cursor };
}

beforeEach(async () => {
  vi.resetAllMocks();
  await setLocale("en");
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("SharedViewerPage", () => {
  it("renders only the recipient's projection without owner navigation or sign-in", async () => {
    liveMock.mockResolvedValueOnce(live()).mockImplementation(() => held());
    renderWithShell(<SharedViewerPage />, {}, [route]);

    const record = within(await screen.findByRole("article"));
    expect(record.getByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    expect(record.getAllByRole("term").map((field) => field.textContent)).toEqual([i18n.t(copy.promisedBoundary), i18n.t(copy.forecast)]);
    expect(record.getAllByRole("definition").map((field) => field.textContent)).toEqual([`${promisedDate} · UTC`, forecastDate]);
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(viewShareLive).toHaveBeenCalledWith(ownerCode, grantId, null, expect.any(AbortSignal));
  });

  it("shows explicitly granted fields and distinguishes unknown values from omitted fields", async () => {
    liveMock.mockResolvedValueOnce(live(create(ViewerProjectionSchema, {
      commitments: [
        {
          status: "active",
          updatedAtUnixSeconds: 1900000000n,
          forecastDate: "",
          completionCriteria: publicCriteria,
          reason: publicReason,
          note: publicNote,
          history: { revisions: [{ promisedBoundary: { value: "2030-04-10", timezone: "UTC" }, recordedAtUnixSeconds: 1900000001n }] },
        },
        { result: "Second commitment", history: {} },
      ],
    }))).mockImplementation(() => held());
    renderWithShell(<SharedViewerPage />, {}, [route]);

    const [firstArticle] = await screen.findAllByRole("article");
    if (!firstArticle) throw new Error("Expected the first shared commitment");
    const first = within(firstArticle);
    expect(first.getByRole("heading", { name: i18n.t(copy.commitment) })).toBeVisible();
    expect(first.getByText(i18n.t(copy.active), { exact: true })).toBeVisible();
    expect(first.getByText(i18n.t(copy.updatedAt))).toBeVisible();
    expect(first.getByText(i18n.t(copy.forecastUnavailable))).toBeVisible();
    expect(first.getByText(publicCriteria)).toBeVisible();
    expect(first.getByText(publicReason)).toBeVisible();
    expect(first.getByText(publicNote)).toBeVisible();
    expect(first.getByRole("listitem")).toHaveTextContent("2030-04-10");
    expect(first.queryByText(i18n.t(copy.promisedBoundary))).not.toBeInTheDocument();
    const secondArticle = screen.getByRole("heading", { name: "Second commitment" }).closest("article");
    if (!secondArticle) throw new Error("Expected the second shared commitment");
    const second = within(secondArticle);
    expect(second.getByText(i18n.t(copy.noHistory))).toBeVisible();
    expect(second.queryByText(i18n.t(copy.forecast))).not.toBeInTheDocument();
  });

  it.each(["/shared", `/shared#${ownerCode}`, `${route}.extra`])("rejects an incomplete or malformed share locator at %s", (invalidRoute) => {
    renderWithShell(<SharedViewerPage />, {}, [invalidRoute]);

    expect(screen.getByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(viewShareLive).not.toHaveBeenCalled();
  });

  it("holds one initial watch without polling, then applies a visible update from the same response", async () => {
    const first = deferred<SharedView>();
    const second = deferred<SharedView>();
    const third = deferred<SharedView>();
    liveMock
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
      .mockImplementationOnce(() => third.promise);
    renderWithShell(<SharedViewerPage />, {}, [route]);

    expect(screen.getByRole("status")).toHaveTextContent("Checking access");
    expect(viewShareLive).toHaveBeenCalledTimes(1);
    expect(liveMock.mock.calls[0]?.[2]).toBeNull();
    await act(async () => { await Promise.resolve(); });
    expect(viewShareLive).toHaveBeenCalledTimes(1);

    await act(async () => { first.resolve(live()); });
    expect(await screen.findByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    await waitFor(() => expect(viewShareLive).toHaveBeenCalledTimes(2));
    expect(liveMock.mock.calls[1]?.[2]).toBe("c1");

    await act(async () => { second.resolve(live(updated, "c2")); });
    expect(await screen.findByRole("heading", { name: "Deliver the prototype v2" })).toBeVisible();
    expect(viewShareLive).toHaveBeenCalledTimes(3);
    expect(liveMock.mock.calls[2]?.[2]).toBe("c2");
    expect(viewShare).not.toHaveBeenCalled();
  });

  it("aborts on hide, ignores the stale response, and resumes with a fresh projection on visible", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
    const second = deferred<SharedView>();
    liveMock
      .mockResolvedValueOnce(live())
      .mockImplementationOnce(() => second.promise)
      .mockResolvedValueOnce(live())
      .mockImplementation(() => held());
    renderWithShell(<SharedViewerPage />, {}, [route]);

    expect(await screen.findByRole("article")).toBeVisible();
    await waitFor(() => expect(viewShareLive).toHaveBeenCalledTimes(2));
    const pendingSignal = liveMock.mock.calls[1]?.[3] as AbortSignal;

    visibility.mockReturnValue("hidden");
    fireEvent(document, new Event("visibilitychange"));
    expect(screen.getByRole("status")).toHaveTextContent("Checking access");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(pendingSignal.aborted).toBe(true);

    await act(async () => { second.resolve(live(updated, "c2")); });
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(viewShareLive).toHaveBeenCalledTimes(2);

    fireEvent(window, new Event("focus"));
    expect(viewShareLive).toHaveBeenCalledTimes(2);

    visibility.mockReturnValue("visible");
    fireEvent(document, new Event("visibilitychange"));
    expect(await screen.findByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    expect(viewShareLive).toHaveBeenCalledTimes(4);
    expect(liveMock.mock.calls[2]?.[2]).toBeNull();
  });

  it("clears the projection on a revoked grant and stops watching", async () => {
    const second = deferred<SharedView>();
    liveMock
      .mockResolvedValueOnce(live())
      .mockImplementationOnce(() => second.promise);
    renderWithShell(<SharedViewerPage />, {}, [route]);
    expect(await screen.findByRole("article")).toBeVisible();
    await waitFor(() => expect(viewShareLive).toHaveBeenCalledTimes(2));

    await act(async () => { second.reject(new ConnectError("gone", Code.NotFound)); });
    expect(await screen.findByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: i18n.t(copy.retry) })).not.toBeInTheDocument();

    fireEvent(window, new Event("focus"));
    expect(viewShareLive).toHaveBeenCalledTimes(2);
  });

  it("clears private content on network failure, denial, and manual retry", async () => {
    const user = userEvent.setup();
    const second = deferred<SharedView>();
    const third = deferred<SharedView>();
    liveMock
      .mockResolvedValueOnce(live())
      .mockImplementationOnce(() => second.promise)
      .mockImplementationOnce(() => third.promise);
    renderWithShell(<SharedViewerPage />, {}, [route]);
    expect(await screen.findByRole("article")).toBeVisible();
    await waitFor(() => expect(viewShareLive).toHaveBeenCalledTimes(2));

    await act(async () => { second.reject(new ConnectError("offline", Code.Unavailable)); });
    expect(await screen.findByRole("alert")).toHaveTextContent("Shared commitments couldn’t be loaded");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: i18n.t(copy.retry) }));
    await waitFor(() => expect(viewShareLive).toHaveBeenCalledTimes(3));
    expect(liveMock.mock.calls[2]?.[2]).toBeNull();
    await act(async () => { third.reject(new ConnectError("denied", Code.PermissionDenied)); });
    expect(await screen.findByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("uses a slow no-cursor fallback for older controllers without a busy loop", async () => {
    vi.useFakeTimers();
    liveMock.mockResolvedValueOnce({ projection });
    legacyMock.mockResolvedValue(projection);
    renderWithShell(<SharedViewerPage />, {}, [route]);

    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(screen.getByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    expect(viewShareLive).toHaveBeenCalledTimes(1);
    expect(viewShare).not.toHaveBeenCalled();

    await act(async () => { await vi.advanceTimersByTimeAsync(15_000); });
    expect(viewShareLive).toHaveBeenCalledTimes(1);
    expect(viewShare).toHaveBeenCalledTimes(1);
  });

  it("ignores an old server response after hiding and restoring the tab", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
    const stale = deferred<typeof projection>();
    liveMock.mockResolvedValueOnce({ projection }).mockResolvedValueOnce(live(updated)).mockImplementation(() => held());
    legacyMock.mockReturnValueOnce(stale.promise);
    renderWithShell(<SharedViewerPage />, {}, [route]);
    expect(await screen.findByRole("article")).toBeVisible();
    fireEvent(window, new Event("focus"));
    expect(legacyMock).toHaveBeenCalledOnce();

    visibility.mockReturnValue("hidden");
    fireEvent(document, new Event("visibilitychange"));
    expect(legacyMock.mock.calls[0]![2]?.aborted).toBe(true);
    visibility.mockReturnValue("visible");
    fireEvent(document, new Event("visibilitychange"));
    expect(await screen.findByRole("heading", { name: "Deliver the prototype v2" })).toBeVisible();
    await act(async () => stale.resolve(projection));
    expect(screen.getByRole("heading", { name: "Deliver the prototype v2" })).toBeVisible();
  });

  it("treats an empty projection as unavailable", async () => {
    liveMock.mockResolvedValueOnce(live(empty));
    renderWithShell(<SharedViewerPage />, {}, [route]);

    expect(await screen.findByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });
});
