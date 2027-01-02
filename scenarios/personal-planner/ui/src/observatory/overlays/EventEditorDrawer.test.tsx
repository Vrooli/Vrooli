import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  CalendarEventSchema, CreateEventResponseSchema, GetEventCommandStatusResponseSchema, GetEventResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { bindWorkspace } from "../../api/client";
import { strings } from "../../consts/strings";
import { SessionContext } from "../../features/access/workspaceSession";
import { setLocale } from "../../i18n";
import { pendingCalendarCreates, pendingCalendarEntryStorageKey, pendingCalendarStorageKey, queuePendingCalendarCreate } from "../data/calendarPending";
import { PendingEventNotice } from "../pages/calendar/PendingEventNotice";
import { tx } from "../pages/calendar/calendarTestKit";
import { OverlayProvider } from "../state/overlays";
import { ToastProvider } from "../state/toast";
import { EventEditorDrawer } from "./EventEditorDrawer";

const rpc = vi.hoisted(() => ({
  getProfile: vi.fn(),
  getEventCommandStatus: vi.fn(),
  createEvent: vi.fn(),
  getEvent: vi.fn(),
  updateEvent: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => new Proxy(rpc, { get: (target, name: string) => (name in target ? target[name as keyof typeof rpc] : () => Promise.resolve({})) }),
}));
// The draft guard's live module has its own suite; this editor test isolates the editor workflow.
vi.mock("../data/liveChanges", () => ({ useDraftGuard: () => undefined }));

const copy = strings.observatory.calendar.eventEditor;
const DENTIST = "Dentist";
const ORIGINAL = "Original";
const DRAFT = "My draft";
const CHANGED = "Changed elsewhere";
let sequence = 0;
let workspace = "";

const timestamp = () => timestampFromDate(new Date("2026-12-01T00:00:00Z"));
const wireEvent = (over: MessageInitShape<typeof CalendarEventSchema> = {}) => create(CalendarEventSchema, {
  id: "e1", title: "Dentist", subject: "", notes: "Bring forms", eventKind: "personal", availability: "busy", timezone: "UTC",
  allDay: false, startDate: "", endDateExclusive: "", startAt: "2026-12-20T10:00:00.000Z", endAt: "2026-12-20T11:00:00.000Z",
  provider: "native", providerCalendarId: "", providerEventId: "", occurrenceId: "", revision: 1n, canceled: false,
  createdAt: timestamp(), updatedAt: timestamp(), ...over,
});

function renderInWorkspace(children: ReactNode, ws = workspace) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <SessionContext.Provider value={{ workspace: ws, local: true }}>
        <OverlayProvider><ToastProvider>{children}</ToastProvider></OverlayProvider>
      </SessionContext.Provider>
    </QueryClientProvider>,
  );
}

async function fillCreate(title = "Dentist", date = "2026-12-20", start = "10:00", notes = "Bring forms") {
  fireEvent.change(await screen.findByLabelText(tx(copy.title)), { target: { value: title } });
  fireEvent.change(screen.getByLabelText(tx(copy.date)), { target: { value: date } });
  fireEvent.change(screen.getByLabelText(tx(copy.starts)), { target: { value: start } });
  fireEvent.change(screen.getByLabelText(tx(copy.zone)), { target: { value: "UTC" } });
  fireEvent.change(screen.getByLabelText(tx(copy.notes)), { target: { value: notes } });
}

