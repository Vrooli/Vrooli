import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { bindWorkspace, transport } from "../../api/client";
import { strings } from "../../consts/strings";
import { WorkspaceLiveChanges } from "./liveChanges";
import { calendarKeys } from "./queryKeys";

const connect = vi.hoisted(() => ({
  createClient: vi.fn(),
  watchChanges: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: (...args: unknown[]) => {
    connect.createClient(...args);
    return { watchChanges: connect.watchChanges };
  },
}));

beforeEach(() => {
  connect.watchChanges.mockReset();
  bindWorkspace("alpha");
});
afterEach(() => {
  cleanup();
  bindWorkspace(null);
});

describe("live watch integration", () => {
  it("enters denied without retrying when the typed watch loses workspace permission", async () => {
    connect.watchChanges.mockRejectedValueOnce(new ConnectError("workspace revoked", Code.PermissionDenied));
    render(<QueryClientProvider client={new QueryClient()}><WorkspaceLiveChanges workspace="alpha" /></QueryClientProvider>);
    expect(await screen.findByRole("status")).toHaveTextContent(strings.workspaceAccess.liveDenied);
    await waitFor(() => expect(connect.watchChanges).toHaveBeenCalledTimes(1));
    expect(connect.watchChanges.mock.calls[0]?.[0]).toEqual({ after: "" });
    expect(connect.createClient).toHaveBeenCalledWith(ChangeFeedService, transport);
  });

  it("retries a rejected refetch without advancing the watched cursor", async () => {
    connect.watchChanges.mockResolvedValue({ cursor: "c1" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const unavailable = new ConnectError("server unavailable", Code.Unavailable);
    let reads = 0;
    function Probe() {
      useQuery({
        queryKey: calendarKeys.feed("2026-01-01", "2026-01-07"),
        queryFn: () => {
          reads += 1;
          return reads === 1 ? Promise.reject(unavailable) : Promise.resolve("fresh");
        },
        initialData: "seed",
        staleTime: Infinity,
      });
      return <WorkspaceLiveChanges workspace="alpha" />;
    }
    render(<QueryClientProvider client={client}><Probe /></QueryClientProvider>);
    await waitFor(() => expect(connect.watchChanges.mock.calls.length).toBeGreaterThanOrEqual(3), { timeout: 4000 });
    expect(connect.watchChanges.mock.calls[0]?.[0]).toEqual({ after: "" });
    expect(connect.watchChanges.mock.calls[1]?.[0]).toEqual({ after: "" });
    expect(connect.watchChanges.mock.calls[2]?.[0]).toEqual({ after: "c1" });
    expect(reads).toBe(2);
  });
});
