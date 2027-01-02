import { beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { renderWithProviders } from "../../test-utils";
import { CollectionDetailsPage } from "./CollectionDetailsPage";
import type { MetricsViewModel } from "../../shared/controllers/knowledgeController";
import type { Route } from "../../shared/controllers/routeController";
import type {
  CollectionDiagnostics,
  CollectionRecordsResponse,
} from "../../shared/services/api";

const mocks = vi.hoisted(() => ({
  useKnowledgeMetrics: vi.fn(),
  fetchCollectionInventory: vi.fn(),
  fetchCollectionRecords: vi.fn(),
  fetchCollectionDiagnostics: vi.fn(),
  throwMetricsPanel: false,
}));

vi.mock("../../shared/hooks/knowledgeHooks", () => ({
  useKnowledgeMetrics: mocks.useKnowledgeMetrics,
}));

vi.mock("../../shared/services/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../shared/services/api")>();
  return {
    ...actual,
    fetchCollectionInventory: mocks.fetchCollectionInventory,
    fetchCollectionRecords: mocks.fetchCollectionRecords,
    fetchCollectionDiagnostics: mocks.fetchCollectionDiagnostics,
  };
});

vi.mock("./MetricsPanelContainer", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./MetricsPanelContainer")>();
  return {
    ...actual,
    MetricsPanelContainer: (props: ComponentProps<typeof actual.MetricsPanelContainer>) => {
      if (mocks.throwMetricsPanel) throw new Error("metrics panel render failed");
      return <actual.MetricsPanelContainer {...props} />;
    },
  };
});

const viewModel: MetricsViewModel = {
  metricCards: [],
  collections: [{ name: "alpha", sizeLabel: "12 vectors", metrics: [] }],
  overallHealth: "steady",
  lastUpdated: "10:00 AM",
  totalEntriesLabel: "12",
  hasMetrics: false,
};

const diagnostics: CollectionDiagnostics = {
  collection: "alpha",
  mode: "sample",
  analyzed_points: 12,
  total_points: 18,
  vector_dimensions: [{ dimension: 1536, count: 12 }],
  namespaces: [{ name: "docs", count: 12 }],
  chunk_length: { min_characters: 120, max_characters: 2200, avg_characters: 640 },
  missing_payload_fields: { namespace: 0, document_id: 2 },
  redundancy: { duplicate_content_hashes: 3, duplicate_point_count: 4, duplicate_ratio: 0.25 },
  stale_chunks: {
    groups_detected: 1,
    candidate_delete_rows: 2,
    top_documents: [{ name: "guide.md", count: 2 }],
  },
  ingest_history: {
    total_attempts: 10,
    success_count: 8,
    failure_count: 2,
    failure_count_last_24h: 1,
    failure_rate: 0.2,
    last_failure_at: "2026-12-12T10:00:00Z",
  },
  recommendations: ["Review duplicate chunks"],
  timestamp: "2026-12-12T10:00:00Z",
};

const recordsPage = (offset: number): CollectionRecordsResponse => ({
  collection: "alpha",
  total_count: 51,
  limit: 25,
  offset,
  ...(offset === 0 ? { next_offset: 25 } : { next_offset: 50 }),
  records: [
    {
      id: `record-${offset + 1}`,
      namespace: "docs",
      document_id: `guide-${offset + 1}`,
      content_preview: `Record preview ${offset + 1}`,
    },
  ],
});

const metricsState = (overrides: Record<string, unknown> = {}) => ({
  viewModel,
  isLoading: false,
  hasError: false,
  errorMessage: "",
  hasData: true,
  refetch: vi.fn(),
  ...overrides,
});

const renderPage = (props: { onNavigate?: (route: Route) => void } = {}) => {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithProviders(
    <CollectionDetailsPage
      collectionName="alpha"
      onNavigate={props.onNavigate ?? vi.fn()}
      onOpenCollection={vi.fn()}
    />,
    {
      withoutQueryClient: true,
      extraProviders: (children) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
    }
  );
};

