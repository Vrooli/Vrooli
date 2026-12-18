import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import {
  fetchCollectionDiagnostics,
  fetchCollectionInventory,
  fetchCollectionRecords,
  fetchHealth,
  fetchKnowledgeGraph,
  fetchKnowledgeHealth,
  fetchMaintenanceInventory,
  proposeMaintenanceDispositions,
  routeMaintenanceDisposition,
  runCollectionDelete,
  runCollectionMaintenance,
  searchKnowledge,
} from "./api";

vi.mock("@vrooli/api-base", () => ({
  resolveApiBase: () => "http://test-base",
  buildApiUrl: (path: string, { baseUrl }: { baseUrl: string }) => `${baseUrl}${path}`,
}));

const createResponse = (body: unknown, options?: { ok?: boolean; status?: number }) =>
  ({
    ok: options?.ok ?? true,
    status: options?.status ?? 200,
    json: vi.fn().mockResolvedValue(body),
  }) as unknown as Response;

describe("services/api", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("fetchHealth normalizes missing fields", async () => {
    fetchMock.mockResolvedValue(
      createResponse({ status: "ok", service: "svc", timestamp: "2026-01-25T10:00:00Z" })
    );

    const result = await fetchHealth();

    expect(result.status).toBe("ok");
    expect(result.service).toBe("svc");
    expect(typeof result.timestamp).toBe("string");
  });

  it("fetchHealth throws on non-OK responses", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "boom" }, { ok: false, status: 500 }));

    await expect(fetchHealth()).rejects.toThrow("API health check failed: 500");
  });

  it("searchKnowledge normalizes results and defaults", async () => {
    fetchMock.mockResolvedValue(
      createResponse({
        results: [
          { id: "", score: 0.4, content: "", metadata: {} },
          { id: "r-2", score: 0.4, content: "content", metadata: { source: "alpha" } },
        ],
        query: "",
        took_ms: 12,
      })
    );

    const result = await searchKnowledge({ query: "semantic query", limit: 10 });

    expect(result.results).toHaveLength(2);
    expect(result.results[0]?.id).toBe("result-1");
    expect(result.results[0]?.score).toBe(0.4);
    expect(result.results[0]?.metadata).toEqual({});
    expect(result.query).toBe("semantic query");
    expect(result.took_ms).toBe(12);
  });

  it("searchKnowledge throws on invalid response shapes", async () => {
    fetchMock.mockResolvedValue(
      createResponse({
        results: "nope",
        query: 42,
        took_ms: "invalid",
      })
    );

    await expect(searchKnowledge({ query: "semantic query" })).rejects.toThrow("Invalid search response");
  });

  it("searchKnowledge surfaces API error messages", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "Search failed" }, { ok: false, status: 400 }));

    await expect(searchKnowledge({ query: "q" })).rejects.toThrow("Search failed");

    fetchMock.mockResolvedValue({ ok: false, status: 502, json: vi.fn().mockRejectedValue(new Error("bad JSON")) });
    await expect(searchKnowledge({ query: "q" })).rejects.toThrow("Search failed: 502");
  });

  it("fetchKnowledgeHealth normalizes collections and defaults", async () => {
    fetchMock.mockResolvedValue(
      createResponse({
        collections: [{ name: "alpha", size: 11, metrics: { coherence: 0.7 } }],
        overall_health: "steady",
        overall_metrics: { freshness: 0.8 },
        timestamp: "2026-01-25T10:00:00Z",
      })
    );

    const result = await fetchKnowledgeHealth();

    expect(result.collections).toHaveLength(1);
    expect(result.collections[0]?.name).toBe("alpha");
    expect(result.collections[0]?.size).toBe(11);
    expect(result.overall_health).toBe("steady");
    expect(typeof result.timestamp).toBe("string");
  });

  it("fetchKnowledgeHealth reports an HTTP status failure", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "unavailable" }, { ok: false, status: 503 }));

    await expect(fetchKnowledgeHealth()).rejects.toThrow("Knowledge health check failed: 503");
  });

  it("fetchKnowledgeGraph normalizes nodes, edges, and defaults", async () => {
    fetchMock.mockResolvedValue(
      createResponse({
        center: "",
        nodes: [{ id: "", label: "", score: 0.91, metadata: { source: "docs" } }],
        edges: [
          { source: "center", target: "node-a", weight: 0.7, relationship: "" },
          { source: "center", target: "node-b" },
          { target: "orphan" },
        ],
      })
    );

    const result = await fetchKnowledgeGraph({ center_concept: "semantic drift", limit: 10 });

    expect(result.center).toBe("semantic drift");
    expect(result.nodes).toHaveLength(1);
    expect(result.nodes[0]?.id).toBe("node-1");
    expect(result.nodes[0]?.label).toBe("node-1");
    expect(result.nodes[0]?.metadata).toEqual({ source: "docs" });
    expect(result.edges).toHaveLength(2);
    expect(result.edges[0]?.relationship).toBe("semantic_similarity");
    expect(result.edges[1]).toEqual({
      source: "center",
      target: "node-b",
      weight: 0,
      relationship: "semantic_similarity",
    });
    expect(result.took_ms).toBe(0);
  });

  it("fetchKnowledgeGraph surfaces API error messages", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "Graph failed" }, { ok: false, status: 400 }));

    await expect(fetchKnowledgeGraph({ center_concept: "alpha" })).rejects.toThrow("Graph failed");

    fetchMock.mockResolvedValue({ ok: false, status: 502, json: vi.fn().mockRejectedValue(new Error("bad JSON")) });
    await expect(fetchKnowledgeGraph({ center_concept: "alpha" })).rejects.toThrow("Graph fetch failed: 502");
  });

  it("fetchCollectionDiagnostics encodes the collection and sends the selected analysis options", async () => {
    const diagnostics = { collection: "team/a", mode: "full", analyzed_points: 3 };
    fetchMock.mockResolvedValue(createResponse(diagnostics));

    await expect(fetchCollectionDiagnostics("team/a", "full", 250)).resolves.toEqual(diagnostics);

    expect(fetchMock).toHaveBeenCalledWith(
      "http://test-base/api/v1/knowledge/collections/team%2Fa/diagnostics?mode=full&limit=250",
      expect.objectContaining({ cache: "no-store", headers: { "Content-Type": "application/json" } })
    );
  });

  it("fetchCollectionInventory uses a no-store GET and reports status errors", async () => {
    fetchMock.mockResolvedValue(createResponse({ collections: [], timestamp: "now" }));
    await expect(fetchCollectionInventory()).resolves.toEqual({ collections: [], timestamp: "now" });
    expect(fetchMock).toHaveBeenLastCalledWith(
      "http://test-base/api/v1/knowledge/collections",
      expect.objectContaining({ cache: "no-store", headers: { "Content-Type": "application/json" } })
    );

    fetchMock.mockResolvedValue(createResponse(null, { ok: false, status: 503 }));
    await expect(fetchCollectionInventory()).rejects.toThrow("Collection inventory fetch failed: 503");
  });

  it("fetchCollectionRecords encodes filters and omits blank or default values", async () => {
    const records = { collection: "team/a", total_count: 0, offset: 0, limit: 25, records: [] };
    fetchMock.mockResolvedValue(createResponse(records));

    await expect(
      fetchCollectionRecords("team/a", {
        limit: 25,
        offset: 10,
        namespace: "  docs/team  ",
        document_id: " doc 1 ",
        search: "  hello world  ",
      })
    ).resolves.toEqual(records);

    const [url, options] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(
      "http://test-base/api/v1/knowledge/collections/team%2Fa/records?limit=25&offset=10&namespace=docs%2Fteam&document_id=doc+1&search=hello+world"
    );
    expect(options).toMatchObject({ cache: "no-store", headers: { "Content-Type": "application/json" } });

    fetchMock.mockResolvedValue(createResponse({ ...records, collection: "alpha" }));
    await fetchCollectionRecords("alpha", { offset: 0, namespace: "   ", search: "" });
    expect(fetchMock.mock.calls[1]?.[0]).toBe("http://test-base/api/v1/knowledge/collections/alpha/records");
  });

  it("fetchCollectionRecords prefers an API error message and falls back when error JSON is unavailable", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "records denied" }, { ok: false, status: 403 }));
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("records denied");

    const unreadableError = { ok: false, status: 502, json: vi.fn().mockRejectedValue(new Error("bad JSON")) };
    fetchMock.mockResolvedValue(unreadableError);
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Collection records fetch failed: 502");
  });

  it("rejects malformed and truncated record pages instead of presenting them as empty or complete", async () => {
    fetchMock.mockResolvedValue(createResponse({ collection: "alpha", total_count: 4, offset: 0, limit: 25 }));
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Invalid collection records response");

    fetchMock.mockResolvedValue(
      createResponse({ collection: "alpha", total_count: 4, offset: 0, limit: 25, records: [] })
    );
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Invalid collection records response");

    fetchMock.mockResolvedValue(
      createResponse({
        collection: "alpha",
        total_count: 5,
        offset: 0,
        limit: 25,
        next_offset: 3,
        records: [{ id: "record-1" }],
      })
    );
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Invalid collection records response");

    fetchMock.mockResolvedValue(
      createResponse({
        collection: "alpha",
        total_count: 2,
        offset: 0,
        limit: 25,
        records: [{ id: "record-1" }, { id: "record-2" }, { id: "record-3" }],
      })
    );
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Invalid collection records response");

    fetchMock.mockResolvedValue(
      createResponse({
        collection: "alpha",
        total_count: 2,
        offset: 0,
        limit: 25,
        next_offset: 2,
        records: [{ id: "record-1" }],
      })
    );
    await expect(fetchCollectionRecords("alpha")).rejects.toThrow("Invalid collection records response");
  });

  it("runCollectionMaintenance posts the action and request, and falls back to status on unreadable errors", async () => {
    const result = { collection: "alpha", action: "dedupe-content", dry_run: true };
    fetchMock.mockResolvedValue(createResponse(result));

    await expect(
      runCollectionMaintenance("team/a", "dedupe-content", { dry_run: true, max_deletes: 8 })
    ).resolves.toEqual(result);

    expect(fetchMock).toHaveBeenCalledWith(
      "http://test-base/api/v1/knowledge/collections/team%2Fa/maintenance/dedupe-content",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ dry_run: true, max_deletes: 8 }),
        cache: "no-store",
      })
    );

    const unreadableError = { ok: false, status: 500, json: vi.fn().mockRejectedValue(new Error("bad JSON")) };
    fetchMock.mockResolvedValue(unreadableError);
    await expect(runCollectionMaintenance("alpha", "prune-stale-chunks")).rejects.toThrow(
      "Collection maintenance failed: 500"
    );

    fetchMock.mockResolvedValue(createResponse({ error: "maintenance disabled" }, { ok: false, status: 423 }));
    await expect(runCollectionMaintenance("alpha", "dedupe-content")).rejects.toThrow("maintenance disabled");
  });

  it("runCollectionDelete issues DELETE and surfaces owner errors", async () => {
    const result = { collection: "team/a", deleted: true, metadata_rows_deleted: 2, ingest_history_rows_deleted: 1, timestamp: "now" };
    fetchMock.mockResolvedValue(createResponse(result));
    await expect(runCollectionDelete("team/a")).resolves.toEqual(result);
    expect(fetchMock).toHaveBeenCalledWith(
      "http://test-base/api/v1/knowledge/collections/team%2Fa",
      expect.objectContaining({ method: "DELETE", cache: "no-store" })
    );

    fetchMock.mockResolvedValue(createResponse({ error: "collection is shared" }, { ok: false, status: 409 }));
    await expect(runCollectionDelete("team/a")).rejects.toThrow("collection is shared");

    const unreadableError = { ok: false, status: 502, json: vi.fn().mockRejectedValue(new Error("bad JSON")) };
    fetchMock.mockResolvedValue(unreadableError);
    await expect(runCollectionDelete("team/a")).rejects.toThrow("Collection delete failed: 502");
  });

  it("fetchCollectionDiagnostics reports an HTTP status failure", async () => {
    fetchMock.mockResolvedValue(createResponse({ error: "not found" }, { ok: false, status: 404 }));

    await expect(fetchCollectionDiagnostics("missing")).rejects.toThrow("Collection diagnostics failed: 404");
  });

  it("lets fetch abort and transport errors reach the caller", async () => {
    const aborted = new DOMException("The operation was aborted", "AbortError");
    fetchMock.mockRejectedValue(aborted);

    await expect(searchKnowledge({ query: "cancel me" })).rejects.toBe(aborted);
  });

  it("maintenance endpoints preserve request bodies and use the shared status fallback", async () => {
    const inventory = { roots: ["docs"], max_files: 20 };
    fetchMock.mockResolvedValue(createResponse({ status: "ok", candidates: [] }));
    await fetchMaintenanceInventory(inventory);
    expect(fetchMock).toHaveBeenLastCalledWith(
      "http://test-base/api/v1/knowledge/maintenance/inventory",
      expect.objectContaining({ method: "POST", body: JSON.stringify(inventory), cache: "no-store" })
    );

    const candidates = [{
      path: "docs/a.md",
      artifact_class: "note",
      sha256: "abc",
      bytes: 10,
      action: "inspect",
      portability_signals: [],
      reference_status: "unknown",
      evidence_standing: "candidate",
      inspect_handle: "inspect-1",
      proposal_handle: "proposal-1",
    }];
    fetchMock.mockResolvedValue(createResponse({ status: "ok", proposals: [] }));
    await proposeMaintenanceDispositions(candidates, "review this");
    expect(fetchMock).toHaveBeenLastCalledWith(
      "http://test-base/api/v1/knowledge/maintenance/proposals",
      expect.objectContaining({ body: JSON.stringify({ candidates, reader_task: "review this" }) })
    );

    const request = {
      proposal: { source: "docs/a.md", source_sha256: "abc", action: "review", decision: "keep", confidence: 0.8, uncertainty: [], citations: [], preservation: [], authorization_required: "owner", prompt_injection_signal: false },
      expected_source_sha256: "abc",
      idempotency_key: "once",
      dry_run: true,
    };
    fetchMock.mockResolvedValue(createResponse({ status: "accepted", request_id: "r1" }));
    await routeMaintenanceDisposition(request);
    expect(fetchMock).toHaveBeenLastCalledWith(
      "http://test-base/api/v1/knowledge/maintenance/route",
      expect.objectContaining({ body: JSON.stringify(request) })
    );

    const unreadableError = { ok: false, status: 502, json: vi.fn().mockRejectedValue(new Error("bad JSON")) };
    fetchMock.mockResolvedValue(unreadableError);
    await expect(fetchMaintenanceInventory()).rejects.toThrow("Maintenance request failed: 502");
  });
});
