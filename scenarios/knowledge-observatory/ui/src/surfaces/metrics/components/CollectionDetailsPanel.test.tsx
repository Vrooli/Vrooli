import { useState, type ComponentProps } from "react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../../test-utils";
import type { MetricsViewModel } from "../../../shared/controllers/knowledgeController";
import type { CollectionDiagnostics, CollectionMaintenanceResponse } from "../../../shared/services/api";
import { CollectionDetailsPanel } from "./CollectionDetailsPanel";

const previewMaintenanceApi = vi.fn<(collection: string, action: string) => Promise<CollectionMaintenanceResponse>>();
const applyMaintenanceApi = vi.fn<(collection: string, action: string) => Promise<CollectionMaintenanceResponse>>();
const deleteCollectionApi = vi.fn<(collection: string) => Promise<{ collection: string }>>();

const viewModel: MetricsViewModel = {
  metricCards: [],
  collections: [{ name: "alpha", sizeLabel: "18 points", metrics: [] }],
  overallHealth: "steady",
  lastUpdated: "10:00 AM",
  totalEntriesLabel: "18",
  hasMetrics: true,
};

const diagnostics: CollectionDiagnostics = {
  collection: "alpha",
  mode: "sample" as const,
  analyzed_points: 18,
  total_points: 18,
  vector_dimensions: [{ dimension: 1536, count: 18 }],
  namespaces: [{ name: "docs", count: 18 }],
  chunk_length: { min_characters: 100, max_characters: 1600, avg_characters: 600 },
  missing_payload_fields: {},
  redundancy: { duplicate_content_hashes: 2, duplicate_point_count: 3, duplicate_ratio: 0.2 },
  stale_chunks: { groups_detected: 1, candidate_delete_rows: 2, top_documents: [] },
  recommendations: ["Inspect duplicate content before cleanup."],
  timestamp: "2026-12-12T10:00:00Z",
};

const prunePreview: CollectionMaintenanceResponse = {
  collection: "alpha",
  action: "prune_stale_chunks",
  dry_run: true,
  analyzed_points: 18,
  candidate_delete_count: 2,
  deleted_count: 0,
  took_ms: 12,
};

const createProps = (
  overrides: Partial<ComponentProps<typeof CollectionDetailsPanel>> = {}
): ComponentProps<typeof CollectionDetailsPanel> => ({
  isLoading: false,
  hasError: false,
  errorMessage: "",
  hasData: true,
  viewModel,
  selectedCollection: "alpha",
  diagnostics,
  diagnosticsError: "",
  diagnosticsLoading: false,
  diagnosticsMode: "sample" as const,
  diagnosticsLimit: 1200,
  drilldownTab: "integrity" as const,
  maintenanceInFlight: false,
  maintenanceNotice: "",
  maintenanceMaxDeletes: 500,
  getMaintenancePreview: () => null,
  getCollectionInventory: () => null,
  collectionRecords: null,
  recordsLoading: false,
  recordsError: "",
  recordsSearch: "",
  recordsNamespaceFilter: "",
  recordsDocumentFilter: "",
  onBackToMetrics: vi.fn(),
  onSelectCollection: vi.fn(),
  onDrilldownTabChange: vi.fn(),
  onUseSampleDiagnostics: vi.fn(),
  onUseFullDiagnostics: vi.fn(),
  onMaintenanceMaxDeletesChange: vi.fn(),
  onRecordsSearchChange: vi.fn(),
  onRecordsNamespaceFilterChange: vi.fn(),
  onRecordsDocumentFilterChange: vi.fn(),
  onRecordsNextPage: vi.fn(),
  onRecordsPreviousPage: vi.fn(),
  onPreviewMaintenance: vi.fn(),
  onApplyMaintenance: vi.fn(),
  collectionDeleteInFlight: false,
  onDeleteCollection: vi.fn(),
  onRetry: vi.fn(),
  ...overrides,
});

