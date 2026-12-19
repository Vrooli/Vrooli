import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { emptyReplies, makeRpc, type Rpc } from "../testing/rig";
import { useWorkspaceDayRollover } from "./dayRollover";
import { DAY_SCOPED_KEYS } from "./queryKeys";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

/** Auckland is UTC+13 in December, so its midnight is 11:00 UTC the day before. */
const ZONE = "Pacific/Auckland";
const BEFORE_MIDNIGHT = Date.parse("2026-12-19T10:59:00Z"); // 23:59 on 19 Dec in Auckland
const MINUTE = 60_000;
/** The clock ticks every 30 s; a minute guarantees at least one tick. */
const tick = async (ms: number) => { await act(async () => { await vi.advanceTimersByTimeAsync(ms); }); };

/** Lets the profile reply land (and the hook re-render) inside act. */
const profileLoaded = (client: QueryClient) =>
  act(() => vi.waitFor(() => expect(client.getQueryState(["workspace", "profile"])?.status).toBe("success")));

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(client, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  renderHook(() => useWorkspaceDayRollover(), { wrapper });
  return { client, invalidate };
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"], now: BEFORE_MIDNIGHT });
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  rpc.getProfile.mockResolvedValue({ profile: { timezone: ZONE, weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 50, revision: 1n } });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("workspace day rollover", () => {
  it("refreshes every day-scoped read once when Auckland passes midnight, and not before", async () => {
    const { client, invalidate } = mount();
    await profileLoaded(client);
    await tick(30_000); // 23:59:30, still the 19th
    expect(invalidate).not.toHaveBeenCalled();

    await tick(MINUTE); // 00:00:30 on the 20th
    expect(invalidate.mock.calls.map(([filters]) => filters?.queryKey)).toEqual([...DAY_SCOPED_KEYS]);

    await tick(10 * MINUTE); // later the same day: nothing more
    expect(invalidate).toHaveBeenCalledTimes(DAY_SCOPED_KEYS.length);
  });

  it("does not count the profile's zone arriving as a new day", async () => {
    // 11:30 UTC is still the 19th in most browser zones but already the 20th in Auckland.
    vi.setSystemTime(BEFORE_MIDNIGHT + 31 * MINUTE);
    const { client, invalidate } = mount();
    await profileLoaded(client);
    await tick(MINUTE);
    expect(invalidate).not.toHaveBeenCalled();
  });
});
