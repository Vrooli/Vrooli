import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor, within } from "@testing-library/react";

import { makeApiMocks, makeHealthResponse, renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";

vi.mock("../../api/health", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/health")>();
  return { ...actual, ...makeApiMocks() };
});
vi.mock("../../api/clients", () => ({ researchClient: { getCaptureStatus: vi.fn() } }));

import { fetchHealth } from "../../api/health";
import { researchClient } from "../../api/clients";
import { recordLiveSearchHealth } from "../../lib/liveSearchHealth";
import { OpsPanel } from "./OpsPanel";

describe("OpsPanel", () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.mocked(researchClient.getCaptureStatus).mockResolvedValue({ status: "pending", pending: 2, delivered: 4, failed: 1, oldestPendingAt: "" } as never);
  });
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("renders dependency rows from /health", async () => {
    vi.mocked(fetchHealth).mockResolvedValue(
      makeHealthResponse({
        dependencies: {
          searxng: { connected: true, latencyMs: 12, error: "", database: "" },
          database: { connected: false, latencyMs: 0, error: "down", database: "sqlite" },
        },
      }),
    );

    renderWithProviders(<OpsPanel />);

    await waitFor(() => {
      expect(screen.getAllByTestId(selectors.ops.dependency)).toHaveLength(2);
    });
    expect(screen.getByText(strings.ops.dependencyConnected)).toBeInTheDocument();
    expect(screen.getByText(strings.ops.dependencyDisconnected)).toBeInTheDocument();
  });

  it("marks SearXNG disconnected when its health entry reports an error", async () => {
    vi.mocked(fetchHealth).mockResolvedValue(
      makeHealthResponse({
        dependencies: {
          searxng: { connected: false, latencyMs: 0, error: "connection refused", database: "" },
        },
      }),
    );

    renderWithProviders(<OpsPanel />);

    const row = await screen.findByTestId(selectors.ops.dependency);
    expect(row).toHaveAttribute("data-dependency", "searxng");
    expect(within(row).getByText(strings.ops.dependencyDisconnected)).toBeInTheDocument();
  });

  it("shows the empty last-query state before any live search", () => {
    vi.mocked(fetchHealth).mockResolvedValue(makeHealthResponse());
    renderWithProviders(<OpsPanel />);
    expect(screen.getByTestId(selectors.ops.lastQueryEmpty)).toBeInTheDocument();
  });

  it("surfaces the last live-search health signals", async () => {
    vi.mocked(fetchHealth).mockResolvedValue(makeHealthResponse());
    renderWithProviders(<OpsPanel />);

    act(() => {
      recordLiveSearchHealth({
        query: "vrooli",
        cached: true,
        degraded: true,
        degradedReason: "budget exhausted",
        resultCount: 3,
        at: Date.now(),
      });
    });

    await waitFor(() => {
      expect(screen.getByText(strings.ops.cachedYes)).toBeInTheDocument();
    });
    expect(screen.getByText(strings.ops.degradedYes)).toBeInTheDocument();
    expect(screen.getByText(/budget exhausted/)).toBeInTheDocument();
  });

  it("shows durable research capture delivery counts", async () => {
    vi.mocked(fetchHealth).mockResolvedValue(makeHealthResponse());
    renderWithProviders(<OpsPanel />);
    const panel = await screen.findByTestId(selectors.ops.captureStatus);
    await waitFor(() => expect(within(panel).getByText("pending")).toBeInTheDocument());
    expect(within(panel).getByText("2")).toBeInTheDocument();
    expect(within(panel).getByText("4")).toBeInTheDocument();
    expect(within(panel).getByText("1")).toBeInTheDocument();
  });
});
