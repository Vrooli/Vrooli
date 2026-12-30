import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defaultWeekHours } from "../model/hours";
import { settingsKeys, useAdoptDeviceTimezone, useSaveWeek } from "./settings";

const rpc = vi.hoisted(() => ({
  getProfile: vi.fn(),
  updateProfile: vi.fn(),
  listAvailability: vi.fn(),
  replaceAvailability: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const originalTz = process.env.TZ;

function setDeviceZone(zone: string) {
  process.env.TZ = zone;
}

function profile(timezone: string, revision: bigint) {
  return { profile: { timezone, weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision } };
}

function mount<T>(hook: () => T, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  return { ...renderHook(hook, { wrapper }), client };
}

async function withDeviceZone(zone: string, run: () => Promise<void>) {
  setDeviceZone(zone);
  try {
    await run();
  } finally {
    if (originalTz === undefined) delete process.env.TZ;
    else process.env.TZ = originalTz;
  }
}

beforeEach(() => {
  vi.clearAllMocks();
  rpc.listAvailability.mockResolvedValue({ windows: [], exceptions: [], revision: 1n });
});

afterEach(() => {
  cleanup();
  if (originalTz === undefined) delete process.env.TZ;
  else process.env.TZ = originalTz;
});

describe("workspace time zone adoption", () => {
  it("does not retry a failed adoption when the profile refreshes", async () => {
    await withDeviceZone("America/New_York", async () => {
      rpc.getProfile.mockResolvedValue(profile("UTC", 1n));
      rpc.updateProfile.mockRejectedValue(new Error("offline"));
      const { client } = mount(() => useAdoptDeviceTimezone());
      await waitFor(() => expect(rpc.updateProfile).toHaveBeenCalledTimes(1));
      expect(rpc.updateProfile.mock.calls[0]?.[0]).toMatchObject({ timezone: "America/New_York", expectedRevision: 1n });
      await waitFor(() => expect(rpc.getProfile.mock.calls.length).toBeGreaterThanOrEqual(2));
      await waitFor(() => expect(client.isFetching({ queryKey: settingsKeys.profile })).toBe(0));
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
      expect(rpc.updateProfile).toHaveBeenCalledTimes(1);
    });
  });

  it("does not adopt over an explicitly saved UTC profile", async () => {
    await withDeviceZone("America/New_York", async () => {
      rpc.getProfile.mockResolvedValue(profile("UTC", 2n));
      const { client } = mount(() => useAdoptDeviceTimezone());
      await waitFor(() => expect(client.getQueryState(settingsKeys.profile)?.status).toBe("success"));
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
      expect(rpc.updateProfile).not.toHaveBeenCalled();
    });
  });
});

describe("availability first-use time zone", () => {
  it.each([
    ["fresh placeholder UTC", "UTC", 1n, "America/New_York"],
    ["explicit saved UTC", "UTC", 2n, "UTC"],
    ["explicit saved Europe/Berlin", "Europe/Berlin", 2n, "Europe/Berlin"],
  ])("writes new working-hour windows with the resolved zone for %s", async (_, timezone, revision, expected) => {
    await withDeviceZone("America/New_York", async () => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
      client.setQueryData(settingsKeys.profile, { timezone, revision, weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45 });
      client.setQueryData(settingsKeys.availability, { windows: [], exceptions: [], revision: 1n });
      rpc.replaceAvailability.mockImplementation((input: { windows: unknown[]; exceptions: unknown[] }) => Promise.resolve({ ...input, revision: 2n }));
      const { result } = mount(() => useSaveWeek(), client);
      act(() => { result.current.mutate(defaultWeekHours()); });
      await waitFor(() => expect(rpc.replaceAvailability).toHaveBeenCalledTimes(1));
      const sent = rpc.replaceAvailability.mock.calls[0]?.[0] as { windows: Array<{ timezone: string }> };
      expect(sent.windows.length).toBeGreaterThan(0);
      expect(sent.windows.every((window) => window.timezone === expected)).toBe(true);
    });
  });
});