function MaintenanceHarness() {
  const [drilldownTab, setDrilldownTab] = useState<ComponentProps<typeof CollectionDetailsPanel>["drilldownTab"]>("integrity");
  const [previews, setPreviews] = useState<Record<string, CollectionMaintenanceResponse>>({});
  const [maintenanceNotice, setMaintenanceNotice] = useState("");
  const [maintenanceInFlight, setMaintenanceInFlight] = useState(false);
  const [collectionDeleteInFlight, setCollectionDeleteInFlight] = useState(false);

  const runMaintenance = (
    operation: typeof previewMaintenanceApi | typeof applyMaintenanceApi,
    collection: string,
    action: string
  ) => {
    setMaintenanceInFlight(true);
    setMaintenanceNotice("");
    void operation(collection, action)
      .then((response) => {
        if (response.dry_run) setPreviews((current) => ({ ...current, [action]: response }));
        else setPreviews((current) => {
          const next = { ...current };
          delete next[action];
          return next;
        });
        setMaintenanceNotice(
          response.dry_run
            ? `Preview ready: ${response.candidate_delete_count} candidates.`
            : `${action} applied: ${response.deleted_count} deleted.`
        );
      })
      .catch((error: unknown) => {
        setMaintenanceNotice(`Maintenance failed: ${error instanceof Error ? error.message : "unknown error"}`);
      })
      .finally(() => setMaintenanceInFlight(false));
  };

  const handleDelete = (collection: string) => {
    setCollectionDeleteInFlight(true);
    setMaintenanceNotice("");
    void deleteCollectionApi(collection)
      .then((response) => setMaintenanceNotice(`Collection ${response.collection} deleted.`))
      .catch((error: unknown) => {
        setMaintenanceNotice(`Collection delete failed: ${error instanceof Error ? error.message : "unknown error"}`);
      })
      .finally(() => setCollectionDeleteInFlight(false));
  };

  return (
    <CollectionDetailsPanel
      {...createProps({
        drilldownTab,
        onDrilldownTabChange: setDrilldownTab,
        maintenanceNotice,
        maintenanceInFlight,
        collectionDeleteInFlight,
        getMaintenancePreview: (_collection, action) => previews[action] ?? null,
        onPreviewMaintenance: (collection, action) => runMaintenance(previewMaintenanceApi, collection, action),
        onApplyMaintenance: (collection, action) => runMaintenance(applyMaintenanceApi, collection, action),
        onDeleteCollection: handleDelete,
      })}
    />
  );
}

describe("CollectionDetailsPanel maintenance and delete controls", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("requires a preview before applying, then recovers from preview and apply errors", async () => {
    const user = userEvent.setup();
    previewMaintenanceApi
      .mockRejectedValueOnce(new Error("preview service unavailable"))
      .mockResolvedValueOnce(prunePreview);
    applyMaintenanceApi
      .mockRejectedValueOnce(new Error("cleanup was rejected"))
      .mockResolvedValueOnce({ ...prunePreview, dry_run: false, deleted_count: 2 });

    renderWithProviders(<MaintenanceHarness />);
    await user.click(screen.getByRole("button", { name: "Maintenance" }));

    expect(screen.getByRole("button", { name: "Apply Prune" })).toBeDisabled();
    expect(screen.getByText("Safety note: preview operations do not delete data. Apply buttons are intentionally blocked until a preview exists.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Preview Prune" }));
    expect(await screen.findByText("Maintenance failed: preview service unavailable")).toBeInTheDocument();
    expect(applyMaintenanceApi).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Preview Prune" }));
    expect(await screen.findByText("Prune preview: 2 candidates from 18 analyzed points.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Apply Prune" })).toBeEnabled();

    await user.click(screen.getByRole("button", { name: "Apply Prune" }));
    expect(await screen.findByText("Maintenance failed: cleanup was rejected")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Apply Prune" }));
    expect(await screen.findByText("prune-stale-chunks applied: 2 deleted.")).toBeInTheDocument();
    expect(previewMaintenanceApi).toHaveBeenCalledTimes(2);
    expect(applyMaintenanceApi).toHaveBeenCalledTimes(2);
  });

  it("cancels delete safely, requires the exact name, and reports mocked delete failures for retry", async () => {
    const user = userEvent.setup();
    deleteCollectionApi
      .mockRejectedValueOnce(new Error("storage temporarily unavailable"))
      .mockResolvedValueOnce({ collection: "alpha" });

    renderWithProviders(<MaintenanceHarness />);
    await user.click(screen.getByRole("button", { name: "Delete Collection" }));
    expect(screen.getByRole("heading", { name: "Confirm Collection Delete" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Confirm Delete" })).toBeDisabled();

    const confirmation = screen.getByPlaceholderText("alpha");
    await user.type(confirmation, "wrong-name");
    expect(screen.getByRole("button", { name: "Confirm Delete" })).toBeDisabled();
    await user.clear(confirmation);
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("heading", { name: "Confirm Collection Delete" })).not.toBeInTheDocument();
    expect(deleteCollectionApi).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Delete Collection" }));
    await user.type(screen.getByPlaceholderText("alpha"), "alpha ");
    expect(screen.getByRole("button", { name: "Confirm Delete" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Confirm Delete" }));
    expect(await screen.findByText("Collection delete failed: storage temporarily unavailable")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Delete Collection" }));
    await user.type(screen.getByPlaceholderText("alpha"), "alpha");
    await user.click(screen.getByRole("button", { name: "Confirm Delete" }));
    await waitFor(() => expect(deleteCollectionApi).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("Collection alpha deleted.")).toBeInTheDocument();
  });
});