beforeEach(async () => {
  await setLocale("en");
  sequence += 1;
  workspace = `event-editor-workspace-${sequence}`;
  window.localStorage.clear();
  bindWorkspace(workspace);
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 50, revision: 2n } });
});
afterEach(() => {
  cleanup();
  bindWorkspace(null);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe("EventEditorDrawer offline safety", () => {
  it("reviews first and keeps an offline create under this workspace's exact key", async () => {
    vi.spyOn(window.navigator, "onLine", "get").mockReturnValue(false);
    rpc.createEvent.mockRejectedValue(new Error("offline create must not call the API"));
    renderInWorkspace(<EventEditorDrawer closing={false} onClose={vi.fn()} />);
    await fillCreate();
    fireEvent.click(screen.getByRole("button", { name: tx(copy.review) }));
    expect(screen.getByText(tx(copy.reviewHead))).toBeInTheDocument();
    expect(screen.getAllByText(DENTIST).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: tx(copy.save) }));

    expect(await screen.findByText(tx(copy.pending.kept))).toBeInTheDocument();
    const stored = pendingCalendarCreates(workspace);
    expect(stored).toHaveLength(1);
    expect(stored[0]?.key).toMatch(/^event:/);
    expect(stored[0]?.input).toMatchObject({ title: "Dentist", notes: "Bring forms", start_at: "2026-12-20T10:00:00.000Z" });
    expect(stored[0]?.key).toBeTruthy();
    expect(window.localStorage.getItem(pendingCalendarEntryStorageKey(workspace, stored[0]?.key ?? ""))).toContain(stored[0]?.key ?? "");
    expect(window.localStorage.getItem(pendingCalendarStorageKey(workspace))).toBeNull();
    expect(rpc.getEventCommandStatus).not.toHaveBeenCalled();
    expect(rpc.createEvent).not.toHaveBeenCalled();
  });

  it("reports a storage failure truthfully and keeps the editable draft when pending storage is denied", async () => {
    vi.spyOn(window.navigator, "onLine", "get").mockReturnValue(false);
    rpc.createEvent.mockRejectedValue(new Error("offline create must not call the API"));
    renderInWorkspace(<EventEditorDrawer closing={false} onClose={vi.fn()} />);
    await fillCreate("Dentist", "2026-12-20", "10:00", "Bring forms");
    fireEvent.click(screen.getByRole("button", { name: tx(copy.review) }));
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("full", "QuotaExceededError");
    });
    try {
      fireEvent.click(screen.getByRole("button", { name: tx(copy.save) }));
      expect(await screen.findByText(tx(copy.failure.storage))).toBeInTheDocument();
      expect(screen.queryByText(tx(copy.pending.kept))).not.toBeInTheDocument();
      expect(pendingCalendarCreates(workspace)).toEqual([]);
      expect(rpc.createEvent).not.toHaveBeenCalled();
      fireEvent.click(screen.getByRole("button", { name: tx(copy.back) }));
      expect(screen.getByLabelText(tx(copy.title))).toHaveValue("Dentist");
      expect(screen.getByLabelText(tx(copy.notes))).toHaveValue("Bring forms");
    } finally {
      setItem.mockRestore();
    }
  });

  it("reports a storage failure truthfully when the localStorage getter is denied", async () => {
    vi.spyOn(window.navigator, "onLine", "get").mockReturnValue(false);
    rpc.createEvent.mockRejectedValue(new Error("offline create must not call the API"));
    const own = Object.getOwnPropertyDescriptor(window, "localStorage");
    Object.defineProperty(window, "localStorage", {
      configurable: true,
      get() {
        throw new DOMException("The operation is insecure.", "SecurityError");
      },
    });
    try {
      renderInWorkspace(<EventEditorDrawer closing={false} onClose={vi.fn()} />);
      await fillCreate();
      fireEvent.click(screen.getByRole("button", { name: tx(copy.review) }));
      fireEvent.click(screen.getByRole("button", { name: tx(copy.save) }));
      expect(await screen.findByText(tx(copy.failure.storage))).toBeInTheDocument();
      expect(screen.queryByText(tx(copy.pending.kept))).not.toBeInTheDocument();
      expect(pendingCalendarCreates(workspace)).toEqual([]);
      expect(rpc.createEvent).not.toHaveBeenCalled();
    } finally {
      if (own) Object.defineProperty(window, "localStorage", own);
      else delete (window as unknown as Record<string, unknown>).localStorage;
    }
  });

  it("shows a storage failure and keeps the pending item when explicit discard is denied", async () => {
    queuePendingCalendarCreate(workspace, {
      key: "event:discard-denied", createdAt: "2026-12-20T09:00:00.000Z",
      input: {
        title: "Dentist", subject: "", notes: "", event_kind: "personal", availability: "busy", timezone: "UTC",
        all_day: false, start_date: "", end_date_exclusive: "", start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
      },
    });
    renderInWorkspace(<EventEditorDrawer closing={false} onClose={vi.fn()} />);
    const discard = await screen.findByRole("button", { name: tx(copy.pending.discardName, { title: "Dentist" }) });
    const removeItem = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });
    try {
      fireEvent.click(discard);
      expect(await screen.findByText(tx(copy.pending.failed.storage))).toBeInTheDocument();
      expect(pendingCalendarCreates(workspace)).toHaveLength(1);
      expect(screen.getByRole("button", { name: tx(copy.pending.discardName, { title: "Dentist" }) })).toBeInTheDocument();
    } finally {
      removeItem.mockRestore();
    }
  });

  it("rechecks the exact key after an uncertain create and never sends a duplicate", async () => {
    rpc.createEvent.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    rpc.getEventCommandStatus.mockResolvedValueOnce(create(GetEventCommandStatusResponseSchema, { event: wireEvent() }));
    renderInWorkspace(<EventEditorDrawer closing={false} onClose={vi.fn()} />);
    await fillCreate();
    fireEvent.click(screen.getByRole("button", { name: tx(copy.review) }));
    fireEvent.click(screen.getByRole("button", { name: tx(copy.save) }));

    expect(await screen.findByText(tx(copy.pending.kept))).toBeInTheDocument();
    const queued = pendingCalendarCreates(workspace)[0];
    expect(queued).toBeTruthy();
    expect(rpc.createEvent).toHaveBeenCalledTimes(1);
    expect(rpc.createEvent.mock.calls[0]?.[0]).toMatchObject({
      idempotencyKey: queued?.key,
      event: {
        title: "Dentist", subject: "", notes: "Bring forms", location: "", eventKind: "personal", availability: "busy",
        timezone: "UTC", allDay: false, startDate: "", endDateExclusive: "",
        startAt: "2026-12-20T10:00:00.000Z", endAt: "2026-12-20T11:00:00.000Z",
      },
    });
    fireEvent.click(screen.getByRole("button", { name: tx(copy.pending.checkNow) }));

    await waitFor(() => expect(pendingCalendarCreates(workspace)).toEqual([]));
    expect(rpc.createEvent).toHaveBeenCalledTimes(1);
    expect(rpc.getEventCommandStatus).toHaveBeenCalledWith({ idempotencyKey: queued?.key });
    expect(window.localStorage.getItem(pendingCalendarEntryStorageKey(workspace, queued?.key ?? ""))).toBeNull();
    expect(window.localStorage.getItem(pendingCalendarStorageKey(workspace))).toBeNull();
  });

  it("shows permission loss and keeps the pending reviewed draft", async () => {
    queuePendingCalendarCreate(workspace, {
      key: "event:permission", createdAt: "2026-12-20T09:00:00.000Z",
      input: {
        title: "Dentist", subject: "", notes: "", event_kind: "personal", availability: "busy", timezone: "UTC",
        all_day: false, start_date: "", end_date_exclusive: "", start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
      },
    });
    rpc.getEventCommandStatus.mockRejectedValue(new ConnectError("no", Code.Unauthenticated));
    renderInWorkspace(<PendingEventNotice />);
    fireEvent.click(await screen.findByRole("button", { name: tx(copy.pending.checkNow) }));
    expect(await screen.findByText(tx(copy.pending.failed.access))).toBeInTheDocument();
    expect(pendingCalendarCreates(workspace)).toHaveLength(1);
    expect(rpc.createEvent).not.toHaveBeenCalled();
  });

  it("checks the exact key when the browser comes back online before writing", async () => {
    queuePendingCalendarCreate(workspace, {
      key: "event:reconnect", createdAt: "2026-12-20T09:00:00.000Z",
      input: {
        title: "Dentist", subject: "", notes: "", event_kind: "personal", availability: "busy", timezone: "UTC",
        all_day: false, start_date: "", end_date_exclusive: "", start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
      },
    });
    const online = vi.spyOn(window.navigator, "onLine", "get").mockReturnValue(false);
    rpc.getEventCommandStatus.mockRejectedValueOnce(new ConnectError("no event", Code.NotFound));
    rpc.createEvent.mockResolvedValueOnce(create(CreateEventResponseSchema, { event: wireEvent({ title: "Dentist" }) }));
    renderInWorkspace(<PendingEventNotice />);
    online.mockReturnValue(true);
    act(() => { window.dispatchEvent(new Event("online")); });

    await waitFor(() => expect(pendingCalendarCreates(workspace)).toEqual([]));
    expect(rpc.getEventCommandStatus).toHaveBeenCalledWith({ idempotencyKey: "event:reconnect" });
    expect(rpc.createEvent).toHaveBeenCalledTimes(1);
    expect(rpc.createEvent.mock.calls[0]?.[0]).toMatchObject({
      idempotencyKey: "event:reconnect",
      event: { title: "Dentist", notes: "", eventKind: "personal", startAt: "2026-12-20T10:00:00.000Z", endAt: "2026-12-20T11:00:00.000Z" },
    });
    expect(rpc.getEventCommandStatus.mock.invocationCallOrder[0]!).toBeLessThan(rpc.createEvent.mock.invocationCallOrder[0]!);
  });
});

