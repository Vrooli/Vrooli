import { StrictMode, createElement, type ReactNode } from "react";
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CalendarEventInput } from "../../api/calendar";
import {
  PendingCalendarCreateError, pendingCalendarCreates, pendingCalendarEntryStorageKey, pendingCalendarStorageKey,
  queuePendingCalendarCreate, removePendingCalendarCreate, tryQueuePendingCalendarCreate, usePendingCalendarCreates,
} from "./calendarPending";

const input: CalendarEventInput = {
  title: "Private appointment", subject: "", notes: "Bring forms", event_kind: "personal",
  availability: "busy", timezone: "UTC", all_day: false, start_date: "", end_date_exclusive: "",
  start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
};
const entry = (key: string, title = "Private appointment", createdAt = "2026-12-20T09:00:00.000Z") => ({
  key, input: { ...input, title }, createdAt,
});
const keyFor = (workspace: string, key: string) => pendingCalendarEntryStorageKey(workspace, key);
const rawEntry = (workspace: string, key: string, title = "Private appointment", createdAt = "2026-12-20T09:00:00.000Z") =>
  JSON.stringify({ ...entry(key, title, createdAt), workspace });
const writeOtherTab = (workspace: string, key: string, title?: string, createdAt?: string) => {
  const storageKey = keyFor(workspace, key);
  window.localStorage.setItem(storageKey, rawEntry(workspace, key, title, createdAt));
  return storageKey;
};
const denyLocalStorage = (): (() => void) => {
  const own = Object.getOwnPropertyDescriptor(window, "localStorage");
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    get() {
      throw new DOMException("The operation is insecure.", "SecurityError");
    },
  });
  return () => {
    if (own) Object.defineProperty(window, "localStorage", own);
    else delete (window as unknown as Record<string, unknown>).localStorage;
  };
};

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe("pending manual calendar creates", () => {
  it("stores one immutable entry per event under the workspace v2 namespace and isolates accounts", () => {
    const alpha = "calendar-workspace-alpha";
    const beta = "calendar-workspace-beta";
    queuePendingCalendarCreate(alpha, entry("event:alpha-1"));
    queuePendingCalendarCreate(beta, entry("event:beta-1"));

    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:alpha-1"]);
    expect(pendingCalendarCreates(beta).map((item) => item.key)).toEqual(["event:beta-1"]);
    expect(keyFor(alpha, "event:alpha-1")).toBe(`personal-planner:calendar-pending:v2:${encodeURIComponent(alpha)}:event:alpha-1`);
    expect(window.localStorage.getItem(keyFor(alpha, "event:alpha-1"))).toContain("event:alpha-1");
    expect(window.localStorage.getItem(keyFor(alpha, "event:alpha-1"))).not.toContain("event:beta-1");
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).toBeNull();
    expect(window.localStorage.length).toBe(2);

    removePendingCalendarCreate(alpha, "event:alpha-1");
    expect(pendingCalendarCreates(alpha)).toEqual([]);
    expect(window.localStorage.getItem(keyFor(alpha, "event:alpha-1"))).toBeNull();
    expect(pendingCalendarCreates(beta)).toHaveLength(1);
  });

  it("keeps concurrent tab writes and removals from dropping another tab's stale queue entries", () => {
    const alpha = "calendar-workspace-tabs";
    expect(pendingCalendarCreates(alpha)).toEqual([]);
    // Another tab writes behind this tab's back; this tab's earlier empty snapshot is stale.
    writeOtherTab(alpha, "event:tab-b", "From tab B", "2026-12-20T09:02:00.000Z");
    queuePendingCalendarCreate(alpha, entry("event:tab-a", "From tab A", "2026-12-20T09:01:00.000Z"));

    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:tab-a", "event:tab-b"]);
    expect(window.localStorage.getItem(keyFor(alpha, "event:tab-b"))).toContain("From tab B");
    expect(window.localStorage.getItem(keyFor(alpha, "event:tab-a"))).toContain("From tab A");

    writeOtherTab(alpha, "event:tab-c", "From tab C", "2026-12-20T09:03:00.000Z");
    removePendingCalendarCreate(alpha, "event:tab-a");
    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:tab-b", "event:tab-c"]);
  });

  it("refreshes useSyncExternalStore snapshots after another tab writes, removes, or clears storage", () => {
    const alpha = "calendar-workspace-live";
    const { result } = renderHook(() => usePendingCalendarCreates(alpha));
    expect(result.current).toEqual([]);

    const storageKey = writeOtherTab(alpha, "event:other-tab", "Other tab", "2026-12-20T09:01:00.000Z");
    act(() => { window.dispatchEvent(new StorageEvent("storage", { key: storageKey })); });
    expect(result.current.map((item) => item.input.title)).toEqual(["Other tab"]);

    window.localStorage.removeItem(storageKey);
    act(() => { window.dispatchEvent(new StorageEvent("storage", { key: storageKey })); });
    expect(result.current).toEqual([]);

    const again = writeOtherTab(alpha, "event:cleared", "Cleared", "2026-12-20T09:02:00.000Z");
    expect(again).toContain("event:cleared");
    window.localStorage.clear();
    act(() => { window.dispatchEvent(new StorageEvent("storage", { key: null })); });
    expect(result.current).toEqual([]);
  });

  it("migrates valid legacy v1 entries durably and retires v1 only after every record is confirmed", () => {
    const alpha = "calendar-workspace-migrate";
    const valid = [
      { ...entry("event:legacy-2", "Second", "2026-12-20T09:02:00.000Z"), workspace: alpha },
      { ...entry("event:legacy-1", "First", "2026-12-20T09:01:00.000Z"), workspace: alpha },
    ];
    window.localStorage.setItem(pendingCalendarStorageKey(alpha), JSON.stringify(valid));

    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:legacy-1", "event:legacy-2"]);
    expect(JSON.parse(window.localStorage.getItem(keyFor(alpha, "event:legacy-1")) ?? "null")).toMatchObject({
      key: "event:legacy-1", workspace: alpha, input: { title: "First" },
    });
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).toBeNull();
  });

  it("keeps readable legacy entries and leaves v1 untouched when blocked, malformed, or from another workspace", () => {
    const alpha = "calendar-workspace-blocked";
    const legacy = [{ ...entry("event:legacy-blocked", "Blocked"), workspace: alpha }];
    window.localStorage.setItem(pendingCalendarStorageKey(alpha), JSON.stringify(legacy));
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("quota", "QuotaExceededError");
    });

    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:legacy-blocked"]);
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).not.toBeNull();
    expect(window.localStorage.getItem(keyFor(alpha, "event:legacy-blocked"))).toBeNull();
    setItem.mockRestore();

    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:legacy-blocked"]);
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).toBeNull();
    expect(window.localStorage.getItem(keyFor(alpha, "event:legacy-blocked"))).not.toBeNull();

    const mixed = "calendar-workspace-mixed";
    const other = "event:other-workspace";
    window.localStorage.setItem(pendingCalendarStorageKey(mixed), JSON.stringify([
      { ...entry("event:valid-mixed", "Valid mixed"), workspace: mixed },
      { ...entry(other, "Other"), workspace: "calendar-workspace-other" },
      null,
    ]));
    expect(pendingCalendarCreates(mixed).map((item) => item.key)).toEqual(["event:valid-mixed"]);
    expect(window.localStorage.getItem(pendingCalendarStorageKey(mixed))).not.toBeNull();
    expect(window.localStorage.getItem(keyFor(mixed, "event:valid-mixed"))).not.toBeNull();

    const malformed = "calendar-workspace-malformed";
    window.localStorage.setItem(pendingCalendarStorageKey(malformed), "not-json");
    expect(pendingCalendarCreates(malformed)).toEqual([]);
    expect(window.localStorage.getItem(pendingCalendarStorageKey(malformed))).toBe("not-json");
  });

  it("replays the same key idempotently, refuses conflicting payloads, and never overwrites malformed storage", () => {
    const alpha = "calendar-workspace-replay";
    const first = tryQueuePendingCalendarCreate(alpha, entry("event:same", "Original", "2026-12-20T09:01:00.000Z"));
    expect(first.status).toBe("pending");
    const again = tryQueuePendingCalendarCreate(alpha, entry("event:same", "Original", "2026-12-20T09:05:00.000Z"));
    expect(again.status).toBe("pending");
    expect(pendingCalendarCreates(alpha)).toHaveLength(1);
    expect(pendingCalendarCreates(alpha)[0]?.createdAt).toBe("2026-12-20T09:01:00.000Z");

    const conflict = tryQueuePendingCalendarCreate(alpha, entry("event:same", "Different"));
    expect(conflict).toMatchObject({ status: "conflict", existing: { input: { title: "Original" } } });
    expect(window.localStorage.getItem(keyFor(alpha, "event:same"))).toContain("Original");
    expect(() => queuePendingCalendarCreate(alpha, entry("event:same", "Different"))).toThrow(PendingCalendarCreateError);

    const badKey = keyFor(alpha, "event:malformed");
    window.localStorage.setItem(badKey, "not-json");
    const malformed = tryQueuePendingCalendarCreate(alpha, entry("event:malformed"));
    expect(malformed).toMatchObject({ status: "failed", reason: "storage" });
    expect(window.localStorage.getItem(badKey)).toBe("not-json");
    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:same"]);
  });

  it("attaches one scoped storage listener per workspace and detaches it on the last unsubscribe", () => {
    const add = vi.spyOn(window, "addEventListener");
    const remove = vi.spyOn(window, "removeEventListener");
    const storageAdds = () => add.mock.calls.filter(([type]) => type === "storage").length;
    const storageRemoves = () => remove.mock.calls.filter(([type]) => type === "storage").length;
    const alpha = "calendar-workspace-dispose";
    const beta = "calendar-workspace-dispose-other";

    const first = renderHook(() => usePendingCalendarCreates(alpha));
    const second = renderHook(() => usePendingCalendarCreates(alpha));
    expect(storageAdds()).toBe(1);
    first.unmount();
    expect(storageRemoves()).toBe(0);
    second.unmount();
    expect(storageRemoves()).toBe(1);

    const other = renderHook(() => usePendingCalendarCreates(beta));
    expect(storageAdds()).toBe(2);
    other.unmount();
    expect(storageRemoves()).toBe(2);
  });

  it("keeps StrictMode subscription cleanup and resubscription working with legacy entries", () => {
    const alpha = "calendar-workspace-strict";
    window.localStorage.setItem(pendingCalendarStorageKey(alpha), JSON.stringify([
      { ...entry("event:strict-1", "Strict"), workspace: alpha },
    ]));
    const wrapper = ({ children }: { children: ReactNode }) => createElement(StrictMode, null, children);
    const add = vi.spyOn(window, "addEventListener");
    const remove = vi.spyOn(window, "removeEventListener");
    const { result, unmount } = renderHook(() => usePendingCalendarCreates(alpha), { wrapper });

    expect(result.current.map((item) => item.key)).toEqual(["event:strict-1"]);
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).toBeNull();
    expect(window.localStorage.getItem(keyFor(alpha, "event:strict-1"))).not.toBeNull();
    unmount();
    expect(add.mock.calls.filter(([type]) => type === "storage").length)
      .toBe(remove.mock.calls.filter(([type]) => type === "storage").length);
  });

  it("reads snapshots purely on render and does not rescan storage on rerender", () => {
    const alpha = "calendar-workspace-pure-render";
    queuePendingCalendarCreate(alpha, entry("event:pure", "Pure"));
    const setItem = vi.spyOn(Storage.prototype, "setItem");
    const removeItem = vi.spyOn(Storage.prototype, "removeItem");
    const { result, rerender } = renderHook(() => usePendingCalendarCreates(alpha));
    expect(result.current.map((item) => item.key)).toEqual(["event:pure"]);
    expect(setItem).not.toHaveBeenCalled();
    expect(removeItem).not.toHaveBeenCalled();

    const getItem = vi.spyOn(Storage.prototype, "getItem");
    rerender();
    expect(result.current.map((item) => item.key)).toEqual(["event:pure"]);
    expect(getItem).not.toHaveBeenCalled();
    expect(setItem).not.toHaveBeenCalled();
    expect(removeItem).not.toHaveBeenCalled();
  });

  it("keeps the pending item and raw storage when removal is denied, and never destroys malformed or conflicting records", () => {
    const alpha = "calendar-workspace-remove-safety";
    queuePendingCalendarCreate(alpha, entry("event:kept-on-failure", "Kept"));
    const removeItem = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });
    try {
      expect(() => removePendingCalendarCreate(alpha, "event:kept-on-failure")).toThrow(PendingCalendarCreateError);
      expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:kept-on-failure"]);
      expect(window.localStorage.getItem(keyFor(alpha, "event:kept-on-failure"))).not.toBeNull();
    } finally {
      removeItem.mockRestore();
    }

    const malformedKey = keyFor(alpha, "event:malformed-remove");
    window.localStorage.setItem(malformedKey, "not-json");
    removePendingCalendarCreate(alpha, "event:malformed-remove");
    expect(window.localStorage.getItem(malformedKey)).toBe("not-json");

    queuePendingCalendarCreate(alpha, entry("event:conflict-remove", "Original"));
    window.localStorage.setItem(pendingCalendarStorageKey(alpha), JSON.stringify([
      { ...entry("event:conflict-remove", "Conflicting"), workspace: alpha },
    ]));
    removePendingCalendarCreate(alpha, "event:conflict-remove");
    expect(window.localStorage.getItem(pendingCalendarStorageKey(alpha))).toContain("Conflicting");
  });

  it("returns a truthful storage failure on quota denial and preserves existing entries and the draft", () => {
    const alpha = "calendar-workspace-quota";
    queuePendingCalendarCreate(alpha, entry("event:kept", "Kept"));
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("full", "QuotaExceededError");
    });
    try {
      expect(tryQueuePendingCalendarCreate(alpha, entry("event:denied", "Denied"))).toMatchObject({
        status: "failed", reason: "storage",
      });
      expect(() => queuePendingCalendarCreate(alpha, entry("event:denied", "Denied"))).toThrow(PendingCalendarCreateError);
      expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:kept"]);
    } finally {
      setItem.mockRestore();
    }
    expect(pendingCalendarCreates(alpha).map((item) => item.key)).toEqual(["event:kept"]);
  });

  it("reports a storage failure and keeps the draft when the localStorage getter is denied", () => {
    const alpha = "calendar-workspace-denied-getter";
    const restoreStorage = denyLocalStorage();
    try {
      expect(tryQueuePendingCalendarCreate(alpha, entry("event:denied", "Denied"))).toEqual({
        status: "failed", reason: "storage", entries: [],
      });
      expect(() => queuePendingCalendarCreate(alpha, entry("event:denied", "Denied"))).toThrow(PendingCalendarCreateError);
      expect(pendingCalendarCreates(alpha)).toEqual([]);
      expect(() => removePendingCalendarCreate(alpha, "event:denied")).toThrow(PendingCalendarCreateError);
    } finally {
      restoreStorage();
    }
    expect(pendingCalendarCreates(alpha)).toEqual([]);
  });
});
