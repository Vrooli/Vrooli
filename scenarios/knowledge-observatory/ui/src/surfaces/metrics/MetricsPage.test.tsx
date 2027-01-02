import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderWithProviders } from "../../test-utils";
import type { MetricsViewModel } from "../../shared/controllers/knowledgeController";
import { MetricsPage } from "./MetricsPage";
import { MetricsPanelContainer } from "./MetricsPanelContainer";

const mocks = vi.hoisted(() => ({
  useKnowledgeMetrics: vi.fn(),
  fetchCollectionInventory: vi.fn(),
  fetchCollectionRecords: vi.fn(),
  fetchCollectionDiagnostics: vi.fn(),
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

const viewModel: MetricsViewModel = {
  metricCards: [],
  collections: [{ name: "alpha", sizeLabel: "12 vectors", metrics: [] }],
  overallHealth: "steady",
  lastUpdated: "10:00 AM",
  totalEntriesLabel: "12",
  hasMetrics: false,
};

const metricsState = (overrides: Record<string, unknown> = {}) => ({
  viewModel,
  isLoading: false,
  hasError: false,
  errorMessage: "",
  hasData: true,
  refetch: vi.fn(),
  ...overrides,
});

const renderWithFreshQueryClient = (ui: React.ReactElement) =>
  renderWithProviders(ui, {
    withoutQueryClient: true,
    extraProviders: (children) => (
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        {children}
      </QueryClientProvider>
    ),
  });

describe("MetricsPage and MetricsPanelContainer", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.fetchCollectionInventory.mockResolvedValue({ collections: [] });
    mocks.fetchCollectionRecords.mockResolvedValue({
      collection: "alpha",
      records: [],
      total_count: 0,
      limit: 25,
      offset: 0,
    });
    mocks.fetchCollectionDiagnostics.mockResolvedValue({
      collection: "alpha",
      mode: "sample",
      analyzed_points: 0,
      vector_dimensions: [],
      namespaces: [],
      chunk_length: { min_characters: 0, max_characters: 0, avg_characters: 0 },
      missing_payload_fields: {},
      redundancy: { duplicate_content_hashes: 0, duplicate_point_count: 0, duplicate_ratio: 0 },
      stale_chunks: { groups_detected: 0, candidate_delete_rows: 0, top_documents: [] },
      recommendations: [],
      timestamp: "2026-12-12T00:00:00Z",
    });
    mocks.useKnowledgeMetrics.mockReturnValue(metricsState());
  });

  it("shows loading, error recovery, and unavailable-data states on the metrics route", async () => {
    const onNavigate = vi.fn();
    const onOpenCollection = vi.fn();
    const user = userEvent.setup();

    mocks.useKnowledgeMetrics.mockReturnValue(metricsState({ isLoading: true, hasData: false }));
    const { rerender } = renderWithFreshQueryClient(
      <MetricsPage onNavigate={onNavigate} onOpenCollection={onOpenCollection} />
    );
    expect(screen.getByText("Loading metrics...")).toBeInTheDocument();

    const refetch = vi.fn();
    mocks.useKnowledgeMetrics.mockReturnValue(
      metricsState({ hasError: true, hasData: false, errorMessage: "metrics service unavailable", refetch })
    );
    rerender(<MetricsPage onNavigate={onNavigate} onOpenCollection={onOpenCollection} />);
    expect(screen.getByText("metrics service unavailable")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(refetch).toHaveBeenCalledOnce();

    mocks.useKnowledgeMetrics.mockReturnValue(metricsState({ hasData: false, refetch }));
    rerender(<MetricsPage onNavigate={onNavigate} onOpenCollection={onOpenCollection} />);
    expect(screen.getByText("Metrics data is not available yet.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(refetch).toHaveBeenCalledTimes(2);
  });

  it("opens a collection from the overview", async () => {
    const onOpenCollection = vi.fn();
    const user = userEvent.setup();
    renderWithFreshQueryClient(<MetricsPage onNavigate={vi.fn()} onOpenCollection={onOpenCollection} />);

    await user.click(await screen.findByRole("button", { name: "Open Details" }));
    expect(onOpenCollection).toHaveBeenCalledWith("alpha");
  });

  it("applies record search filters and presents the empty result state in collection details", async () => {
    const user = userEvent.setup();
    renderWithFreshQueryClient(
      <MetricsPanelContainer mode="details" initialCollection="alpha" onBackToMetrics={vi.fn()} />
    );

    await user.click(await screen.findByRole("button", { name: "Records" }));
    const searchInput = screen.getByLabelText("Search");
    const namespaceInput = screen.getByLabelText("Namespace");
    const documentInput = screen.getByLabelText("Document");

    await user.type(searchInput, "needle");
    await user.type(namespaceInput, "docs");
    await user.type(documentInput, "guide-1");

    await waitFor(() => {
      expect(mocks.fetchCollectionRecords).toHaveBeenLastCalledWith("alpha", {
        limit: 25,
        offset: 0,
        search: "needle",
        namespace: "docs",
        document_id: "guide-1",
      });
    });
    expect(await screen.findByText("No records matched current filters.")).toBeInTheDocument();
  });
});