describe("EventEditorDrawer versioned edits", () => {
  it("sends the reviewed revision, surfaces a stale conflict and reloads instead of overwriting", async () => {
    let latest = false;
    rpc.getEvent.mockImplementation(() => Promise.resolve(create(GetEventResponseSchema, {
      event: latest ? wireEvent({ title: CHANGED, revision: 3n }) : wireEvent({ title: ORIGINAL, revision: 2n }),
    })));
    rpc.updateEvent.mockImplementation(() => {
      latest = true;
      return Promise.reject(new ConnectError("changed", Code.Aborted));
    });
    renderInWorkspace(<EventEditorDrawer id="e1" closing={false} onClose={vi.fn()} />);
    const title = await screen.findByLabelText(tx(copy.title));
    expect(title).toHaveValue(ORIGINAL);
    fireEvent.change(title, { target: { value: DRAFT } });
    fireEvent.click(screen.getByRole("button", { name: tx(copy.review) }));
    fireEvent.click(screen.getByRole("button", { name: tx(copy.saveChanges) }));

    expect(await screen.findByText(tx(copy.failure.conflict))).toBeInTheDocument();
    expect(screen.getByText(DRAFT)).toBeInTheDocument();
    expect(rpc.updateEvent).toHaveBeenCalledTimes(1);
    expect(rpc.updateEvent.mock.calls[0]?.[0]).toMatchObject({
      expectedRevision: 2n,
      event: { id: "e1", title: DRAFT, eventKind: "personal" },
    });
    expect(pendingCalendarCreates(workspace)).toEqual([]);

    fireEvent.click(screen.getByRole("button", { name: tx(copy.reload) }));
    await waitFor(() => expect(screen.getByLabelText(tx(copy.title))).toHaveValue(CHANGED));
    expect(rpc.updateEvent).toHaveBeenCalledTimes(1);
  });
});
