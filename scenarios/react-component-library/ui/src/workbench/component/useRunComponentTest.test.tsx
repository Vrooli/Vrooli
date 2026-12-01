import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { getComponentTestQueue, runComponentTest } from "../../api/componentTests";
import { queueStateOf, useRunComponentTest } from "./useRunComponentTest";

vi.mock("../../api/componentTests", () => ({
  runComponentTest: vi.fn(),
  getComponentTestQueue: vi.fn(),
}));

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { wrapper };
}

const finished = (id: string, reused = false) => ({
  report: { id, createdAt: "2026-11-20T12:00:00Z" },
  reused,
});

describe("useRunComponentTest", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(getComponentTestQueue).mockResolvedValue({ limit: 2, entries: [] });
  });

  it("shares one pending state and ignores a second run while one is in flight", async () => {
    const { wrapper } = setup();
    let finish: (value: unknown) => void = () => undefined;
    vi.mocked(runComponentTest).mockReturnValue(
      new Promise((resolve) => (finish = resolve)) as never,
    );
    const header = renderHook(() => useRunComponentTest("asset-1", "1.0.0"), { wrapper });
    const drawer = renderHook(() => useRunComponentTest("asset-1", "1.0.0"), { wrapper });

    let first: Promise<unknown> = Promise.resolve();
    act(() => {
      first = header.result.current.run();
    });
    await waitFor(() => expect(drawer.result.current.isPending).toBe(true));

    let second: unknown = "unset";
    await act(async () => {
      second = await drawer.result.current.run();
    });
    expect(second).toBeUndefined();
    expect(runComponentTest).toHaveBeenCalledTimes(1);

    await act(async () => {
      finish(finished("report-1"));
      await first;
    });
    await waitFor(() => expect(header.result.current.isPending).toBe(false));
    expect(drawer.result.current.outcome?.report.id).toBe("report-1");
  });

  it("resolves only after the component bundle has been refetched", async () => {
    const { wrapper } = setup();
    let fetches = 0;
    let release: () => void = () => undefined;
    const bundle = renderHook(
      () =>
        useQuery({
          queryKey: ["wb", "component", "asset-1", "1.0.0"],
          queryFn: () => {
            fetches += 1;
            if (fetches === 1) return Promise.resolve("old");
            return new Promise<string>((resolve) => (release = () => resolve("new")));
          },
        }),
      { wrapper },
    );
    await waitFor(() => expect(bundle.result.current.data).toBe("old"));
    vi.mocked(runComponentTest).mockResolvedValue(finished("report-2") as never);
    const { result } = renderHook(() => useRunComponentTest("asset-1", "1.0.0"), { wrapper });

    let done = false;
    let pending: Promise<unknown> = Promise.resolve();
    act(() => {
      pending = result.current.run().then(() => {
        done = true;
      });
    });
    await waitFor(() => expect(fetches).toBe(2));
    expect(done).toBe(false);

    await act(async () => {
      release();
      await pending;
    });
    expect(done).toBe(true);
    await waitFor(() => expect(bundle.result.current.data).toBe("new"));
  });

  it("refreshes a bundle cached under the library name the route used, not the hook's id", async () => {
    const { wrapper } = setup();
    let fetches = 0;
    const bundle = renderHook(
      () =>
        useQuery({
          queryKey: ["wb", "component", "react-component-library:Button"],
          queryFn: () => Promise.resolve(++fetches),
        }),
      { wrapper },
    );
    await waitFor(() => expect(bundle.result.current.data).toBe(1));
    vi.mocked(runComponentTest).mockResolvedValue(finished("report-3") as never);
    const { result } = renderHook(() => useRunComponentTest("asset-uuid", "1.0.0"), { wrapper });

    await act(async () => {
      await result.current.run();
    });

    await waitFor(() => expect(bundle.result.current.data).toBe(2));
  });

  it("says where the run stands in the API's queue while it is in flight, and nothing once it is done", async () => {
    const { wrapper } = setup();
    let finish: (value: unknown) => void = () => undefined;
    vi.mocked(runComponentTest).mockReturnValue(
      new Promise((resolve) => (finish = resolve)) as never,
    );
    vi.mocked(getComponentTestQueue).mockResolvedValue({
      limit: 2,
      entries: [
        { label: "Card@1.0.0", running: true, position: 0, yours: false },
        { label: "Heading@1.0.0", running: false, position: 2, yours: true },
      ],
    });
    const { result } = renderHook(() => useRunComponentTest("asset-1", "1.0.0"), { wrapper });
    expect(result.current.queue).toBeNull();

    let pending: Promise<unknown> = Promise.resolve();
    act(() => {
      pending = result.current.run();
    });
    await waitFor(() => expect(result.current.queue).toEqual({ state: "waiting", position: 2 }));
    expect(getComponentTestQueue).toHaveBeenCalledWith({
      componentId: "asset-1",
      version: "1.0.0",
    });

    await act(async () => {
      finish(finished("report-q"));
      await pending;
    });
    await waitFor(() => expect(result.current.queue).toBeNull());
  });

  it("reads the queue only as the API marked it", () => {
    expect(queueStateOf(undefined)).toBeNull();
    expect(
      queueStateOf({
        limit: 2,
        entries: [{ label: "x", running: true, position: 0, yours: false }],
      }),
    ).toBeNull();
    expect(
      queueStateOf({
        limit: 2,
        entries: [{ label: "x", running: true, position: 0, yours: true }],
      }),
    ).toEqual({ state: "running" });
  });

  it("exposes a failure as an error instead of rejecting", async () => {
    const { wrapper } = setup();
    vi.mocked(runComponentTest).mockRejectedValue(new Error("chrome is not installed"));
    const { result } = renderHook(() => useRunComponentTest("asset-1", "1.0.0"), { wrapper });

    let outcome: unknown = "unset";
    await act(async () => {
      outcome = await result.current.run();
    });

    expect(outcome).toBeUndefined();
    await waitFor(() => expect(result.current.error).toEqual(new Error("chrome is not installed")));
    expect(result.current.outcome).toBeNull();
  });

  it("reports a reused run for its version and ignores another version's run", async () => {
    const { wrapper } = setup();
    vi.mocked(runComponentTest).mockResolvedValue(finished("report-3", true) as never);
    const { result, rerender } = renderHook(
      ({ version }) => useRunComponentTest("asset-1", version),
      { wrapper, initialProps: { version: "1.0.0" } },
    );

    await act(async () => {
      await result.current.run();
    });
    await waitFor(() => expect(result.current.outcome?.reused).toBe(true));

    rerender({ version: "2.0.0" });
    expect(result.current.outcome).toBeNull();
  });

  it("drops the outcome once the source on screen changes, so 'reused' cannot outlive the change", async () => {
    const { wrapper } = setup();
    vi.mocked(runComponentTest).mockResolvedValue(finished("report-4", true) as never);
    const { result, rerender } = renderHook(
      ({ source }) => useRunComponentTest("asset-1", "1.0.0", source),
      { wrapper, initialProps: { source: "Button.tsx:aaa" } },
    );

    await act(async () => {
      await result.current.run();
    });
    await waitFor(() => expect(result.current.outcome?.reused).toBe(true));

    rerender({ source: "Button.tsx:bbb" });
    expect(result.current.outcome).toBeNull();
    expect(result.current.error).toBeNull();
  });
});
