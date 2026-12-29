import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { renderHook, cleanup } from "@testing-library/react";
import { LeaseSchema } from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import { vi, beforeEach, afterEach, it, expect } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import type { RemoteApp } from "./types";
import {
  useSessionReminders,
  remindersEnabled,
  enableReminders,
  confirmPhone,
  phoneConfirmed,
  readActivityDays,
  readDefaultHours,
} from "./preferences";

beforeEach(async () => {
  await setLocale("en");
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-05-01T12:00:00Z"));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.clear();
});

function grant(id: string, seconds: number): RemoteApp {
  return {
    id,
    name: id,
    active: true,
    icon: "mail",
    lease: create(LeaseSchema, { id, expiresAt: timestampFromDate(new Date(Date.now() + seconds * 1000)) }),
  };
}
function notifications() {
  const shown = vi.fn();
  vi.stubGlobal(
    "Notification",
    Object.assign(shown, { permission: "granted", requestPermission: vi.fn().mockResolvedValue("granted") }),
  );
  return shown;
}

it("notifies once per imminent deadline, including extended deadlines, and stops polling on unmount", async () => {
  const shown = notifications();
  await enableReminders(true);
  const next = grant("Inbox", 330);
  const { rerender, unmount } = renderHook((apps: RemoteApp[]) => useSessionReminders(apps), {
    initialProps: [
      next,
      grant("expired", 0),
      { ...grant("inactive", 60), active: false },
      { ...grant("forever", 10), lease: undefined },
    ],
  });
  expect(shown).not.toHaveBeenCalled();
  vi.advanceTimersByTime(30000);
  expect(shown).toHaveBeenCalledWith(
    en.remote.remoteAccessEndingSoon,
    expect.objectContaining({ body: "Inbox · 5" + en.remote.minLeft }),
  );
  rerender([next]);
  vi.advanceTimersByTime(30000);
  expect(shown).toHaveBeenCalledTimes(1);
  rerender([grant("Inbox", 300)]);
  expect(shown).toHaveBeenCalledTimes(2);
  rerender([grant("Later", 310)]);
  unmount();
  vi.advanceTimersByTime(60000);
  expect(shown).toHaveBeenCalledTimes(2);
});

it("allows the next poll to retry after a browser notification error", async () => {
  const shown = notifications();
  shown.mockImplementationOnce(function () {
    throw Error("unavailable");
  });
  await enableReminders(true);
  renderHook(() => useSessionReminders([grant("Inbox", 180)]));
  expect(shown).toHaveBeenCalledOnce();
  vi.advanceTimersByTime(60000);
  expect(shown).toHaveBeenCalledTimes(2);
});

it("does not prompt on load or when disabling reminders", async () => {
  vi.stubGlobal("Notification", undefined);
  expect(await enableReminders(true)).toBe(false);
  const requestPermission = vi.fn().mockResolvedValue("denied");
  vi.stubGlobal("Notification", { permission: "denied", requestPermission });
  renderHook(() => useSessionReminders([grant("Notes", 60)]));
  expect(await enableReminders(false)).toBe(true);
  expect(requestPermission).not.toHaveBeenCalled();
  expect(await enableReminders(true)).toBe(false);
  expect(remindersEnabled()).toBe(false);
});

it("ignores corrupt preferences and falls back safely when storage is blocked", () => {
  localStorage.setItem("tunnel-manager.remote.hours", "Infinity");
  localStorage.setItem("tunnel-manager.remote.days", "2");
  expect(readDefaultHours()).toBe(1);
  expect(readActivityDays()).toBe(30);
  expect(confirmPhone("")).toBe(false);
  expect(phoneConfirmed("")).toBe(false);
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new Error("blocked");
  });
  expect(readDefaultHours()).toBe(1);
  expect(phoneConfirmed("session")).toBe(false);
});