describe("CollectionDetailsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.throwMetricsPanel = false;
    mocks.useKnowledgeMetrics.mockReturnValue(metricsState());
    mocks.fetchCollectionInventory.mockResolvedValue({ collections: [], timestamp: "2026-12-12T10:00:00Z" });
    mocks.fetchCollectionDiagnostics.mockResolvedValue(diagnostics);
    mocks.fetchCollectionRecords.mockImplementation((_collection: string, request: { offset?: number }) =>
      Promise.resolve(recordsPage(request.offset ?? 0))
    );
  });

  it("shows the selected collection and switches between useful diagnostic views", async () => {
    const user = userEvent.setup();
    const onNavigate = vi.fn();
    renderPage({ onNavigate });

    expect(screen.getByRole("heading", { name: "Collection: alpha" })).toBeInTheDocument();
    expect(await screen.findByText("Duplicate ratio: 25.0%")).toBeInTheDocument();
    expect(screen.getByText("Redundancy is high. Run dedupe preview before applying deletes.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Chunking" }));
    expect(screen.getByText("Chunk length avg: 640 chars · range 120-2200")).toBeInTheDocument();
    expect(screen.getByText("Stale delete candidates: 2")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Failures" }));
    expect(screen.getByText("Failures: 2 total · 1 in 24h")).toBeInTheDocument();
    expect(screen.getByText("Failure rate: 20.0%")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Full Scan" }));
    await waitFor(() => expect(mocks.fetchCollectionDiagnostics).toHaveBeenLastCalledWith("alpha", "full", 5000));

    await user.click(screen.getByRole("button", { name: "Back" }));
    expect(onNavigate).toHaveBeenCalledWith("metrics");
  });

  it("filters records, displays page contents, and follows next and previous offsets", async () => {
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Records" }));

    expect(await screen.findByText("Record preview 1")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Search"), "needle");
    await user.type(screen.getByLabelText("Namespace"), "docs");
    await user.type(screen.getByLabelText("Document"), "guide-1");

    await waitFor(() => {
      expect(mocks.fetchCollectionRecords).toHaveBeenLastCalledWith("alpha", {
        limit: 25,
        offset: 0,
        search: "needle",
        namespace: "docs",
        document_id: "guide-1",
      });
    });

    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByText("Record preview 26")).toBeInTheDocument();
    await waitFor(() => expect(mocks.fetchCollectionRecords).toHaveBeenLastCalledWith("alpha", {
      limit: 25,
      offset: 25,
      search: "needle",
      namespace: "docs",
      document_id: "guide-1",
    }));

    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByText("Record preview 1")).toBeInTheDocument();
  });

  it("surfaces diagnostics and record errors with a working refresh action", async () => {
    const user = userEvent.setup();
    mocks.fetchCollectionRecords.mockRejectedValueOnce(new Error("records unavailable"));
    renderPage();

    expect(await screen.findByText("Duplicate ratio: 25.0%")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Records" }));
    expect(await screen.findByText("records unavailable")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("Record preview 1")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Integrity" }));
    expect(await screen.findByText("Duplicate ratio: 25.0%")).toBeInTheDocument();
  });

  it("shows a diagnostics failure and retries the diagnostics query", async () => {
    const user = userEvent.setup();
    mocks.fetchCollectionDiagnostics
      .mockRejectedValueOnce(new Error("diagnostics unavailable"))
      .mockResolvedValue(diagnostics);
    renderPage();

    expect(await screen.findByText("diagnostics unavailable")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("Duplicate ratio: 25.0%")).toBeInTheDocument();
  });

  it("contains a render failure and offers a route back to metrics", async () => {
    const user = userEvent.setup();
    const onNavigate = vi.fn();
    mocks.throwMetricsPanel = true;
    renderPage({ onNavigate });

    expect(await screen.findByText("Collection Details Unavailable")).toBeInTheDocument();
    expect(screen.getByText("metrics panel render failed")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to Metrics" }));
    expect(onNavigate).toHaveBeenCalledWith("metrics");
  });
});
